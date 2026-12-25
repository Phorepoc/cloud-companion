// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package davhub

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/proto"
)

func TestVCardRoundTrip(t *testing.T) {
	src := "BEGIN:VCARD\r\nVERSION:3.0\r\nUID:abc\r\nFN:Ada Lovelace\r\nN:Lovelace;Ada;;;\r\nORG:Analytical\\, Ltd\r\nTEL;TYPE=CELL,VOICE:+44 1\r\nEMAIL;TYPE=INTERNET,WORK:ada@example.org\r\n" +
		"X-CUSTOM:keep me\r\nNOTE:line one\\nline two\r\nPHOTO;ENCODING=b:AAAA\r\n BBBB\r\nEND:VCARD\r\n"
	c, uid, extra := parseVCard(src)
	if uid != "abc" || c.Name != "Ada Lovelace" || c.Family != "Lovelace" || c.Given != "Ada" || c.Org != "Analytical, Ltd" || c.Note != "line one\nline two" {
		t.Fatalf("parsed %+v uid %q", c, uid)
	}
	if len(c.Phones) != 1 || c.Phones[0].Type != "cell" || c.Emails[0].Type != "work" {
		t.Fatalf("labels %+v %+v", c.Phones, c.Emails)
	}
	c.Name = "Ada King"
	out := writeVCard(c, uid, extra)
	for _, want := range []string{"FN:Ada King", "UID:abc", "X-CUSTOM:keep me", "PHOTO;ENCODING=b:AAAABBBB", "TEL;TYPE=CELL:+44 1", "ORG:Analytical\\, Ltd", "NOTE:line one\\nline two"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

func TestICalEditKeepsRuleAlarmAndZone(t *testing.T) {
	src := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VTIMEZONE\r\nTZID:Europe/London\r\nEND:VTIMEZONE\r\nBEGIN:VEVENT\r\nUID:e1\r\nDTSTART;TZID=Europe/London:20261024T090000\r\n" +
		"DTEND;TZID=Europe/London:20261024T100000\r\nSUMMARY:Stand-up\r\nRRULE:FREQ=WEEKLY\r\nBEGIN:VALARM\r\nTRIGGER:-PT10M\r\nEND:VALARM\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	o := parseICal(src)
	if !o.hasEvent || o.ev.Title != "Stand-up" || o.ev.Start != "2026-10-24T08:00:00Z" || o.ev.TZ != "Europe/London" || !o.ev.Recurs || o.startTZ != "Europe/London" {
		t.Fatalf("parsed %+v", o)
	}
	e := o.ev
	e.Title, e.Start, e.End = "Stand-up (moved)", "2026-10-24T09:30:00", "2026-10-24T10:30:00"
	out := writeICal(o, e)
	for _, want := range []string{"SUMMARY:Stand-up (moved)", "DTSTART;TZID=Europe/London:20261024T093000", "RRULE:FREQ=WEEKLY", "BEGIN:VALARM", "TRIGGER:-PT10M", "BEGIN:VTIMEZONE", "END:VCALENDAR"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

func TestICalAllDayAndNew(t *testing.T) {
	out := writeICal(ical{uid: "n1"}, proto.Event{Title: "Holiday", Start: "2026-12-25", End: "2026-12-26", AllDay: true})
	if !strings.Contains(out, "DTSTART;VALUE=DATE:20261225") || !strings.Contains(out, "BEGIN:VCALENDAR") {
		t.Fatalf("new all-day event:\n%s", out)
	}
	o := parseICal(out)
	if !o.ev.AllDay || o.ev.Start != "2026-12-25" || o.ev.Title != "Holiday" {
		t.Fatalf("re-parsed %+v", o.ev)
	}
}

// an edit made from an older copy (another device saved in between): the hub refuses it, and the message says so in plain words
func TestEditOfAChangedContactSaysSo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Write([]byte("BEGIN:VCARD\r\nVERSION:3.0\r\nUID:u1\r\nFN:Ann\r\nEND:VCARD\r\n"))
			return
		}
		w.WriteHeader(http.StatusPreconditionFailed)
	}))
	defer srv.Close()
	c := &Client{URL: srv.URL, Owner: "owner@hub.test", Pass: "x", HTTP: srv.Client()}
	_, err := c.SaveContact(proto.Contact{Href: c.base("card") + "u1.vcf", ETag: `"old"`, Name: "Ann B"})
	if err == nil || !strings.Contains(err.Error(), "changed on another device") || Code(err) != Conflict {
		t.Fatalf("a stale edit: %v (%q)", err, Code(err))
	}
	if err = c.Delete("card", c.base("card")+"u1.vcf", `"old"`); Code(err) != Conflict {
		t.Fatalf("a stale delete: %v (%q)", err, Code(err))
	}
}

// what was deleted on another device: an edit of it, and a second delete, say so, and an app can tell by the kind
func TestWhatWasDeletedElsewhereSaysSo(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	c := &Client{URL: srv.URL, Owner: "owner@hub.test", Pass: "x", HTTP: srv.Client()}
	_, err := c.SaveContact(proto.Contact{Href: c.base("card") + "u1.vcf", ETag: `"old"`, Name: "Ann B"})
	if Code(err) != Gone || !strings.Contains(err.Error(), "deleted on another device") {
		t.Errorf("an edit of a deleted contact: %v (%q)", err, Code(err))
	}
	_, err = c.SaveEvent(proto.Event{Href: c.base("cal") + "e1.ics", Title: "Lunch", Start: "2026-10-25T12:00:00"})
	if Code(err) != Gone {
		t.Errorf("an edit of a deleted event: %v (%q)", err, Code(err))
	}
	if err = c.Delete("card", c.base("card")+"u1.vcf", ""); Code(err) != Gone || !strings.Contains(err.Error(), "already deleted") {
		t.Errorf("a second delete: %v (%q)", err, Code(err))
	}
	// a delete of the version it was read at: a hub refuses that as "not that version" also when nothing is there
	strict := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" && r.Header.Get("If-Match") != "" {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		http.NotFound(w, r)
	}))
	defer strict.Close()
	c = &Client{URL: strict.URL, Owner: "owner@hub.test", Pass: "x", HTTP: strict.Client()}
	if err = c.Delete("card", c.base("card")+"u1.vcf", `"old"`); Code(err) != Gone {
		t.Errorf("a delete, at its version, of what was deleted: %v (%q)", err, Code(err))
	}
}

// a hub that does not answer: whatever was asked of it, the person reads plain words and never Go's network error, which is
// in the server's log
func TestAHubThatCannotBeReachedIsSaidInPlainWords(t *testing.T) {
	var logged bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	defer slog.SetDefault(was)

	srv := httptest.NewServer(http.NotFoundHandler())
	c := &Client{URL: srv.URL, Owner: "owner@hub.test", Pass: "x", HTTP: srv.Client()}
	srv.Close() // nothing listens there any more
	plain := func(what string, err error) {
		t.Helper()
		if Code(err) != Away || !strings.HasPrefix(err.Error(), "Mail, contacts and calendar can't be reached") {
			t.Errorf("%s: %v (%q)", what, err, Code(err))
		}
		for _, raw := range []string{"dial", "tcp", "127.0.0.1", "refused", "http://", "HTTP"} {
			if err != nil && strings.Contains(err.Error(), raw) {
				t.Errorf("%s: %q reached the person: %v", what, raw, err)
			}
		}
	}
	_, err := c.Contacts()
	plain("contacts", err)
	_, err = c.SaveContact(proto.Contact{Name: "Ann"})
	plain("a new contact", err)
	_, err = c.SaveContact(proto.Contact{Href: c.base("card") + "u1.vcf", Name: "Ann"})
	plain("an edited contact", err)
	plain("a deleted contact", c.Delete("card", c.base("card")+"u1.vcf", ""))
	_, err = c.Events("", "")
	plain("the calendar", err)
	_, err = c.SaveEvent(proto.Event{Title: "Lunch", Start: "2026-10-25T12:00:00"})
	plain("a new event", err)
	_, err = c.MailFolders()
	plain("the mail folders", err)
	_, _, err = c.MailList("", 0, "")
	plain("the mail list", err)
	_, err = c.MailRead("x1")
	plain("a message", err)
	_, _, _, err = c.MailFile("x1", "2")
	plain("a message's file", err)
	_, err = c.MailUpload("a.txt", strings.NewReader("hello"))
	plain("a file to attach", err)
	plain("a message to send", c.MailSend("ann@hub.test", "Hi", "Hello", "", ""))
	_, err = c.AppPasswords()
	plain("the app passwords", err)
	if !strings.Contains(logged.String(), "connection refused") || !strings.Contains(logged.String(), strings.TrimPrefix(srv.URL, "http://")) {
		t.Errorf("the log does not say what went wrong:\n%s", logged.String())
	}

	// a proxy in front of a hub that is down answers for it
	logged.Reset()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "<html>Bad Gateway</html>", 502) }))
	defer down.Close()
	c = &Client{URL: down.URL, Owner: "owner@hub.test", Pass: "x", HTTP: down.Client()}
	_, err = c.Contacts()
	plain("contacts behind a proxy", err)
	_, err = c.MailFolders()
	plain("mail behind a proxy", err)
	if !strings.Contains(logged.String(), "status=502") {
		t.Errorf("the log does not say what the proxy answered:\n%s", logged.String())
	}
}
