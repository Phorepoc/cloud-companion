// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package davhub

// The files of a mail message, and the pictures its formatted view may show.
//
// The rules for files:
//
//   - A file is asked for by its message and its part of that message, never by a blob id of the caller's choosing: the server
//     looks the part up in the message each time.
//   - A file's name is made safe before it leaves here (SafeName): no folders, no control or direction-changing characters, no
//     leading dot, a bounded length. What kind of file it is goes by that name; the type its sender gave is never passed on, and
//     the web API hands every file over as a download, never as something to show in place.
//   - A file to send is first uploaded (MailUpload); what comes back is a sealed note of what was stored, which only this server
//     can have written, valid for two hours. A forward names parts of the message being forwarded.
//   - One file is at most MaxFile, a message's files MaxFiles in number and MaxFilesTotal in all.
//
// The rules for pictures are internal/mailpics'.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/phorepoc/cloud-companion/internal/mailpics"
	"github.com/phorepoc/cloud-companion/internal/proto"
	"github.com/phorepoc/cloud-companion/internal/safehtml"
)

const (
	MaxFile       = 25 << 20 // one file, to send or to read
	MaxFiles      = 20       // files of one message being sent
	MaxFilesTotal = 25 << 20 // their sizes in all
	uploadKept    = 2 * time.Hour
)

// attachPart is one attachment of a message as JMAP lists it.
type attachPart struct {
	PartID      string `json:"partId"`
	BlobID      string `json:"blobId"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Disposition string `json:"disposition"`
	Cid         string `json:"cid"`
	Size        int64  `json:"size"`
}

// SafeName makes a file name from outside safe to show, to save under and to send: its last path element, without control
// characters or characters that change the direction of text (which hide a name's real ending), without the characters file
// systems refuse, not starting with a dot, at most 120 characters with its ending kept. An empty result is "attachment".
func SafeName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case unicode.IsSpace(r): // a tab or a line break too
			b.WriteRune(' ')
		case r == utf8.RuneError, unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			// dropped: among them the bidirectional overrides and the zero-width characters
		case strings.ContainsRune(`<>:"|?*`, r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	name = strings.Trim(strings.Join(strings.Fields(b.String()), " "), ". ")
	if rs := []rune(name); len(rs) > 120 {
		ext := []rune(path.Ext(name))
		if len(ext) > 16 {
			ext = nil
		}
		name = strings.TrimRight(string(rs[:120-len(ext)]), ". ") + string(ext)
	}
	if name == "" {
		return "attachment"
	}
	return name
}

// typeByName is the type a file is sent as: by its name's ending, or a plain download.
func typeByName(name string) string {
	if t, _, err := mime.ParseMediaType(mime.TypeByExtension(strings.ToLower(path.Ext(name)))); err == nil && t != "" {
		return t
	}
	return "application/octet-stream"
}

// blob opens a stored blob for reading.
func (c *Client) blob(acc, blobID string) (io.ReadCloser, error) {
	req, _ := http.NewRequest("GET", c.URL+"/jmap/download/"+url.PathEscape(acc)+"/"+url.PathEscape(blobID)+"/file?accept=application/octet-stream", nil)
	c.auth(req)
	// no overall time limit here: a large file takes as long as its reader does; the caller closes it
	hc := &http.Client{Transport: c.HTTP.Transport}
	resp, err := c.reach(hc, req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, fmt.Errorf("hub: HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}

func (c *Client) blobBytes(acc, blobID string, max int64) ([]byte, error) {
	r, err := c.blob(acc, blobID)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, errors.New("that is too large")
	}
	return b, nil
}

// mailParts returns a message's attachments and its HTML body.
func (c *Client) mailParts(acc, id string) ([]attachPart, string, error) {
	rs, err := c.call([]string{capCore, capMail}, []any{"Email/get", map[string]any{"accountId": acc, "ids": []string{id},
		"properties": []string{"id", "attachments", "htmlBody", "bodyValues"}, "fetchHTMLBodyValues": true, "maxBodyValueBytes": 200000}, "g1"})
	if err != nil {
		return nil, "", err
	}
	var g struct {
		List []jmapEmail `json:"list"`
	}
	if err := result(rs[0], &g); err != nil {
		return nil, "", err
	}
	if len(g.List) == 0 {
		return nil, "", errors.New("that message is not there any more")
	}
	return g.List[0].Attachments, g.List[0].html(), nil
}

func (e jmapEmail) html() string {
	var hs []string
	for _, p := range e.HTMLBody {
		hs = append(hs, e.BodyValues[p.PartID].Value)
	}
	return strings.Join(hs, "\n")
}

// files lists the attachments a reader is shown: all but the pictures the formatted view shows itself (parts with a content id
// that the HTML uses).
func files(parts []attachPart, htmlBody string) []proto.MailFile {
	used := mailpics.Cids(htmlBody)
	var out []proto.MailFile
	for _, p := range parts {
		if p.BlobID == "" || p.PartID == "" || (p.Cid != "" && used[strings.Trim(p.Cid, "<>")]) {
			continue
		}
		out = append(out, proto.MailFile{ID: p.PartID, Name: SafeName(p.Name), Size: p.Size})
	}
	return out
}

// MailFile opens one file of a message: its safe name, its size, and its bytes for the caller to read and close.
func (c *Client) MailFile(id, part string) (string, int64, io.ReadCloser, error) {
	acc, err := c.mailAccount()
	if err != nil {
		return "", 0, nil, err
	}
	parts, _, err := c.mailParts(acc, id)
	if err != nil {
		return "", 0, nil, err
	}
	for _, p := range parts {
		if p.PartID == part && part != "" && p.BlobID != "" {
			if p.Size > MaxFile {
				return "", 0, nil, errors.New("that file is too large to open here")
			}
			r, err := c.blob(acc, p.BlobID)
			return SafeName(p.Name), p.Size, r, err
		}
	}
	return "", 0, nil, errors.New("that file is not in the message")
}

// MailReadPictures is MailRead with the message's pictures in its formatted view, got under internal/mailpics' rules by f
// (nil: only the pictures the message carries itself).
func (c *Client) MailReadPictures(ctx context.Context, id string, f *mailpics.Fetcher) (*proto.MailBody, error) {
	body, err := c.MailRead(id)
	if err != nil || body.Safe == "" || body.Pics == 0 {
		return body, err
	}
	acc, err := c.mailAccount()
	if err != nil {
		return nil, err
	}
	parts, htmlBody, err := c.mailParts(acc, id)
	if err != nil {
		return nil, err
	}
	embedded := func(cid string) ([]byte, error) {
		for _, p := range parts {
			if p.BlobID != "" && strings.Trim(p.Cid, "<>") == cid {
				if p.Size > mailpics.MaxPicture {
					return nil, errors.New("the picture is too large")
				}
				return c.blobBytes(acc, p.BlobID, mailpics.MaxPicture)
			}
		}
		return nil, errors.New("no such part")
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	res := mailpics.Inline(ctx, htmlBody, embedded, f)
	body.Safe, body.PicsIn, body.PicsLeft = safehtml.SanitizePictures(res.HTML), true, res.Left
	return body, nil
}

// ---- files to send ----

// Attach is a stored file that goes out with a message.
type Attach struct {
	BlobID string
	Name   string // safe
	Size   int64
}

var sealKey = func() []byte {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		panic(err)
	}
	return k
}()

type sealed struct {
	B string `json:"b"`
	N string `json:"n"`
	S int64  `json:"s"`
	E int64  `json:"e"`
}

func seal(a Attach, until time.Time) string {
	body, _ := json.Marshal(sealed{a.BlobID, a.Name, a.Size, until.Unix()})
	m := hmac.New(sha256.New, sealKey)
	m.Write(body)
	return base64.RawURLEncoding.EncodeToString(body) + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func unseal(token string, now time.Time) (Attach, error) {
	gone := errors.New("an attached file is not kept any more: attach it again")
	b64, sig, ok := strings.Cut(token, ".")
	body, err1 := base64.RawURLEncoding.DecodeString(b64)
	mac, err2 := base64.RawURLEncoding.DecodeString(sig)
	if !ok || err1 != nil || err2 != nil {
		return Attach{}, gone
	}
	m := hmac.New(sha256.New, sealKey)
	m.Write(body)
	var s sealed
	if !hmac.Equal(mac, m.Sum(nil)) || json.Unmarshal(body, &s) != nil || now.Unix() > s.E || s.B == "" {
		return Attach{}, gone
	}
	return Attach{BlobID: s.B, Name: s.N, Size: s.S}, nil
}

// MailUpload stores a file to attach to a message that is being written, and returns what to name it by in mail.send.
func (c *Client) MailUpload(name string, r io.Reader) (proto.MailFile, error) {
	acc, err := c.mailAccount()
	if err != nil {
		return proto.MailFile{}, err
	}
	name = SafeName(name)
	data, err := io.ReadAll(io.LimitReader(r, MaxFile+1))
	if err != nil {
		return proto.MailFile{}, err
	}
	if len(data) > MaxFile {
		return proto.MailFile{}, fmt.Errorf("the file %q is too large to send: a file can be up to %d MB", name, MaxFile>>20)
	}
	if len(data) == 0 {
		return proto.MailFile{}, fmt.Errorf("the file %q is empty", name)
	}
	req, _ := http.NewRequest("POST", c.URL+"/jmap/upload/"+url.PathEscape(acc)+"/", bytes.NewReader(data))
	c.auth(req)
	req.Header.Set("Content-Type", typeByName(name))
	hc := &http.Client{Transport: c.HTTP.Transport, Timeout: 2 * time.Minute}
	resp, err := c.reach(hc, req)
	if err != nil {
		return proto.MailFile{}, err
	}
	defer resp.Body.Close()
	var up struct {
		BlobID string `json:"blobId"`
		Size   int64  `json:"size"`
	}
	if resp.StatusCode/100 != 2 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&up) != nil || up.BlobID == "" {
		return proto.MailFile{}, fmt.Errorf("the hub did not take %s (HTTP %d)", name, resp.StatusCode)
	}
	a := Attach{BlobID: up.BlobID, Name: name, Size: int64(len(data))}
	return proto.MailFile{ID: seal(a, time.Now().Add(uploadKept)), Name: name, Size: a.Size}, nil
}

// MailAttachments turns what a mail.send names into the stored files to send: uploads by their ids, and parts of the message
// being forwarded. It refuses more than the limits allow.
func (c *Client) MailAttachments(uploads []string, fwdID string, fwdParts []string) ([]Attach, error) {
	var out []Attach
	for _, t := range uploads {
		a, err := unseal(t, time.Now())
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if fwdID != "" && len(fwdParts) > 0 {
		acc, err := c.mailAccount()
		if err != nil {
			return nil, err
		}
		parts, _, err := c.mailParts(acc, fwdID)
		if err != nil {
			return nil, err
		}
		for _, want := range fwdParts {
			found := false
			for _, p := range parts {
				if p.PartID == want && p.BlobID != "" {
					out, found = append(out, Attach{BlobID: p.BlobID, Name: SafeName(p.Name), Size: p.Size}), true
					break
				}
			}
			if !found {
				return nil, errors.New("a file to forward is not in the message any more")
			}
		}
	}
	if len(out) > MaxFiles {
		return nil, fmt.Errorf("a message can carry up to %d files", MaxFiles)
	}
	var total int64
	for _, a := range out {
		if total += a.Size; a.Size > MaxFile || total > MaxFilesTotal {
			return nil, fmt.Errorf("the files are too large to send together: up to %d MB in all", MaxFilesTotal>>20)
		}
	}
	return out, nil
}

// FileData is a file with its bytes, for a message that leaves through an outside account's own server.
type FileData struct {
	Name, Type string
	Data       []byte
}

// MailFileData reads stored files into memory.
func (c *Client) MailFileData(files []Attach) ([]FileData, error) {
	if len(files) == 0 {
		return nil, nil
	}
	acc, err := c.mailAccount()
	if err != nil {
		return nil, err
	}
	var out []FileData
	for _, a := range files {
		b, err := c.blobBytes(acc, a.BlobID, MaxFile)
		if err != nil {
			return nil, err
		}
		out = append(out, FileData{Name: a.Name, Type: typeByName(a.Name), Data: b})
	}
	return out, nil
}
