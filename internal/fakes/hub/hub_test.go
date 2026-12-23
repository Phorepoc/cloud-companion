// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package hub

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/davhub"
	"github.com/phorepoc/cloud-companion/internal/mailpics"
	"github.com/phorepoc/cloud-companion/internal/proto"
)

// The real hub client works against the fake: contacts and events are created, listed, changed and deleted, and a stale
// ETag is refused as Stalwart refuses it.
func TestHubClientRoundTrip(t *testing.T) {
	ts := httptest.NewServer(New())
	defer ts.Close()
	c := &davhub.Client{URL: ts.URL, Owner: Owner, Token: Token, HTTP: http.DefaultClient}

	ct, err := c.SaveContact(proto.Contact{Name: "Ada Lovelace", Given: "Ada", Family: "Lovelace", Phones: []proto.Labeled{{Type: "cell", Value: "+44 1"}}})
	if err != nil || ct.Href == "" || ct.ETag == "" {
		t.Fatalf("create: %+v %v", ct, err)
	}
	list, err := c.Contacts()
	if err != nil || len(list) != 1 || list[0].Name != "Ada Lovelace" || len(list[0].Phones) != 1 || list[0].Phones[0].Value != "+44 1" {
		t.Fatalf("list: %+v %v", list, err)
	}
	old := ct.ETag
	ct.Org = "Analytical Engines"
	if ct, err = c.SaveContact(ct); err != nil || ct.ETag == old {
		t.Fatalf("update: %+v %v", ct, err)
	}
	stale := ct
	stale.ETag = old
	if _, err := c.SaveContact(stale); err == nil {
		t.Fatal("a stale edit was saved")
	}
	if err := c.Delete("card", ct.Href, old); err == nil {
		t.Fatal("deleted with a stale etag")
	}
	if err := c.Delete("card", ct.Href, ct.ETag); err != nil {
		t.Fatal(err)
	}
	if list, _ := c.Contacts(); len(list) != 0 {
		t.Fatalf("still listed: %+v", list)
	}

	ev, err := c.SaveEvent(proto.Event{Title: "Stand-up", Start: "2026-12-01T09:00:00Z", End: "2026-12-01T09:15:00Z", Location: "Kitchen"})
	if err != nil {
		t.Fatal(err)
	}
	evs, err := c.Events("", "")
	if err != nil || len(evs) != 1 || evs[0].Title != "Stand-up" || evs[0].Location != "Kitchen" || evs[0].Href != ev.Href {
		t.Fatalf("events: %+v %v", evs, err)
	}
	if err := c.Delete("cal", ev.Href, evs[0].ETag); err != nil {
		t.Fatal(err)
	}
}

func TestNeedsTheToken(t *testing.T) {
	ts := httptest.NewServer(New())
	defer ts.Close()
	c := &davhub.Client{URL: ts.URL, Owner: Owner, Token: "wrong", HTTP: http.DefaultClient}
	if _, err := c.Contacts(); err == nil {
		t.Fatal("listed without the token")
	}
}

// The real hub client reads and handles the fake's mail: the folders, a page of the Inbox and what a search finds in it, a message
// (its HTML made safe), the read mark, a move, the two steps of deleting, and a message sent to the owner's own address.
func TestHubClientMail(t *testing.T) {
	ts := httptest.NewServer(New())
	defer ts.Close()
	c := &davhub.Client{URL: ts.URL, Owner: Owner, Token: Token, HTTP: http.DefaultClient}

	folders, err := c.MailFolders()
	if err != nil || len(folders) != 6 {
		t.Fatalf("folders: %+v %v", folders, err)
	}
	box := map[string]proto.MailFolder{}
	for _, f := range folders {
		box[f.Role] = f
	}
	if in := box["inbox"]; in.Total != 37 || in.Unread != 2 {
		t.Fatalf("inbox: %+v", in)
	}
	list, total, err := c.MailList(box["inbox"].ID, 0, "")
	if err != nil || total != 37 || len(list) != 30 || list[0].Subject != "Lunch on Friday?" || !list[0].Unread || list[0].FromAddr != "ada@hub.lan" || !list[2].Attach {
		t.Fatalf("list: %d of %d, first %+v, %v", len(list), total, list[0], err)
	}
	if more, _, err := c.MailList(box["inbox"].ID, 30, ""); err != nil || len(more) != 7 {
		t.Fatalf("the second page: %d %v", len(more), err)
	}
	if found, n, err := c.MailList(box["inbox"].ID, 0, "library"); err != nil || n != 1 || len(found) != 1 || found[0].Subject != "Your books are due next week" {
		t.Fatalf("search: %+v %d %v", found, n, err)
	}
	m, err := c.MailRead(list[1].ID)
	if err != nil || m.Safe == "" || strings.Contains(m.Safe, "script") || strings.Contains(m.Safe, "<img") || !strings.Contains(m.Safe, "next week") || !strings.Contains(m.Text, "Renew them") {
		t.Fatalf("read: %+v %v", m, err)
	}
	if err := c.MailMark(list[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if err := c.MailMove(list[0].ID, "archive"); err != nil {
		t.Fatal(err)
	}
	if l, n, _ := c.MailList(box["archive"].ID, 0, ""); n != 1 || l[0].Unread {
		t.Fatalf("moved and read: %+v", l)
	}
	// deleting: to Trash first, for good from there
	if err := c.MailDelete(list[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, n, _ := c.MailList(box["trash"].ID, 0, ""); n != 1 {
		t.Fatalf("in Trash: %d", n)
	}
	if err := c.MailDelete(list[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.MailRead(list[0].ID); err == nil {
		t.Fatal("deleted for good: it must be gone")
	}
	if err := c.MailSend(Owner, "A note to myself", "Remember the milk.", "", ""); err != nil {
		t.Fatal(err)
	}
	if l, n, _ := c.MailList(box["sent"].ID, 0, ""); n != 1 || l[0].Subject != "A note to myself" || l[0].Unread {
		t.Fatalf("sent: %+v", l)
	}
	if l, _, _ := c.MailList(box["inbox"].ID, 0, ""); l[0].Subject != "A note to myself" || !l[0].Unread {
		t.Fatalf("arrived: %+v", l[0])
	}
	if _, n, _ := c.MailList(box["drafts"].ID, 0, ""); n != 0 {
		t.Fatalf("nothing stays in Drafts: %d", n)
	}
}

// The files of a message and the pictures of its formatted view, through the real hub client: listed under safe names, read by
// message and part only, uploaded and sent, forwarded; pictures only when asked, and then only what the rules allow.
func TestHubClientMailFiles(t *testing.T) {
	ts := httptest.NewServer(New())
	defer ts.Close()
	c := &davhub.Client{URL: ts.URL, Owner: Owner, Token: Token, HTTP: http.DefaultClient}
	folders, err := c.MailFolders()
	if err != nil {
		t.Fatal(err)
	}
	box := map[string]string{}
	for _, f := range folders {
		box[f.Role] = f.ID
	}
	find := func(folder, subject string) string {
		t.Helper()
		list, _, err := c.MailList(box[folder], 0, subject)
		if err != nil || len(list) == 0 {
			t.Fatalf("no %q in %s: %v", subject, folder, err)
		}
		return list[0].ID
	}
	read := func(id, part string) (string, string) {
		t.Helper()
		name, _, r, err := c.MailFile(id, part)
		if err != nil {
			t.Fatalf("file %s of %s: %v", part, id, err)
		}
		defer r.Close()
		b, _ := io.ReadAll(r)
		return name, string(b)
	}

	// listed: the names made safe, the sender's types not passed on
	report := find("inbox", "report")
	m, err := c.MailRead(report)
	if err != nil || len(m.Files) != 2 || m.Files[0].Name != "report.pdf" || m.Files[1].Name != "holidaygpj.html" || m.Files[0].Size != 22 {
		t.Fatalf("the report's files: %+v %v", m.Files, err)
	}
	if name, body := read(report, m.Files[0].ID); name != "report.pdf" || !strings.HasPrefix(body, "%PDF-1.4") {
		t.Errorf("report.pdf: %q %q", name, body)
	}
	// read by message and part only
	fest := find("junk", "festival")
	for why, ask := range map[string][2]string{"a part that is not there": {report, "p99"}, "no part": {report, ""}, "another message's part": {find("inbox", "Lunch"), m.Files[0].ID},
		"a blob id in place of a part": {report, "blob40"}, "a message that is not there": {"m9999", m.Files[0].ID}} {
		if _, _, r, err := c.MailFile(ask[0], ask[1]); err == nil {
			r.Close()
			t.Errorf("%s was opened", why)
		}
	}

	// pictures: counted but never shown unless asked; the message's own picture is not listed as a file
	f, err := c.MailRead(fest)
	if err != nil || f.Pics != 4 || f.PicsIn || strings.Contains(f.Safe, "<img") || len(f.Files) != 1 || f.Files[0].Name != "programme.txt" {
		t.Fatalf("the festival message, not asked: pics %d in %v files %+v %v\n%s", f.Pics, f.PicsIn, f.Files, err, f.Safe)
	}
	// asked: its own picture is there; the one from a reserved address, the one from inside the network and the page called a
	// picture are left out
	f, err = c.MailReadPictures(context.Background(), fest, mailpics.NewFetcher())
	if err != nil || !f.PicsIn || f.PicsLeft != 3 || strings.Count(f.Safe, "<img") != 1 || !strings.Contains(f.Safe, `src="data:image/png;base64,`) || !strings.Contains(f.Safe, `alt="Festival banner"`) {
		t.Fatalf("the festival message, asked: in %v left %d %v\n%s", f.PicsIn, f.PicsLeft, err, f.Safe)
	}
	for _, bad := range []string{"script", "onerror", "192.168", "203.0.113", "cid:", "http://"} {
		if strings.Contains(f.Safe, bad) {
			t.Errorf("the formatted view with pictures has %q:\n%s", bad, f.Safe)
		}
	}
	// a message without pictures is the same either way
	if l, err := c.MailReadPictures(context.Background(), find("inbox", "Lunch"), mailpics.NewFetcher()); err != nil || l.PicsIn || l.Pics != 0 {
		t.Errorf("a message without pictures: %+v %v", l, err)
	}

	// send: an uploaded file and a forwarded one
	up, err := c.MailUpload("../notes\u202e.txt", strings.NewReader("line one\n"))
	if err != nil || up.Name != "notes.txt" || up.Size != 9 || up.ID == "" {
		t.Fatalf("upload: %+v %v", up, err)
	}
	attach, err := c.MailAttachments([]string{up.ID}, report, []string{m.Files[0].ID})
	if err != nil || len(attach) != 2 {
		t.Fatalf("attachments: %+v %v", attach, err)
	}
	if err := c.MailSendWith(Owner, "With files", "See attached.", "", "", attach); err != nil {
		t.Fatal(err)
	}
	got, err := c.MailRead(find("inbox", "With files"))
	if err != nil || len(got.Files) != 2 || got.Files[0].Name != "notes.txt" || got.Files[1].Name != "report.pdf" || !got.Attach {
		t.Fatalf("the message that arrived: %+v %v", got.Files, err)
	}
	if _, body := read(got.ID, got.Files[0].ID); body != "line one\n" {
		t.Errorf("the uploaded file arrived as %q", body)
	}
	// refused: a made-up id, a part that is not in the forwarded message, an empty file, too many files
	if _, err := c.MailAttachments([]string{"blob1"}, "", nil); err == nil {
		t.Error("a bare blob id was taken as an upload")
	}
	if _, err := c.MailAttachments(nil, report, []string{"p99"}); err == nil {
		t.Error("a part that is not in the message was forwarded")
	}
	if _, err := c.MailUpload("empty.txt", strings.NewReader("")); err == nil {
		t.Error("an empty file was taken")
	}
	many := make([]string, davhub.MaxFiles+1)
	for i := range many {
		many[i] = up.ID
	}
	if _, err := c.MailAttachments(many, "", nil); err == nil {
		t.Error("more files than a message may carry were taken")
	}
	if _, err := c.MailUpload("big.bin", io.LimitReader(zeros{}, davhub.MaxFile+1)); err == nil {
		t.Error("a file over the size limit was taken")
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }
