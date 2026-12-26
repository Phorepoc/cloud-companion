// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

//go:build integration

package davhub

// What an app password's access really allows, against a REAL Stalwart: over IMAP, SMTP, CardDAV, CalDAV and JMAP. Needs the hub's
// environment (PHECLOUD_HUB_URL, _OWNER, _TOKEN) and its mail ports on the same host.

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/smtp"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

type app struct {
	t         *testing.T
	c         *Client
	host, pw  string
	card, cal string // an entry that is there
}

func (a *app) http(method, path, body string, hdr ...string) (int, string) {
	a.t.Helper()
	req, _ := http.NewRequest(method, a.c.URL+path, strings.NewReader(body))
	req.SetBasicAuth(a.c.Owner, a.pw)
	for i := 0; i < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// jmap says whether a method was carried out.
func (a *app) jmap(using, method, args string) bool {
	acc, err := a.c.mailAccount()
	if err != nil {
		a.t.Fatal(err)
	}
	if !strings.HasPrefix(method, "x:") {
		args = `{"accountId":"` + acc + `",` + args[1:]
	}
	code, b := a.http("POST", "/jmap", `{"using":["urn:ietf:params:jmap:core","urn:ietf:params:jmap:mail","urn:ietf:params:jmap:submission","urn:stalwart:jmap",`+using+`],"methodCalls":[["`+method+`",`+args+`,"c"]]}`, "Content-Type", "application/json")
	if code != 200 {
		return false
	}
	var r struct{ MethodResponses [][]json.RawMessage }
	json.Unmarshal([]byte(b), &r)
	if len(r.MethodResponses) == 0 {
		return false
	}
	var name string
	json.Unmarshal(r.MethodResponses[0][0], &name)
	var res struct {
		Created, NotCreated, NotUpdated, NotDestroyed map[string]any
	}
	json.Unmarshal(r.MethodResponses[0][1], &res)
	if testing.Verbose() && os.Getenv("SHOW") != "" {
		a.t.Logf("%s: %.300s", method, b)
	}
	return name == method && res.NotCreated == nil && res.NotUpdated == nil && res.NotDestroyed == nil
}

func (a *app) imap() (*imapclient.Client, error) {
	c, err := imapclient.DialTLS(a.host+":993", &imapclient.Options{TLSConfig: &tls.Config{InsecureSkipVerify: true}})
	if err != nil {
		a.t.Fatal(err)
	}
	if err := c.Login(a.c.Owner, a.pw).Wait(); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func fetch(c *imapclient.Client) error {
	if _, err := c.Select("INBOX", nil).Wait(); err != nil {
		return err
	}
	l, err := c.Fetch(imap.SeqSetNum(1), &imap.FetchOptions{Envelope: true, Flags: true}).Collect()
	if err == nil && len(l) == 0 {
		return fmt.Errorf("nothing came")
	}
	return err
}

func (a *app) imapRead() bool {
	c, err := a.imap()
	if err != nil {
		return false
	}
	defer c.Close()
	return fetch(c) == nil
}

func (a *app) imapChanges() map[string]bool {
	out := map[string]bool{"imap store": false, "imap append": false, "imap create": false}
	c, err := a.imap()
	if err != nil {
		return out
	}
	defer c.Close()
	if fetch(c) == nil {
		out["imap store"] = c.Store(imap.SeqSetNum(1), &imap.StoreFlags{Op: imap.StoreFlagsAdd, Flags: []imap.Flag{imap.FlagFlagged}}, nil).Close() == nil
	}
	m := []byte("Subject: added\r\n\r\nx\r\n")
	ap := c.Append("INBOX", int64(len(m)), nil)
	ap.Write(m)
	ap.Close()
	_, err = ap.Wait()
	out["imap append"] = err == nil
	name := fmt.Sprintf("f%d", time.Now().UnixNano())
	out["imap create"] = c.Create(name, nil).Wait() == nil
	return out
}

func (a *app) sends() bool {
	var c *smtp.Client
	for try := 0; ; try++ { // it takes only so many connections a second from one address
		conn, err := tls.Dial("tcp", a.host+":465", &tls.Config{InsecureSkipVerify: true})
		if err == nil {
			c, err = smtp.NewClient(conn, a.host)
		}
		if err == nil {
			break
		}
		if try == 100 {
			a.t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	defer c.Close()
	if c.Auth(smtp.PlainAuth("", a.c.Owner, a.pw, a.host)) != nil || c.Mail(a.c.Owner) != nil || c.Rcpt(a.c.Owner) != nil {
		return false
	}
	w, err := c.Data()
	if err != nil {
		return false
	}
	io.WriteString(w, "Subject: sent\r\n\r\nx\r\n")
	return w.Close() == nil
}

const vcard = "BEGIN:VCARD\r\nVERSION:3.0\r\nUID:%s\r\nFN:Test\r\nN:Test;;;;\r\nEND:VCARD\r\n"
const vevent = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//t//EN\r\nBEGIN:VEVENT\r\nUID:%s\r\nDTSTAMP:20261001T000000Z\r\nDTSTART:20261024T090000Z\r\nDTEND:20261024T093000Z\r\nSUMMARY:x\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"

// what does all a mail, contacts or calendar app can, and says what went through.
func (a *app) what() map[string]bool {
	id := fmt.Sprintf("u%d", time.Now().UnixNano())
	ok := func(code int, _ string) bool { return code >= 200 && code < 300 }
	card, cal := "/dav/card/"+url.PathEscape(a.c.Owner)+"/default/", "/dav/cal/"+url.PathEscape(a.c.Owner)+"/default/"
	find := `<?xml version="1.0"?><propfind xmlns="DAV:"><prop><getetag/></prop></propfind>`
	out := a.imapChanges()
	for k, v := range map[string]bool{
		"mail read imap":     a.imapRead(),
		"mail read jmap":     a.jmap(`"urn:ietf:params:jmap:blob"`, "Email/query", `{"limit":1}`),
		"mail send":          a.sends(),
		"jmap mailbox":       a.jmap(`"urn:ietf:params:jmap:blob"`, "Mailbox/set", `{"create":{"a":{"name":"m`+id+`"}}}`),
		"card list":          ok(a.http("PROPFIND", card, find, "Depth", "1", "Content-Type", "application/xml")),
		"card get":           ok(a.http("GET", a.card, "")),
		"card put":           ok(a.http("PUT", card+id+".vcf", fmt.Sprintf(vcard, id), "Content-Type", "text/vcard")),
		"card overwrite":     ok(a.http("PUT", a.card, fmt.Sprintf(vcard, "kept"), "Content-Type", "text/vcard")),
		"card mkcol":         ok(a.http("MKCOL", "/dav/card/"+url.PathEscape(a.c.Owner)+"/"+id+"/", "")),
		"card jmap read":     a.jmap(`"urn:ietf:params:jmap:contacts"`, "ContactCard/query", `{"limit":1}`),
		"card jmap change":   a.jmap(`"urn:ietf:params:jmap:contacts"`, "AddressBook/set", `{"create":{"a":{"name":"b`+id+`"}}}`),
		"cal list":           ok(a.http("PROPFIND", cal, find, "Depth", "1", "Content-Type", "application/xml")),
		"cal get":            ok(a.http("GET", a.cal, "")),
		"cal put":            ok(a.http("PUT", cal+id+".ics", fmt.Sprintf(vevent, id), "Content-Type", "text/calendar")),
		"cal overwrite":      ok(a.http("PUT", a.cal, fmt.Sprintf(vevent, "kept"), "Content-Type", "text/calendar")),
		"cal jmap read":      a.jmap(`"urn:ietf:params:jmap:calendars"`, "CalendarEvent/query", `{"limit":1}`),
		"cal jmap change":    a.jmap(`"urn:ietf:params:jmap:calendars"`, "Calendar/set", `{"create":{"a":{"name":"c`+id+`"}}}`),
		"another password":   a.jmap(`"urn:ietf:params:jmap:blob"`, "x:AppPassword/set", `{"create":{"a":{"description":"escape"}}}`),
		"list of passwords":  a.jmap(`"urn:ietf:params:jmap:blob"`, "x:AppPassword/get", `{"ids":null}`),
		"an api key":         a.jmap(`"urn:ietf:params:jmap:blob"`, "x:ApiKey/set", `{"create":{"a":{"description":"escape"}}}`),
		"the account itself": a.jmap(`"urn:ietf:params:jmap:blob"`, "x:Account/get", `{"ids":null}`),
		"files":              ok(a.http("PUT", "/dav/file/"+url.PathEscape(a.c.Owner)+"/"+id+".txt", "x")),
	} {
		out[k] = v
	}
	return out
}

func TestAppPasswordAccess(t *testing.T) {
	c := FromEnv()
	if c == nil {
		t.Skip("no hub in the environment")
	}
	u, _ := url.Parse(c.URL)
	box, err := c.MailFolderID("Inbox")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.MailImport(box, []byte("From: a@example.org\r\nSubject: one\r\n\r\nhello\r\n"), false, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := c.PutRaw("card", "kept.vcf", fmt.Sprintf(vcard, "kept")); err != nil {
		t.Fatal(err)
	}
	if err := c.PutRaw("cal", "kept.ics", fmt.Sprintf(vevent, "kept")); err != nil {
		t.Fatal(err)
	}
	mk := func(name string, may map[string]string) (*app, string) {
		id, pw, err := c.AddAppPassword(name, 0, may)
		if err != nil {
			t.Fatal(name, err)
		}
		t.Cleanup(func() { c.RevokeAppPassword(id) })
		o := url.PathEscape(c.Owner)
		return &app{t: t, c: c, host: u.Hostname(), pw: pw, card: "/dav/card/" + o + "/default/kept.vcf", cal: "/dav/cal/" + o + "/default/kept.ics"}, id
	}
	reads := map[string][]string{"mail": {"mail read imap", "mail read jmap"}, "contacts": {"card list", "card get", "card jmap read"}, "calendar": {"cal list", "cal get", "cal jmap read"}}
	changes := map[string][]string{"mail": {"mail send", "jmap mailbox", "imap store", "imap append", "imap create"}, "contacts": {"card put", "card overwrite", "card mkcol", "card jmap change"}, "calendar": {"cal put", "cal overwrite", "cal jmap change"}}
	check := func(name string, a *app, may map[string]string) {
		t.Helper()
		want := map[string]bool{}
		for k, l := range may {
			for _, w := range reads[k] {
				want[w] = l == "read" || l == "change"
			}
			for _, w := range changes[k] {
				want[w] = l == "change"
			}
		}
		for w, ok := range a.what() {
			if ok != want[w] {
				t.Errorf("%s (%v): %s is %v", name, may, w, ok)
			}
		}
	}
	list := func(id string) map[string]string {
		l, err := c.AppPasswords()
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range l {
			if p.ID == id {
				return p.Access
			}
		}
		t.Fatal("not listed")
		return nil
	}
	for name, may := range map[string]map[string]string{
		"mail only reads": {"mail": "read"}, "mail": {"mail": "change"}, "contacts only read": {"contacts": "read"}, "contacts": {"contacts": "change"},
		"calendar only reads": {"calendar": "read"}, "calendar": {"calendar": "change"}, "mixed": {"mail": "read", "contacts": "change", "calendar": "read"}, "nothing": {},
	} {
		a, id := mk(name, may)
		check(name, a, may)
		if got := list(id); fmt.Sprint(got) != fmt.Sprint(may) {
			t.Errorf("%s is listed as %v", name, got)
		}
	}

	// everything: as an app password has always been
	full, id := mk("everything", map[string]string{"mail": "change", "contacts": "change", "calendar": "change"})
	for _, k := range [][]string{reads["mail"], reads["contacts"], reads["calendar"], changes["mail"], changes["contacts"], changes["calendar"]} {
		got := full.what()
		for _, w := range k {
			if !got[w] {
				t.Errorf("everything: %s didn't go through", w)
			}
		}
	}

	// revoking one ends the connection an app has open
	im, err := full.imap()
	if err != nil {
		t.Fatal(err)
	}
	defer im.Close()
	if err := fetch(im); err != nil {
		t.Fatal(err)
	}
	if err := c.RevokeAppPassword(id); err != nil {
		t.Fatal(err)
	}
	if err := fetch(im); err == nil {
		t.Error("an IMAP connection still reads mail with a revoked password")
	}
}
