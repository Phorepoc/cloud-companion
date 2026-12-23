// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package hub

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/davhub"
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
