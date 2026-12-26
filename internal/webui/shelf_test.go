// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/chat"
	"github.com/phorepoc/cloud-companion/internal/davhub"
	fakehub "github.com/phorepoc/cloud-companion/internal/fakes/hub"
	"github.com/phorepoc/cloud-companion/internal/feeds"
	"github.com/phorepoc/cloud-companion/internal/proto"
	"github.com/phorepoc/cloud-companion/internal/store"
	"golang.org/x/net/webdav"
)

// shelfRig is an agentsRig with everything the AI workspace can read, all of it fake.
type shelfRig struct {
	*agentsRig
	hub  *davhub.Client
	dir  string // of Files
	far  string // of the account's files
	acc  string
	mu   sync.Mutex
	sent []string // what was asked of the hub that was no reading
}

func newShelfRig(t *testing.T) *shelfRig {
	r := &shelfRig{agentsRig: newAgentsRig(t), dir: t.TempDir(), far: t.TempDir()}
	h := fakehub.New()
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Method == "PUT" || q.Method == "DELETE" {
			r.mu.Lock()
			r.sent = append(r.sent, q.Method+" "+q.URL.Path)
			r.mu.Unlock()
		}
		h.ServeHTTP(w, q)
	}))
	t.Cleanup(hs.Close)
	r.hub = &davhub.Client{URL: hs.URL, Owner: fakehub.Owner, Token: fakehub.Token, HTTP: http.DefaultClient}
	dav := httptest.NewServer(&webdav.Handler{Prefix: "/dav", FileSystem: webdav.Dir(r.far), LockSystem: webdav.NewMemLS()})
	t.Cleanup(dav.Close)
	a, _ := r.st.AddAccount(store.Account{Kind: "webdav", Provider: "generic", Name: "My NAS", Config: `{"url":"` + dav.URL + `/dav/"}`})
	r.acc = a.ID
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `<rss version="2.0"><channel><title>Baker</title><item><title>Rye</title><link>https://baker.example/rye</link><pubDate>Fri, 01 Jan 2027 10:00:00 GMT</pubDate><description>&lt;p&gt;Two &lt;b&gt;loaves&lt;/b&gt;&lt;/p&gt;</description></item></channel></rss>`)
	}))
	t.Cleanup(feed.Close)
	r.st.SetSetting(feedsSetting, `[{"url":"`+feed.URL+`","title":"Baker"}]`)
	fa := newFilesAPI(r.a, r.st, r.dir)
	fa.secret = func(store.Account) (string, error) { return "", nil }
	r.api.shelf = &shelf{st: r.st, hub: r.hub, chat: chat.NewHub(r.st), feeds: &feedsAPI{a: r.a, st: r.st, f: feeds.New()}, files: fa}
	r.e.Shelf = r.api.shelf
	return r
}

func (r *shelfRig) write(dir, name, text string) {
	r.t.Helper()
	os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *shelfRig) text(kind, ref string) (string, string, string, error) {
	i := store.WorkspaceItem{Kind: kind, Ref: ref}
	name, source, err := r.e.Shelf.Name(r.t.Context(), i)
	if err != nil {
		return "", "", "", err
	}
	text, err := r.e.Shelf.Text(r.t.Context(), i, time.UTC)
	return name, source, text, err
}

func TestTheShelfReads(t *testing.T) {
	r := newShelfRig(t)
	r.write(r.dir, "notes/plan.txt", "\xef\xbb\xbfBring bread, ö")
	r.write(r.far, "far.md", "From afar")
	r.write(r.far, "long.txt", strings.Repeat("ä", shelfFile))
	r.write(r.dir, "long.txt", "x"+strings.Repeat("ä", shelfFile))
	r.st.ChatLog(store.ChatLine{Conn: "xmpp:a", Peer: "bob@x.example", PeerName: "Bob", Dir: "in", Body: "First", TS: 1798761600})
	r.st.ChatLog(store.ChatLine{Conn: "xmpp:a", Peer: "bob@x.example", Dir: "out", Body: "Second", TS: 1798761660})
	r.st.SMSUpload("d", []store.SMS{{DevMsgID: "1", Number: "+49 171 2345678", Dir: "in", Body: "See you at 7", TS: 1798761600}, {DevMsgID: "2", Number: "+49 171 2345678", Dir: "out", Body: "Fine", TS: 1798761660}})
	posts := r.e.Shelf.(*shelf).feeds.f.All(t.Context(), r.e.Shelf.(*shelf).feeds.list()).Posts
	var inbox string
	folders, _ := r.hub.MailFolders()
	for _, f := range folders {
		if f.Role == "inbox" {
			inbox = f.ID
		}
	}
	mails, _, err := r.hub.MailList(inbox, 0, "report")
	if err != nil || len(mails) != 1 || len(posts) != 1 {
		t.Fatal(mails, err, posts)
	}
	for _, c := range []struct {
		kind, ref, name, source string
		in                      []string
	}{
		{"chat", "sms 712345678", "+49 171 2345678", "Text messages", []string{"The user, Fri 1 Jan 2027", ": Fine\n\n", ": See you at 7"}},
		{"file", "notes/plan.txt", "plan.txt", "Files", []string{"Bring bread, ö"}},
		{"file", "~" + r.acc + "/far.md", "far.md", "My NAS", []string{"From afar"}},
		{"file", "long.txt", "long.txt", "Files", []string{"xää", "Only its first 256 KB"}},
		{"file", "~" + r.acc + "/long.txt", "long.txt", "My NAS", []string{"ää", "Only its first 256 KB"}},
		{"post", posts[0].ID, "Rye", "Baker", []string{"Two loaves", "https://baker.example/rye", "Fri 1 Jan 2027, 10:00"}},
		{"chat", "xmpp:a bob@x.example", "Bob", "Chats", []string{"The newest message is first.\n\nThe user, Fri 1 Jan 2027, 00:01: Second\n\nBob, Fri 1 Jan 2027, 00:00: First\n"}},
		{"mail", mails[0].ID, mails[0].Subject, "Mail, " + mails[0].From, []string{"Subject: " + mails[0].Subject, "From: ", "Attached, and not given here: "}},
	} {
		name, source, text, err := r.text(c.kind, c.ref)
		if err != nil || name != c.name || source != c.source {
			t.Errorf("%s %s: %q %q %v", c.kind, c.ref, name, source, err)
		}
		for _, in := range c.in {
			if !strings.Contains(text, in) {
				t.Errorf("%s %s: %q is not in %.300q", c.kind, c.ref, in, text)
			}
		}
	}
	if m, _ := r.hub.MailRead(mails[0].ID); m.Unread != mails[0].Unread {
		t.Error("reading it marked it as read")
	}
	if text := func() string { _, _, s, _ := r.text("file", "long.txt"); return s }(); len(text) > shelfFile+100 {
		t.Errorf("%d bytes", len(text))
	}
}

func TestTheShelfRefuses(t *testing.T) {
	r := newShelfRig(t)
	r.write(r.dir, "pic.jpg", "\xff\xd8\xff\x00\x01")
	r.write(r.dir, "nul.txt", "a\x00b")
	r.write(r.dir, "empty.txt", " \n")
	r.write(r.far, "empty.txt", "")
	r.write(r.dir, "sub/x.txt", "x")
	out := t.TempDir()
	r.write(out, "secret.txt", "secret")
	os.Symlink(out, filepath.Join(r.dir, "away"))
	r.st.ChatLog(store.ChatLine{Conn: "sip", Peer: "n9", Dir: "in", Body: "Hi"})
	for _, c := range [][2]string{{"file", "pic.jpg"}, {"file", "nul.txt"}, {"file", "empty.txt"}, {"file", "sub"}, {"file", "none.txt"}, {"file", "../secret.txt"}, {"file", "away/secret.txt"}, {"file", "/etc/passwd"},
		{"file", "~nobody/x"}, {"file", "~" + r.acc + "/none"}, {"file", "~" + r.acc + "/empty.txt"}, {"file", "~" + r.acc}, {"file", ".phe-shares"}, {"mail", "nope"}, {"event", "/dav/card/x.vcf"}, {"event", "/etc/passwd"},
		{"event", "https://elsewhere.example/x"}, {"post", "nope"}, {"chat", "xmpp:a bob"}, {"chat", "sms 4912345"}, {"chat", "sip n9"}, {"chat", ""}, {"sms", "1"}, {"contact", "x"}} {
		if name, _, text, err := r.text(c[0], c[1]); err == nil || text != "" {
			t.Errorf("%s %s: %q %q", c[0], c[1], name, text)
		} else if s := err.Error(); !strings.HasSuffix(s, ".") || strings.Contains(s, "/") {
			t.Errorf("%s %s: not a sentence for the owner: %s", c[0], c[1], s)
		}
	}
}

// From the switch in Settings to the button of a prepared event, as clients ask for it. The model asks for whatever it likes: the
// calendar, and all else, is as it was.
func TestTheWorkspaceAPI(t *testing.T) {
	r := newShelfRig(t)
	const ws = "/phe/agents/workspace"
	if w := r.ok("GET", ws, nil); w["on"] != false || w["can_be_on"] != false {
		t.Fatalf("%v", w)
	}
	if code, j := r.owner.call(t, "PUT", ws, map[string]any{"on": true}); code != 400 || !strings.Contains(j["error"].(string), "Add an agent") {
		t.Fatal(code, j)
	}
	a := r.ok("POST", "/phe/agents", map[string]any{"name": "Ada", "model": "local/small"})
	if code, _ := r.phone.call(t, "PUT", ws, map[string]any{"on": true}); code != 403 || r.ok("GET", ws, nil)["on"] != false {
		t.Fatal(code)
	}
	if code, j := r.phone.call(t, "POST", ws+"/add", map[string]any{"apps": []string{"calendar"}}); code != 400 || !strings.Contains(j["error"].(string), "switched off") {
		t.Fatal(code, j)
	}
	if code, j := r.phone.call(t, "GET", ws+"/chats", nil); code != 400 || !strings.Contains(j["error"].(string), "switched off") {
		t.Fatal(code, j)
	}
	r.ok("PUT", ws, map[string]any{"on": true})
	for i, c := range []string{"xmpp:a", "sms", "sip", "xmpp:a"} {
		r.st.ChatLog(store.ChatLine{Conn: c, Peer: fmt.Sprint("p", i), PeerName: fmt.Sprint("Name ", i), Dir: "in", Body: "Hello", TS: int64(100 + i)})
	}
	if code, j := r.phone.call(t, "GET", ws+"/chats", nil); code != 200 || fmt.Sprint(j["chats"]) != "[map[last_ts:103 name:Name 3 ref:xmpp:a p3 source:Chats] map[last_ts:100 name:Name 0 ref:xmpp:a p0 source:Chats]]" {
		t.Fatal(code, j)
	}

	r.st.SMSUpload("d", []store.SMS{{DevMsgID: "1", Number: "+491", Dir: "in", Body: "Hello", TS: 101}})
	short := access.Ordinary()
	delete(short.Kinds, access.Chat)
	delete(short.Kinds, access.Files)
	sid, skey, _ := r.st.NewDevice("Short", short)
	less := &fakeDevice{sid, skey, r.srv}
	if code, j := less.call(t, "GET", ws+"/chats", nil); code != 200 || fmt.Sprint(j["chats"]) != "[map[last_ts:101 name:+491 ref:sms 491 source:Text messages]]" {
		t.Fatal(code, j)
	}

	made, err := r.hub.SaveEvent(proto.Event{Title: "Swim", Start: "2027-01-31T10:00:00Z", End: "2027-01-31T11:30:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.sent = nil
	r.mu.Unlock()
	r.write(r.dir, "plan.txt", "Bring bread")
	// a device that doesn't manage uses it as well
	phone := func(path string, body map[string]any) map[string]any {
		t.Helper()
		code, j := r.phone.call(t, "POST", ws+path, body)
		if code != 200 {
			t.Fatalf("%s: %d %v", path, code, j)
		}
		return j
	}
	w := phone("/add", map[string]any{"agents": []any{a["id"]}, "apps": []string{"calendar"}, "items": []any{map[string]any{"kind": "file", "ref": "plan.txt"}, map[string]any{"kind": "event", "ref": made.Href}}})
	if s := fmt.Sprint(w["items"]); s != "[map[item:1 kind:file name:plan.txt source:Files] map[item:2 kind:event name:Swim source:Calendar]]" {
		t.Fatal(s)
	}
	// one that may not read all of it hears which kinds are missing, and nothing else
	const missing = "To see the AI workspace, this device also needs access to files. You can change that in Settings, Devices."
	if code, j := less.call(t, "GET", ws, nil); code != 200 || j["missing"] != missing || j["chat"] != nil || strings.Contains(fmt.Sprint(j), "plan") {
		t.Fatal(code, j)
	}
	for _, op := range []string{"/add", "/remove", "/ask"} {
		if code, j := less.call(t, "POST", ws+op, map[string]any{"text": "Hi"}); code != 403 || j["error"] != missing || j["code"] != access.Code {
			t.Errorf("%s: %d %v", op, code, j)
		}
	}
	var mu sync.Mutex
	var asked []string
	r.ask = func(w http.ResponseWriter, body string) bool {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, body)
		call := func(id, name, args string) string {
			b, _ := json.Marshal(args)
			return fmt.Sprintf(`{"index":%s,"id":"c%s","function":{"name":"%s","arguments":%s}}`, id, id, name, b)
		}
		if len(asked) > 1 {
			return false
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[%s]},\"finish_reason\":\"tool_calls\"}]}\n\n", strings.Join([]string{
			call("0", "list_events", `{"from":"2027-01-31","to":"2027-01-31"}`), call("1", "prepare_event", `{"title":"Lunch","start":"2027-01-31T13:00"}`),
			call("2", "save_event", `{"title":"Lunch"}`), call("3", "delete_event", `{"id":"`+made.Href+`"}`), call("4", "send_mail", `{}`), call("5", "read_item", `{"item":1}`)}, ","))
		return true
	}
	w = phone("/ask", map[string]any{"text": "Lunch?", "zone": "Europe/Berlin", "windows": []any{map[string]any{"id": "mail", "name": "Mail", "text": "Two new"}}})
	chat := fmt.Sprint("/phe/agents/chats/", w["chat"].(map[string]any)["id"])
	ms := r.settled(chat)
	if len(ms) != 2 || ms[0].(map[string]any)["via"] != "Phone" {
		t.Fatalf("%v", ms)
	}
	b := ms[1].(map[string]any)["buttons"].([]any)
	if s := fmt.Sprint(b[0].(map[string]any)["event"]); len(b) != 1 || s != "map[end:2027-01-31T13:00:00Z start:2027-01-31T12:00:00Z title:Lunch]" {
		t.Fatal(s)
	}
	if !strings.Contains(asked[0], "Two new") || !strings.Contains(asked[0], "Bring bread") || !strings.Contains(asked[0], "2027, 11:00") || !strings.Contains(asked[1], `\"title\":\"Swim\"`) || strings.Count(asked[1], "There is no such tool") != 3 {
		t.Fatal(asked[1])
	}
	r.mu.Lock()
	if len(r.sent) != 0 {
		t.Errorf("the hub was written to: %v", r.sent)
	}
	r.mu.Unlock()
	if l, _ := r.hub.Events("2027-01-31", "2027-02-01"); len(l) != 1 || l[0].ETag != made.ETag {
		t.Errorf("the calendar: %+v", l)
	}
	for _, c := range []struct {
		path string
		body map[string]any
		code int
	}{{"/ask", map[string]any{"text": "x", "windows": []any{map[string]any{"id": "settings"}}}, 400}, {"/ask", map[string]any{"text": ""}, 400}, {"/ask", map[string]any{"windows": 7}, 400}, {"/add", map[string]any{"items": []int{1}}, 400},
		{"/add", map[string]any{"items": []any{map[string]any{"kind": "sms", "ref": "1"}}}, 400}, {"/add", map[string]any{"agents": []string{"x"}}, 404}, {"/nothing", map[string]any{}, 404}} {
		if code, j := r.phone.call(t, "POST", ws+c.path, c.body); code != c.code {
			t.Errorf("%s %v: %d %v", c.path, c.body, code, j)
		}
	}
	w = phone("/remove", map[string]any{"agents": []any{a["id"]}, "items": []int{1, 2}, "apps": []string{"calendar"}, "windows": []string{"mail"}})
	if len(w["items"].([]any))+len(w["apps"].([]any)) != 0 {
		t.Fatalf("%v", w)
	}
	if strings.Contains(r.log.String(), "bread") {
		t.Error("the log has what was read")
	}
}
