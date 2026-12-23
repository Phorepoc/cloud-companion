// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package connectors pulls outside accounts into the hub. The hub (Stalwart) is only the local cache: mail is IMPORTED from the
// accounts' IMAP servers (never delivered over SMTP, no MX, no DKIM), outgoing mail is relayed through the matching account's own
// SMTP server and the copy is appended to that account's Sent folder; contacts and calendars are pulled from CardDAV / CalDAV.
package connectors

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/phorepoc/cloud-companion/internal/davhub"
)

// ServerCfg is one IMAP or SMTP endpoint.
type ServerCfg struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	TLS  string `json:"tls"` // "tls" (implicit), "starttls", "plain" (tests, localhost only)
	User string `json:"user"`
	Pin  string `json:"pin,omitempty"` // SHA-256 of the server certificate (hex): trust exactly this certificate, for a server with a self-signed one (Proton Mail Bridge)
}

// MailCfg is the config of an "imap" account.
type MailCfg struct {
	IMAP    ServerCfg `json:"imap"`
	SMTP    ServerCfg `json:"smtp"`
	Folders []string  `json:"folders"`         // default INBOX
	Months  int       `json:"months"`          // how far back to pull (default 3)
	From    string    `json:"from"`            // the address mail from this account is sent as
	OAuth   string    `json:"oauth,omitempty"` // "google" | "microsoft": the credential is an OAuth token (XOAUTH2), not a password
}

// Sink is the local cache the mail goes into (davhub.Client).
type Sink interface {
	MailFolderID(name string) (string, error)
	MailImport(folderID string, raw []byte, seen bool, received time.Time) (string, error)
}

// Seen remembers what was pulled already (store.Store).
type Seen interface {
	SyncedGet(account, key string) (string, bool)
	SyncedSet(account, key, value string)
}

func (s ServerCfg) addr() string { return net.JoinHostPort(s.Host, strconv.Itoa(s.Port)) }

func dialIMAP(c ServerCfg, pass string) (*imapclient.Client, error) {
	opts := &imapclient.Options{TLSConfig: tlsConfig(c)}
	var cl *imapclient.Client
	var err error
	switch c.TLS {
	case "tls":
		cl, err = imapclient.DialTLS(c.addr(), opts)
	case "starttls":
		cl, err = imapclient.DialStartTLS(c.addr(), opts)
	case "plain":
		cl, err = imapclient.DialInsecure(c.addr(), opts)
	default:
		return nil, fmt.Errorf("unknown TLS mode %q", c.TLS)
	}
	if err != nil {
		return nil, err
	}
	if tok, ok := isCred(pass); ok { // an OAuth access token: XOAUTH2
		if err := cl.Authenticate(xoauth2{c.User, tok}); err != nil {
			cl.Close()
			return nil, fmt.Errorf("login refused: %w", err)
		}
		return cl, nil
	}
	if err := cl.Login(c.User, pass).Wait(); err != nil {
		cl.Close()
		return nil, fmt.Errorf("login refused: %w", err)
	}
	return cl, nil
}

// TestIMAP logs in and lists the folders (what the Connections page's Test button runs).
func TestIMAP(c ServerCfg, pass string) ([]string, error) {
	cl, err := dialIMAP(c, pass)
	if err != nil {
		return nil, err
	}
	defer cl.Close()
	l, err := cl.List("", "*", nil).Collect()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, m := range l {
		out = append(out, m.Mailbox)
	}
	return out, nil
}

// SyncIMAP pulls the recent messages of the configured folders into the sink; messages already pulled (by folder, UIDVALIDITY and UID)
// are skipped. At most maxMsgs are imported per run, so a big mailbox fills in over several runs. It returns how many were imported.
func SyncIMAP(ctx context.Context, account, accName string, c MailCfg, pass string, sink Sink, seen Seen, maxMsgs int) (int, error) {
	if c.Months <= 0 {
		c.Months = 3
	}
	if len(c.Folders) == 0 {
		c.Folders = []string{"INBOX"}
	}
	cl, err := dialIMAP(c.IMAP, pass)
	if err != nil {
		return 0, err
	}
	defer cl.Close()
	since := time.Now().AddDate(0, -c.Months, 0)
	total := 0
	for _, folder := range c.Folders {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		sel, err := cl.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait()
		if err != nil {
			return total, fmt.Errorf("folder %s: %w", folder, err)
		}
		sd, err := cl.UIDSearch(&imap.SearchCriteria{Since: since}, nil).Wait()
		if err != nil {
			return total, err
		}
		var todo []imap.UID
		for _, u := range sd.AllUIDs() {
			if _, done := seen.SyncedGet(account, fmt.Sprintf("imap:%s:%d:%d", folder, sel.UIDValidity, u)); !done {
				todo = append(todo, u)
			}
		}
		if len(todo) == 0 {
			continue
		}
		hubFolder, err := sink.MailFolderID(accName + " / " + folder)
		if err != nil {
			return total, err
		}
		for i := 0; i < len(todo) && total < maxMsgs; i += 10 {
			j := i + 10
			if j > len(todo) {
				j = len(todo)
			}
			var set imap.UIDSet
			for _, u := range todo[i:j] {
				set.AddNum(u)
			}
			msgs, err := cl.Fetch(set, &imap.FetchOptions{UID: true, Flags: true, InternalDate: true, BodySection: []*imap.FetchItemBodySection{{Peek: true}}}).Collect()
			if err != nil {
				return total, err
			}
			for _, m := range msgs {
				if total >= maxMsgs {
					break
				}
				var raw []byte
				for _, b := range m.BodySection {
					raw = b.Bytes
				}
				if len(raw) == 0 {
					continue
				}
				isSeen := false
				for _, f := range m.Flags {
					if f == imap.FlagSeen {
						isSeen = true
					}
				}
				if _, err := sink.MailImport(hubFolder, raw, isSeen, m.InternalDate); err != nil {
					return total, err
				}
				seen.SyncedSet(account, fmt.Sprintf("imap:%s:%d:%d", folder, sel.UIDValidity, m.UID), "1")
				total++
			}
		}
	}
	return total, nil
}

// ---- outgoing: relayed through the account's own SMTP server, the copy appended to its Sent folder ----

func smtpClient(c ServerCfg) (*smtp.Client, error) {
	switch c.TLS {
	case "tls":
		conn, err := tls.Dial("tcp", c.addr(), tlsConfig(c))
		if err != nil {
			return nil, err
		}
		return smtp.NewClient(conn, c.Host)
	case "starttls", "plain":
		conn, err := net.DialTimeout("tcp", c.addr(), 20*time.Second)
		if err != nil {
			return nil, err
		}
		cl, err := smtp.NewClient(conn, c.Host)
		if err != nil {
			return nil, err
		}
		if c.TLS == "starttls" {
			if err := cl.StartTLS(tlsConfig(c)); err != nil {
				cl.Close()
				return nil, err
			}
		}
		return cl, nil
	}
	return nil, fmt.Errorf("unknown TLS mode %q", c.TLS)
}

// TestSMTP connects and authenticates (no mail is sent).
func TestSMTP(c ServerCfg, pass string) error {
	cl, err := smtpClient(c)
	if err != nil {
		return err
	}
	defer cl.Close()
	if ok, _ := cl.Extension("AUTH"); ok {
		user := c.User
		if err := cl.Auth(smtpAuth(user, pass, c.Host)); err != nil {
			return fmt.Errorf("login refused: %w", err)
		}
	}
	cl.Quit() // the server may close without a clean reply; the login already worked
	return nil
}

// Relay sends the message through the account's SMTP server and appends a copy to the account's Sent folder.
func Relay(c MailCfg, pass, from string, to []string, raw []byte) error {
	if len(to) == 0 {
		return errors.New("no recipient")
	}
	cl, err := smtpClient(c.SMTP)
	if err != nil {
		return err
	}
	defer cl.Close()
	if ok, _ := cl.Extension("AUTH"); ok {
		user := c.SMTP.User
		if user == "" {
			user = c.IMAP.User
		}
		if err := cl.Auth(smtpAuth(user, pass, c.SMTP.Host)); err != nil {
			return fmt.Errorf("SMTP login refused: %w", err)
		}
	}
	if err := cl.Mail(from); err != nil {
		return err
	}
	for _, r := range to {
		if err := cl.Rcpt(r); err != nil {
			return fmt.Errorf("recipient %s refused: %w", r, err)
		}
	}
	w, err := cl.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(raw); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	cl.Quit()
	return appendSent(c, pass, raw)
}

func appendSent(c MailCfg, pass string, raw []byte) error {
	cl, err := dialIMAP(c.IMAP, pass)
	if err != nil {
		return fmt.Errorf("sent, but could not file the copy: %w", err)
	}
	defer cl.Close()
	sent := "Sent"
	if l, err := cl.List("", "*", nil).Collect(); err == nil {
		for _, m := range l {
			for _, a := range m.Attrs {
				if a == imap.MailboxAttrSent {
					sent = m.Mailbox
				}
			}
		}
	}
	cmd := cl.Append(sent, int64(len(raw)), &imap.AppendOptions{Flags: []imap.Flag{imap.FlagSeen}, Time: time.Now()})
	if _, err := cmd.Write(raw); err != nil {
		return err
	}
	if err := cmd.Close(); err != nil {
		return err
	}
	if _, err := cmd.Wait(); err != nil {
		return fmt.Errorf("sent, but could not file the copy in %s: %w", sent, err)
	}
	return nil
}

// BuildMessage makes a plain-text RFC 5322 message for Relay (the hub's composer gives subject and body).
func BuildMessage(from string, to []string, subject, body string) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n",
		from, strings.Join(to, ", "), strings.NewReplacer("\r", " ", "\n", " ").Replace(subject), time.Now().Format(time.RFC1123Z))
	b.WriteString(strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", "\r\n"))
	return b.Bytes()
}

// BuildMessageWith is BuildMessage with files: the text, then each file as an attachment (never inline), in base64.
func BuildMessageWith(from string, to []string, subject, body string, files []davhub.FileData) []byte {
	if len(files) == 0 {
		return BuildMessage(from, to, subject, body)
	}
	var parts bytes.Buffer
	w := multipart.NewWriter(&parts)
	text, _ := w.CreatePart(textproto.MIMEHeader{"Content-Type": {"text/plain; charset=utf-8"}, "Content-Transfer-Encoding": {"8bit"}})
	text.Write([]byte(strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", "\r\n")))
	for _, f := range files {
		name := davhub.SafeName(f.Name)
		p, _ := w.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {mime.FormatMediaType(f.Type, map[string]string{"name": name})},
			"Content-Disposition":       {mime.FormatMediaType("attachment", map[string]string{"filename": name})},
			"Content-Transfer-Encoding": {"base64"},
		})
		enc := base64.StdEncoding.EncodeToString(f.Data)
		for len(enc) > 76 {
			p.Write([]byte(enc[:76] + "\r\n"))
			enc = enc[76:]
		}
		p.Write([]byte(enc + "\r\n"))
	}
	w.Close()
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=%s\r\n\r\n",
		from, strings.Join(to, ", "), strings.NewReplacer("\r", " ", "\n", " ").Replace(subject), time.Now().Format(time.RFC1123Z), w.Boundary())
	b.Write(parts.Bytes())
	return b.Bytes()
}

// smtpAuth is PLAIN with a password, XOAUTH2 with an OAuth access token.
func smtpAuth(user, pass, host string) smtp.Auth {
	if tok, ok := isCred(pass); ok {
		return smtpXOAuth2{user, tok}
	}
	return smtp.PlainAuth("", user, pass, host)
}

// tlsConfig verifies the server's certificate the usual way, or, with a pin, accepts exactly the certificate with that SHA-256 fingerprint. A
// certificate that is not trusted is reported with its fingerprint, so the user can pin it after checking it is their own server.
func tlsConfig(c ServerCfg) *tls.Config {
	return &tls.Config{
		ServerName: c.Host, MinVersion: tls.VersionTLS12, InsecureSkipVerify: true, // verified below
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("the server sent no certificate")
			}
			leaf := cs.PeerCertificates[0]
			sum := sha256.Sum256(leaf.Raw)
			fp := hex.EncodeToString(sum[:])
			if pin := strings.ToLower(strings.NewReplacer(":", "", " ", "").Replace(c.Pin)); pin != "" {
				if pin == fp {
					return nil
				}
				return fmt.Errorf("the server's certificate (SHA-256 %s) is not the pinned one", fp)
			}
			inter := x509.NewCertPool()
			for _, x := range cs.PeerCertificates[1:] {
				inter.AddCert(x)
			}
			if _, err := leaf.Verify(x509.VerifyOptions{DNSName: c.Host, Intermediates: inter}); err != nil {
				return fmt.Errorf("the server's certificate is not trusted (%v). Its SHA-256 fingerprint is %s: if this is your own server (for example Proton Mail Bridge), paste it into the fingerprint field to trust exactly this certificate", err, fp)
			}
			return nil
		},
	}
}
