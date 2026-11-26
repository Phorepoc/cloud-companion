// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package hub

import (
	"net/http"
	"net/http/httptest"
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
