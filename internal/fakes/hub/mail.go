// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package hub

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// The owner's mail, as internal/davhub asks for it over JMAP (/jmap/session and /jmap): the folders with their roles, a list of a
// folder (newest first, a page at a time, or only what a search finds), a message with its text and HTML bodies, the seen mark,
// moving, deleting, and sending (the draft is created, submitted and filed in Sent; a message to the owner also arrives in the
// Inbox). A new server has a few messages, one of them an HTML message with what a mail app must not run or load, and enough
// older ones for a second page.

const mailAccount = "acc1"

type address struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type mail struct {
	ID        string
	Subject   string
	From, To  []address
	Received  time.Time
	Text      string
	HTML      string
	Keywords  map[string]bool
	Boxes     map[string]bool
	MessageID string
	Attach    bool
	Parts     []part
}

// part is a file of a message; its bytes are a blob.
type part struct {
	PartID      string `json:"partId"`
	BlobID      string `json:"blobId"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Disposition string `json:"disposition"`
	Cid         string `json:"cid,omitempty"`
	Size        int    `json:"size"`
}

// Banner is a picture that can be seen (240 by 60, three bands of colour), for the message that carries one.
var Banner = func() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 240, 60))
	bands := []color.RGBA{{0x0b, 0x5c, 0xad, 0xff}, {0x2e, 0x9b, 0xd6, 0xff}, {0xf2, 0xb1, 0x34, 0xff}}
	for y := 0; y < 60; y++ {
		for x := 0; x < 240; x++ {
			img.SetRGBA(x, y, bands[y/20])
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}()

// attach gives a message a file.
func (s *Server) attach(m *mail, name, kind, disposition, cid string, data []byte) {
	s.n++
	id := fmt.Sprintf("blob%d", s.n)
	s.blobs[id] = data
	m.Parts = append(m.Parts, part{PartID: fmt.Sprintf("p%d", len(m.Parts)+2), BlobID: id, Name: name, Type: kind, Disposition: disposition, Cid: cid, Size: len(data)})
	m.Attach = m.Attach || disposition == "attachment"
}

var mailboxes = []struct{ ID, Name, Role string }{
	{"mb-inbox", "Inbox", "inbox"}, {"mb-drafts", "Drafts", "drafts"}, {"mb-sent", "Sent", "sent"},
	{"mb-archive", "Archive", "archive"}, {"mb-junk", "Junk", "junk"}, {"mb-trash", "Trash", "trash"},
}

func (s *Server) seedMail() {
	now := time.Now().UTC().Truncate(time.Second)
	add := func(age time.Duration, from address, subject, text, html string, seen, attach bool) {
		s.n++
		id := fmt.Sprintf("m%d", s.n)
		s.mails[id] = &mail{ID: id, Subject: subject, From: []address{from}, To: []address{{"Owner", Owner}}, Received: now.Add(-age), Text: text, HTML: html,
			Keywords: map[string]bool{"$seen": seen}, Boxes: map[string]bool{"mb-inbox": true}, MessageID: id + "@hub.lan", Attach: attach}
	}
	ada, grace := address{"Ada Lovelace", "ada@hub.lan"}, address{"Grace Hopper", "grace@hub.lan"}
	add(20*time.Minute, ada, "Lunch on Friday?", "Hi,\n\nare you free for lunch on Friday? The place by the harbour has a table at one.\n\nAda", "", false, false)
	add(3*time.Hour, address{"City Library", "news@library.example"}, "Your books are due next week",
		"Your books are due next week.\n\nRenew them on the library's site.",
		`<html><head><style>p{color:red}</style><script>document.title='ran'</script></head><body><h1>Your books are due</h1>`+
			`<p>Two books are due <b>next week</b>. <a href="https://library.example/renew">Renew them</a> on the library's site.</p>`+
			`<img src="https://library.example/track.gif" width="1" height="1"><ul><li>The Analytical Engine</li><li>Notes on the Compiler</li></ul></body></html>`, false, false)
	add(26*time.Hour, grace, "The report, as promised", "The report is attached.\n\nGrace", "", true, true)
	// its files: a document, and one whose name and type are a trap (folders, a hidden real ending, a page called a picture)
	report := s.mails[fmt.Sprintf("m%d", s.n)]
	s.attach(report, "report.pdf", "application/pdf", "attachment", "", []byte("%PDF-1.4\n% the report\n"))
	s.attach(report, "../../etc/holiday\u202egpj.html", "image/jpeg", "attachment", "", []byte("<html><script>document.title='ran'</script></html>"))
	// in Junk: a message with a picture of its own, one from outside, one from inside the network, and a page called a picture
	s.n++
	fest := &mail{ID: fmt.Sprintf("m%d", s.n), Subject: "Harbour festival programme", From: []address{{"Harbour Festival", "news@festival.example"}}, To: []address{{"Owner", Owner}},
		Received: now.Add(-50 * time.Hour), Text: "The programme is out.", Keywords: map[string]bool{"$seen": true}, Boxes: map[string]bool{"mb-junk": true}, MessageID: "fest@festival.example",
		HTML: `<html><body><p>The programme is out.</p><img src="cid:banner@festival" alt="Festival banner" width="240" height="60" onerror="document.title='ran'">` +
			`<img src="http://203.0.113.7/outside.png" alt="From outside"><img src="http://192.168.200.201/inside.png" alt="From inside">` +
			`<img src="cid:page@festival" alt="A page"><script>document.title='ran'</script></body></html>`}
	s.mails[fest.ID] = fest
	s.attach(fest, "banner.png", "image/png", "inline", "banner@festival", Banner)
	s.attach(fest, "page.png", "image/png", "inline", "page@festival", []byte("<html><script>document.title='ran'</script></html>"))
	s.attach(fest, "programme.txt", "text/plain", "attachment", "", []byte("Friday: boats.\nSaturday: music.\n"))
	for i := 1; i <= 34; i++ {
		add(time.Duration(48+i*24)*time.Hour, address{"Weekly Digest", "digest@lists.example"}, fmt.Sprintf("Weekly digest %d", 35-i), fmt.Sprintf("This is digest number %d.", 35-i), "", true, false)
	}
}

func (m *mail) preview() string {
	p := strings.Join(strings.Fields(m.Text), " ")
	if len(p) > 120 {
		p = p[:120]
	}
	return p
}

func (m *mail) json() map[string]any {
	out := map[string]any{"id": m.ID, "subject": m.Subject, "from": m.From, "to": m.To, "receivedAt": m.Received.Format(time.RFC3339), "preview": m.preview(),
		"keywords": m.Keywords, "mailboxIds": m.Boxes, "hasAttachment": m.Attach, "messageId": []string{m.MessageID},
		"textBody": []map[string]string{{"partId": "1"}}, "bodyValues": map[string]any{"1": map[string]string{"value": m.Text}}}
	parts := m.Parts
	if parts == nil {
		parts = []part{}
	}
	out["attachments"] = parts
	if m.HTML != "" {
		out["htmlBody"] = []map[string]string{{"partId": "2"}}
		out["bodyValues"] = map[string]any{"1": map[string]string{"value": m.Text}, "2": map[string]string{"value": m.HTML}}
	} else {
		out["htmlBody"] = out["textBody"]
	}
	return out
}

func (s *Server) jmap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/jmap/session" {
		json.NewEncoder(w).Encode(map[string]any{"primaryAccounts": map[string]string{"urn:ietf:params:jmap:mail": mailAccount, "urn:ietf:params:jmap:submission": mailAccount}})
		return
	}
	// blobs: /jmap/download/<account>/<blob>/<name> and /jmap/upload/<account>/
	if rest, ok := strings.CutPrefix(r.URL.Path, "/jmap/download/"+mailAccount+"/"); ok {
		id, _, _ := strings.Cut(rest, "/")
		s.mu.Lock()
		b, found := s.blobs[id]
		s.mu.Unlock()
		if !found {
			http.Error(w, "no such blob", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(b)
		return
	}
	if r.URL.Path == "/jmap/upload/"+mailAccount+"/" && r.Method == "POST" {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
		if err != nil {
			http.Error(w, "too large", http.StatusRequestEntityTooLarge)
			return
		}
		s.mu.Lock()
		s.n++
		id := fmt.Sprintf("blob%d", s.n)
		s.blobs[id] = b
		s.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{"accountId": mailAccount, "blobId": id, "type": r.Header.Get("Content-Type"), "size": len(b)})
		return
	}
	var req struct {
		MethodCalls [][]json.RawMessage `json:"methodCalls"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []any
	queried := []string{}          // the ids of this request's Email/query, for the "#ids" of the Email/get after it
	created := map[string]string{} // creation id -> id, for "#d"
	for _, c := range req.MethodCalls {
		if len(c) != 3 {
			continue
		}
		var name, tag string
		json.Unmarshal(c[0], &name)
		json.Unmarshal(c[2], &tag)
		var a map[string]json.RawMessage
		json.Unmarshal(c[1], &a)
		var res any
		switch name {
		case "Mailbox/get":
			var list []map[string]any
			for _, b := range mailboxes {
				total, unread := 0, 0
				for _, m := range s.mails {
					if m.Boxes[b.ID] {
						total++
						if !m.Keywords["$seen"] {
							unread++
						}
					}
				}
				list = append(list, map[string]any{"id": b.ID, "name": b.Name, "role": b.Role, "totalEmails": total, "unreadEmails": unread})
			}
			res = map[string]any{"list": list}
		case "Email/query":
			var f struct {
				InMailbox  string `json:"inMailbox"`
				Text       string `json:"text"`
				NotKeyword string `json:"notKeyword"`
			}
			json.Unmarshal(a["filter"], &f)
			var pos, limit int
			json.Unmarshal(a["position"], &pos)
			json.Unmarshal(a["limit"], &limit)
			var found []*mail
			text := strings.ToLower(f.Text)
			for _, m := range s.mails {
				if (f.InMailbox == "" || m.Boxes[f.InMailbox]) && (f.NotKeyword == "" || !m.Keywords[f.NotKeyword]) && (text == "" || strings.Contains(strings.ToLower(m.Subject+"\n"+m.Text+"\n"+m.From[0].Name+"\n"+m.From[0].Email), text)) {
					found = append(found, m)
				}
			}
			sort.Slice(found, func(i, j int) bool {
				if !found[i].Received.Equal(found[j].Received) {
					return found[i].Received.After(found[j].Received)
				}
				return found[i].ID > found[j].ID
			})
			queried = []string{}
			for i := pos; i < len(found) && (limit <= 0 || i < pos+limit); i++ {
				queried = append(queried, found[i].ID)
			}
			res = map[string]any{"total": len(found), "ids": queried, "position": pos}
		case "Email/get":
			ids := queried
			if raw, ok := a["ids"]; ok {
				ids = nil
				json.Unmarshal(raw, &ids)
			}
			list := []any{}
			for _, id := range ids {
				if m := s.mails[id]; m != nil {
					list = append(list, m.json())
				}
			}
			res = map[string]any{"list": list}
		case "Email/set":
			done := map[string]any{}
			var upd map[string]map[string]json.RawMessage
			json.Unmarshal(a["update"], &upd)
			notUpdated := map[string]any{}
			for id, patch := range upd {
				if !s.patchMail(strings.TrimPrefix(id, "#"), created, patch) {
					notUpdated[id] = map[string]string{"type": "notFound"}
				}
			}
			var destroy []string
			json.Unmarshal(a["destroy"], &destroy)
			notDestroyed := map[string]any{}
			for _, id := range destroy {
				if s.mails[id] == nil {
					notDestroyed[id] = map[string]string{"type": "notFound"}
				}
				delete(s.mails, id)
			}
			var create map[string]struct {
				MailboxIDs map[string]bool                   `json:"mailboxIds"`
				Keywords   map[string]bool                   `json:"keywords"`
				Subject    string                            `json:"subject"`
				BodyValues map[string]struct{ Value string } `json:"bodyValues"`
			}
			json.Unmarshal(a["create"], &create)
			var people map[string]struct{ From, To []address }
			json.Unmarshal(a["create"], &people)
			var shapes map[string]struct {
				BodyStructure bodyPart `json:"bodyStructure"`
			}
			json.Unmarshal(a["create"], &shapes)
			made := map[string]any{}
			notCreated := map[string]any{}
			for k, d := range create {
				s.n++
				id := fmt.Sprintf("m%d", s.n)
				m := &mail{ID: id, Subject: d.Subject, From: people[k].From, To: people[k].To, Received: time.Now().UTC().Truncate(time.Second), Text: d.BodyValues["1"].Value,
					HTML: d.BodyValues["2"].Value, Keywords: d.Keywords, Boxes: d.MailboxIDs, MessageID: id + "@hub.lan"}
				if m.Keywords == nil {
					m.Keywords = map[string]bool{}
				}
				if len(m.From) == 0 {
					m.From = []address{{"Owner", Owner}}
				}
				missing := false
				shapes[k].BodyStructure.files(func(p bodyPart) { // the files of the message: stored blobs, by their ids
					if b, ok := s.blobs[p.BlobID]; ok {
						m.Parts = append(m.Parts, part{PartID: fmt.Sprintf("p%d", len(m.Parts)+2), BlobID: p.BlobID, Name: p.Name, Type: p.Type, Disposition: p.Disposition, Size: len(b)})
						m.Attach = true
					} else {
						missing = true
					}
				})
				if missing {
					notCreated[k] = map[string]string{"type": "blobNotFound", "description": "a file of the message is not stored"}
					continue
				}
				s.mails[id] = m
				created[k] = id
				made[k] = map[string]string{"id": id}
			}
			done["created"], done["notCreated"], done["notUpdated"], done["notDestroyed"] = made, notCreated, notUpdated, notDestroyed
			res = done
		case "Identity/get":
			res = map[string]any{"list": []map[string]string{{"id": "idn1", "name": "Owner", "email": Owner}}}
		case "EmailSubmission/set":
			var create map[string]struct{ EmailID string }
			json.Unmarshal(a["create"], &create)
			var after map[string]map[string]json.RawMessage
			json.Unmarshal(a["onSuccessUpdateEmail"], &after)
			made := map[string]any{}
			for k, sub := range create {
				id := created[strings.TrimPrefix(sub.EmailID, "#")]
				m := s.mails[id]
				if m == nil {
					continue
				}
				made[k] = map[string]string{"id": "sub-" + id}
				if patch, ok := after["#"+k]; ok {
					s.patchMail(id, created, patch)
				}
				m.Keywords["$seen"] = true
				for _, to := range m.To { // the owner's own address: the message also arrives
					if strings.EqualFold(to.Email, Owner) {
						s.n++
						in := *m
						in.ID, in.Keywords, in.Boxes = fmt.Sprintf("m%d", s.n), map[string]bool{}, map[string]bool{"mb-inbox": true}
						s.mails[in.ID] = &in
					}
				}
			}
			res = map[string]any{"created": made}
		default:
			out = append(out, []any{"error", map[string]string{"type": "unknownMethod"}, tag})
			continue
		}
		out = append(out, []any{name, res, tag})
	}
	json.NewEncoder(w).Encode(map[string]any{"methodResponses": out})
}

// patchMail applies an Email/set update: "keywords/<name>" (true, or null to take it away) and "mailboxIds" (the folders it is in from now on).
func (s *Server) patchMail(id string, created map[string]string, patch map[string]json.RawMessage) bool {
	if c, ok := created[id]; ok {
		id = c
	}
	m := s.mails[id]
	if m == nil {
		return false
	}
	for k, v := range patch {
		switch {
		case strings.HasPrefix(k, "keywords/"):
			var on bool
			json.Unmarshal(v, &on)
			if on {
				m.Keywords[strings.TrimPrefix(k, "keywords/")] = true
			} else {
				delete(m.Keywords, strings.TrimPrefix(k, "keywords/"))
			}
		case k == "mailboxIds":
			boxes := map[string]bool{}
			json.Unmarshal(v, &boxes)
			m.Boxes = boxes
		}
	}
	return true
}

// bodyPart is a part of a message being created (JMAP's bodyStructure).
type bodyPart struct {
	BlobID      string     `json:"blobId"`
	Name        string     `json:"name"`
	Type        string     `json:"type"`
	Disposition string     `json:"disposition"`
	SubParts    []bodyPart `json:"subParts"`
}

func (p bodyPart) files(each func(bodyPart)) {
	if p.BlobID != "" {
		each(p)
	}
	for _, c := range p.SubParts {
		c.files(each)
	}
}
