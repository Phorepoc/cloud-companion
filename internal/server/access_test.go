// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/browser"
	"github.com/phorepoc/cloud-companion/internal/chat"
	"github.com/phorepoc/cloud-companion/internal/davhub"
	fakehub "github.com/phorepoc/cloud-companion/internal/fakes/hub"
	"github.com/phorepoc/cloud-companion/internal/proto"
	"github.com/phorepoc/cloud-companion/internal/store"
)

// kinds is a list with these kinds, "sms", "read", "music", "on"...
func kinds(kv ...string) access.List {
	l := access.List{Kinds: map[access.Kind]access.Level{}}
	for i := 0; i < len(kv); i += 2 {
		l.Kinds[access.Kind(kv[i])] = access.Level(kv[i+1])
	}
	return l
}

// ---- the table against the code

func parse(t *testing.T, file string) *ast.File {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// frameTypes are the proto package's T constants, by name.
func frameTypes(t *testing.T) map[string]string {
	out := map[string]string{}
	for _, d := range parse(t, "../proto/proto.go").Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, s := range g.Specs {
			v := s.(*ast.ValueSpec)
			for i, n := range v.Names {
				if i < len(v.Values) && strings.HasPrefix(n.Name, "T") {
					if l, ok := v.Values[i].(*ast.BasicLit); ok && l.Kind == token.STRING {
						out[n.Name], _ = strconv.Unquote(l.Value)
					}
				}
			}
		}
	}
	return out
}

// cases are the case expressions in a function, by their text: proto.TFoo as "TFoo", "mail.list" as itself, in.Op == "send" too.
func cases(t *testing.T, file, fn string) (frames, ops []string) {
	for _, d := range parse(t, file).Decls {
		f, ok := d.(*ast.FuncDecl)
		if !ok || f.Name.Name != fn {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			c, ok := n.(*ast.CaseClause)
			if !ok {
				return true
			}
			for _, e := range c.List {
				switch e := e.(type) {
				case *ast.SelectorExpr:
					if strings.HasPrefix(e.Sel.Name, "T") {
						frames = append(frames, e.Sel.Name)
					}
				case *ast.BasicLit:
					s, _ := strconv.Unquote(e.Value)
					ops = append(ops, s)
				case *ast.BinaryExpr:
					if l, ok := e.Y.(*ast.BasicLit); ok && e.Op == token.EQL {
						s, _ := strconv.Unquote(l.Value)
						ops = append(ops, s)
					}
				}
			}
			return true
		})
	}
	if len(frames)+len(ops) == 0 {
		t.Fatalf("%s: nothing found in %s", file, fn)
	}
	return
}

func same(t *testing.T, what string, code []string, table map[string]access.Need) {
	t.Helper()
	have := map[string]bool{}
	for _, c := range code {
		have[c] = true
		if _, ok := table[c]; !ok {
			t.Errorf("%s %q is handled and not in the access table", what, c)
		}
	}
	for c := range table {
		if !have[c] {
			t.Errorf("%s %q is in the access table and handled nowhere", what, c)
		}
	}
}

// Every frame, every operation of the hub and of the chats, and every event has its entry in the access table.
func TestEveryFrameAndEventIsInTheTable(t *testing.T) {
	types := frameTypes(t)
	handled := map[string]bool{}
	for _, f := range [][2]string{{"session.go", "handle"}, {"server.go", "readFrames"}} {
		fr, _ := cases(t, f[0], f[1])
		for _, n := range fr {
			if v := types[n]; v != proto.THub && v != proto.TChat { // by their operations
				handled[v] = true
			}
		}
	}
	same(t, "frame", slices.Collect(maps.Keys(handled)), access.Frames)
	_, hubOps := cases(t, "hub.go", "hubRequest")
	same(t, "hub operation", slices.DeleteFunc(hubOps, func(s string) bool { return !strings.Contains(s, ".") }), access.HubOps)
	_, chatOps := cases(t, "chat.go", "chat")
	same(t, "chat operation", chatOps, access.ChatOps)

	var topics []string
	for _, dir := range []string{".", "../webui"} {
		fs, _ := filepath.Glob(dir + "/*.go")
		for _, f := range fs {
			if strings.HasSuffix(f, "_test.go") || strings.HasSuffix(f, "node.go") {
				continue
			}
			ast.Inspect(parse(t, f), func(n ast.Node) bool {
				c, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				s, ok := c.Fun.(*ast.SelectorExpr)
				at := 1 // the topic
				if ok && s.Sel.Name == "PublishInOrder" {
					at = 0
				} else if !ok || !slices.Contains([]string{"Publish", "PublishOthers", "publishExcept"}, s.Sel.Name) || len(c.Args) < 4 {
					return true
				}
				l, ok := c.Args[at].(*ast.BasicLit)
				if !ok {
					t.Errorf("%s: an event whose topic isn't written out", f)
					return true
				}
				v, _ := strconv.Unquote(l.Value)
				if !slices.Contains(topics, v) {
					topics = append(topics, v)
				}
				return true
			})
		}
	}
	same(t, "event", topics, access.Topics)
}

// ---- refusals

type accessNode struct {
	*nodeRig
	hub *davhub.Client
}

func newAccessNode(t *testing.T) *accessNode {
	r := newNodeRig(t)
	fh := httptest.NewServer(fakehub.New())
	t.Cleanup(fh.Close)
	r.srv.Hub = &davhub.Client{URL: fh.URL, Owner: fakehub.Owner, Token: fakehub.Token, HTTP: http.DefaultClient}
	r.srv.Chat = chat.NewHub(r.st)
	r.srv.WatchChat()
	return &accessNode{r, r.srv.Hub}
}

// as connects a device with a list that syncs and allows everything a device can: what it is told is then up to the server.
func (r *accessNode) as(name string, l access.List) (*session, *syncIO) {
	r.t.Helper()
	s, f := r.device(name, true)
	if err := r.st.SetAccess(s.dev, l); err != nil {
		r.t.Fatal(err)
	}
	s.with(l)
	send(r.t, s, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"sms", "chat", "mail", "contacts", "calendar", "feeds", "music", "files", "agents"},
		Caps: []string{"sms.send", "media.play", "page.open", "notify"}})
	return s, f
}

// answer is the last frame's error and code, whatever its type.
func answer(t *testing.T, f *syncIO) (typ, msg, code string) {
	t.Helper()
	fs := f.frames()
	if len(fs) == 0 {
		t.Fatal("no answer")
	}
	switch v := fs[len(fs)-1].(type) {
	case proto.HubRes:
		return v.T, v.Err, v.Code
	case proto.ChatRes:
		return v.T, v.Err, v.Code
	case proto.SMSSyncRes:
		return v.T, v.Err, v.Code
	case proto.SMSHistoryRes:
		return v.T, v.Err, v.Code
	case proto.CmdRes:
		return v.T, v.Err, v.Code
	case proto.Error:
		return v.T, v.Msg, v.Code
	}
	return "", "", ""
}

type anyFrame struct {
	T    string `cbor:"t"`
	ID   int    `cbor:"id"`
	Op   string `cbor:"op,omitempty"`
	Conn string `cbor:"conn,omitempty"`
}

// Every frame and operation is refused to a device that lacks just what it needs, in the answer its sender waits for, with the
// sentence and the code; and so is one that isn't in the table.
func TestEveryFrameAsksForWhatItNeeds(t *testing.T) {
	r := newAccessNode(t)
	type ask struct {
		f    anyFrame
		need access.Need
	}
	var asks []ask
	for f, n := range access.Frames {
		asks = append(asks, ask{anyFrame{T: f}, n})
	}
	for op, n := range access.HubOps {
		asks = append(asks, ask{anyFrame{T: proto.THub, Op: op}, n})
	}
	for op := range access.ChatOps {
		for _, conn := range []string{"sms", "signal:me", "sip"} {
			asks = append(asks, ask{anyFrame{T: proto.TChat, Op: op, Conn: conn}, access.ChatOp(op, conn)})
		}
	}
	answers := map[string]string{proto.THub: proto.THubRes, proto.TChat: proto.TChatRes, proto.TSMS: proto.TSMSRes, proto.TSMSHistory: proto.TSMSHistoryRes}
	try := func(a ask, l access.List, start string) {
		t.Helper()
		s, f := r.as("d", l)
		before := len(f.frames())
		a.f.ID = 5
		raw, _ := proto.Marshal(a.f)
		if err := s.dispatchNow(a.f.T, raw); err != nil {
			t.Errorf("%+v: %v", a.f, err)
			return
		}
		if len(f.frames()) != before+1 {
			t.Errorf("%+v: %d answers", a.f, len(f.frames())-before)
			return
		}
		want := answers[a.f.T]
		if want == "" {
			want = proto.TError
		}
		typ, msg, code := answer(t, f)
		if typ != want || code != access.Code || !strings.HasPrefix(msg, start) || !strings.HasSuffix(msg, "You can change that in Settings, Devices.") {
			t.Errorf("%+v: %s %q %q", a.f, typ, msg, code)
		}
	}
	for _, a := range asks {
		switch a.need.Who {
		case access.Manager:
			l := access.Everything()
			l.Manage = false
			try(a, l, "This device can't manage Cloud Companion.")
		case access.Data:
			l := access.Everything()
			delete(l.Kinds, a.need.Kind)
			try(a, l, "This device ")
			if a.need.Level == access.Change {
				l := access.Everything()
				l.Kinds[a.need.Kind] = access.Read
				try(a, l, "This device can only read ")
			}
		case access.Paired:
		default:
			t.Errorf("%+v is for %v", a.f, a.need.Who)
		}
	}
	s, f := r.as("d", access.Everything())
	for _, x := range []anyFrame{{T: "backdoor"}, {T: proto.THub, Op: "contacts.dump"}, {T: proto.TChat, Op: "dump"}} {
		n := len(f.frames())
		raw, _ := proto.Marshal(x)
		if err := s.dispatchNow(x.T, raw); err == nil {
			if len(f.frames()) != n+1 {
				t.Fatalf("%+v: no answer", x)
			}
			if _, msg, _ := answer(t, f); !strings.HasPrefix(msg, "unknown") {
				t.Errorf("%+v: %q", x, msg)
			}
		}
	}
}

// With read only the data comes, and what would change it isn't done: not in the hub, not in the history, not in the queue.
func TestReadOnlyChangesNothing(t *testing.T) {
	r := newAccessNode(t)
	r.srv.Chat.Add(&chat.SMS{St: r.st})
	phone, _ := r.as("Phone", kinds("sms", "read"))
	send(t, phone, proto.TSMS, proto.SMSSync{T: proto.TSMS, Messages: []proto.SMSMsg{{ID: "a", Number: "+491711234567", Dir: "in", Body: "hello", TS: 1}}})
	r.st.ChatLog(store.ChatLine{Conn: "signal:me", Peer: "ann", Dir: "in", Body: "hi", TS: 1})
	c, err := r.hub.SaveContact(proto.Contact{Name: "Ada"})
	if err != nil {
		t.Fatal(err)
	}
	mails, _, err := r.hub.MailList("", 0, "")
	if err != nil || len(mails) == 0 {
		t.Fatalf("mail to try with: %v %v", mails, err)
	}

	d, f := r.as("Tablet", kinds("sms", "read", "chat", "read", "contacts", "read", "mail", "read", "calendar", "read"))
	hub := func(h proto.Hub) proto.HubRes {
		h.T, h.ID = proto.THub, 1
		send(t, d, proto.THub, h)
		return last[proto.HubRes](t, f)
	}
	ch := func(c proto.Chat) proto.ChatRes {
		c.T = proto.TChat
		send(t, d, proto.TChat, c)
		return last[proto.ChatRes](t, f)
	}
	if l := hub(proto.Hub{Op: "contacts.list"}); !l.OK || len(l.Contacts) == 0 {
		t.Fatalf("contacts to read: %+v", l)
	}
	if l := ch(proto.Chat{Op: "thread", Conn: "signal:me", Peer: "ann"}); l.Err != "" || len(l.Messages) != 1 {
		t.Fatalf("a chat to read: %+v", l)
	}
	send(t, d, proto.TSMSHistory, proto.SMSHistory{T: proto.TSMSHistory})
	if h := last[proto.SMSHistoryRes](t, f); h.Err != "" || len(h.Messages) != 1 {
		t.Fatalf("texts to read: %+v", h)
	}

	for _, h := range []proto.Hub{{Op: "contacts.save", Contact: &proto.Contact{Name: "New"}}, {Op: "contacts.delete", Href: c.Href}, {Op: "events.save", Event: &proto.Event{Title: "x", Start: "2026-10-25T12:00:00", End: "2026-10-25T13:00:00"}},
		{Op: "mail.mark", ID2: mails[0].ID}, {Op: "mail.delete", ID2: mails[0].ID}, {Op: "mail.send", Rcpt: fakehub.Owner, Subject: "s", Body: "b"}} {
		if res := hub(h); res.OK || res.Code != access.Code {
			t.Errorf("%s: %+v", h.Op, res)
		}
	}
	for _, c := range []proto.Chat{{Op: "send", Conn: "sms", Peer: "+491711234567", Body: "no"}, {Op: "send", Conn: "signal:me", Peer: "ann", Body: "no"}, {Op: "read", Conn: "signal:me", Peer: "ann"}, {Op: "read", Conn: "sms", Peer: "+491711234567"}} {
		if res := ch(c); res.Code != access.Code {
			t.Errorf("%s %s: %+v", c.Op, c.Conn, res)
		}
	}
	if l, _ := r.hub.Contacts(); len(l) != 1 || l[0].Name != "Ada" {
		t.Errorf("the contacts changed: %+v", l)
	}
	if m, _, _ := r.hub.MailList("", 0, ""); len(m) != len(mails) || m[0].Unread != mails[0].Unread {
		t.Errorf("the mail changed: %+v", m)
	}
	if q := r.st.SMSPending(phone.dev); len(q) != 0 {
		t.Errorf("a text was queued: %+v", q)
	}
	if l := r.st.ChatThread("signal:me", "ann", 0, 10); len(l) != 1 || !l[0].Unread {
		t.Errorf("the chat changed: %+v", l)
	}
}

// ---- events

// Each event reaches the devices whose list has its kind, and no other one, though they all announced everything.
func TestEventsGoByTheList(t *testing.T) {
	for topic, need := range access.Topics {
		r := newAccessNode(t)
		_, yes := r.as("With", kinds(string(need.Kind), string(need.Level)))
		l := access.Everything()
		delete(l.Kinds, need.Kind)
		none, no := r.as("Without", l)
		told := func(f *syncIO) (n int) {
			for _, v := range f.frames() {
				if p, ok := v.(proto.Push); ok && p.Topic == topic && p.Kind == "test" {
					n++
				}
			}
			return n
		}
		r.srv.Publish("", topic, "test", nil)
		r.srv.PublishOthers("x", topic, "test", nil)
		r.srv.publishExcept(nil, topic, "test", nil)
		if topic == "agents" { // the one that goes this way
			r.srv.PublishInOrder(topic, "test", nil, nil)
			eventually(t, "in order", func() bool { return told(yes) == 4 })
		}
		if told(yes) == 0 || told(no) != 0 {
			t.Errorf("%s: %d with the kind, %d without", topic, told(yes), told(no))
		}
		r.srv.Publish(none.dev, topic, "test", nil) // sent to it by name
		if told(no) != 0 {
			t.Errorf("%s: sent to the device that has it off", topic)
		}
		// switched on, and off again, while it is connected
		if err := r.srv.SetAccess(none.dev, access.Everything()); err != nil {
			t.Fatal(err)
		}
		r.srv.Publish("", topic, "test", nil)
		if err := r.srv.SetAccess(none.dev, l); err != nil {
			t.Fatal(err)
		}
		r.srv.Publish("", topic, "test", nil)
		if told(no) != 1 {
			t.Errorf("%s: %d after on and off", topic, told(no))
		}
	}
	r := newAccessNode(t)
	_, f := r.as("d", access.Everything())
	n := len(f.frames())
	r.srv.Publish("", "secret", "x", nil)
	if len(f.frames()) != n {
		t.Error("an event that isn't in the table was sent")
	}
}

// ---- the phones' own texts

// A phone brings its texts, and takes those that wait for it, with text messages read only; off, it neither gives nor gets.
func TestAPhoneBringsItsTexts(t *testing.T) {
	r := newAccessNode(t)
	phone, f := r.as("Phone", kinds("sms", "read"))
	sync := func(id string) proto.SMSSyncRes {
		send(t, phone, proto.TSMS, proto.SMSSync{T: proto.TSMS, ID: 1, Messages: []proto.SMSMsg{{ID: id, Number: "+491711234567", Dir: "in", Body: id, TS: 1}}})
		return last[proto.SMSSyncRes](t, f)
	}
	r.st.SMSQueue(phone.dev, "+491711234567", "from the web")
	if res := sync("a"); res.Err != "" || res.Accepted != 1 || len(res.Pending) != 1 {
		t.Fatalf("read only: %+v", res)
	}
	if err := r.srv.SetAccess(phone.dev, kinds("files", "read")); err != nil {
		t.Fatal(err)
	}
	if res := sync("b"); res.Code != access.Code || res.Accepted != 0 || len(res.Pending) != 0 {
		t.Errorf("off: %+v", res)
	}
	if l := r.st.SMSThread(store.NumberKey("+491711234567"), 10); len(l) != 2 { // the first text, and the one that waits
		t.Errorf("texts: %+v", l)
	}
	// and no text is given to it to send any more
	if dev := r.st.SMSRoute("+491711234567"); dev != "" {
		t.Errorf("a new text would go to %q", dev)
	}
	r.srv.Chat.Add(&chat.SMS{St: r.st})
	if err := r.srv.Chat.SendTo(context.Background(), "web", "sms", "+491711234567", "x"); !errors.Is(err, chat.ErrUnavailable) {
		t.Errorf("sent through a phone that is off: %v", err)
	}
}

// ---- other devices

func TestOtherDevicesByTheList(t *testing.T) {
	r := newAccessNode(t)
	target, tIO := r.as("Phone", access.Everything())
	run := func(from access.List, cap string) (string, bool) {
		s, f := r.as("From", from)
		n := count[proto.Cmd](tIO)
		send(t, s, proto.TCmd, proto.Cmd{T: proto.TCmd, ID: 1, To: target.dev, Cap: cap})
		if count[proto.Cmd](tIO) > n {
			return "", true
		}
		return last[proto.CmdRes](t, f).Code, false
	}
	for _, c := range []struct {
		from access.List
		cap  string
		runs bool
	}{
		{kinds("devices", "on"), "page.open", true},
		{kinds("devices", "on"), "notify", true},
		{access.Ordinary(), "page.open", false},
		{kinds("devices", "on"), "sms.send", false},
		{kinds("devices", "on", "sms", "read"), "sms.send", false},
		{kinds("devices", "on", "sms", "change"), "sms.send", true},
		{kinds("devices", "on"), "media.play", false},
		{kinds("devices", "on", "music", "on"), "media.play", true},
		{kinds("music", "on"), "media.play", false},
	} {
		if code, ran := run(c.from, c.cap); ran != c.runs || !ran && code != access.Code {
			t.Errorf("%s with %v: ran %v, code %q", c.cap, c.from, ran, code)
		}
	}
	// the one that runs it needs the kind too
	target.with(kinds("music", "on"))
	if _, ran := run(access.Everything(), "sms.send"); ran {
		t.Error("a phone whose text messages are off was told to send one")
	}
	if r.srv.Online(target.dev, "sms.send") || !r.srv.Online(target.dev, "media.play") {
		t.Error("what it is said to run doesn't follow its list")
	}
	// who is seen
	see := func(l access.List) (nodes, sessions []string) {
		s, f := r.as("Looks", l)
		send(t, s, proto.TNodes, proto.Header{T: proto.TNodes})
		send(t, s, proto.TSessions, proto.Header{T: proto.TSessions})
		for _, n := range last[proto.NodeList](t, f).List {
			if n.Dev != s.dev {
				nodes = append(nodes, n.Dev)
			}
		}
		for _, n := range last[proto.SessionList](t, f).List {
			if !n.Self {
				sessions = append(sessions, n.Dev)
			}
		}
		return
	}
	all := access.Everything()
	delete(all.Kinds, access.Devices)
	if n, s := see(all); len(n)+len(s) != 0 {
		t.Errorf("without the other devices it sees %v %v", n, s)
	}
	if n, s := see(kinds("devices", "on")); !slices.Contains(n, target.dev) || !slices.Contains(s, target.dev) {
		t.Errorf("with them: %v %v", n, s)
	}
}

// A command's result isn't told to a device that lost the access while it ran.
func TestAResultAfterTheAccessWent(t *testing.T) {
	r := newAccessNode(t)
	phone, pIO := r.as("Phone", access.Everything())
	from, f := r.as("Web", access.Everything())
	send(t, from, proto.TCmd, proto.Cmd{T: proto.TCmd, ID: 9, To: phone.dev, Cap: "notify"})
	c := last[proto.Cmd](t, pIO)
	r.as("Other", access.Everything()) // somebody has to manage
	if err := r.srv.SetAccess(from.dev, kinds("files", "read")); err != nil {
		t.Fatal(err)
	}
	send(t, phone, proto.TCmdRes, proto.CmdRes{T: proto.TCmdRes, ID: c.ID, OK: true, Data: map[string]any{"secret": "x"}})
	if res := last[proto.CmdRes](t, f); res.ID != 9 || res.OK || res.Data != nil || res.Code != access.Code {
		t.Errorf("%+v", res)
	}
}

// Others' pages are the cloud browser's: seen and driven only with it, on both sides.
func TestTabsOfOthersNeedTheBrowser(t *testing.T) {
	r := newAccessNode(t)
	r.srv.Browser = browser.Unavailable{Err: errors.New("none")}
	target, _ := r.as("Phone", access.Everything())
	target.ops = make(chan func(context.Context) error, 4)
	target.tabs = map[int]*tab{1: {id: 1, title: "My bank", url: "https://bank.example"}}
	target.active = 1
	target.sendTabs()
	look := func(l access.List) (string, error) {
		s, f := r.as("Looks", l)
		send(t, s, proto.TSessions, proto.Header{T: proto.TSessions})
		title := ""
		for _, n := range last[proto.SessionList](t, f).List {
			if n.Dev == target.dev && len(n.Tabs) > 0 {
				title = n.Tabs[0].Title
			}
		}
		raw, _ := proto.Marshal(proto.Remote{T: proto.TRemote, SID: target.sid, Action: "open", URL: "https://example.com"})
		return title, s.dispatchNow(proto.TRemote, raw)
	}
	if title, err := look(kinds("devices", "on", "browser", "on")); title != "My bank" || err != nil {
		t.Errorf("with both: %q %v", title, err)
	}
	if title, err := look(kinds("devices", "on")); title != "" || err == nil {
		t.Errorf("without the browser: %q %v", title, err)
	}
	n := len(target.ops)
	target.with(kinds("files", "read"))
	if _, err := look(kinds("devices", "on", "browser", "on")); err == nil || len(target.ops) != n {
		t.Errorf("a page was opened on a device without the browser: %v", err)
	}
}

// ---- while it runs

// liveIO is a real connection's end in a test: frames go in by a channel, and what comes out is waited for.
type liveIO struct {
	*scriptIO
	once sync.Once
	end  chan struct{}
}

func (f *liveIO) Read() (string, []byte, error) {
	select {
	case v, ok := <-f.in:
		if !ok {
			return "", nil, io.EOF
		}
		raw, _ := proto.Marshal(v)
		t, err := proto.TypeOf(raw)
		return t, raw, err
	case <-f.end:
		return "", nil, io.EOF
	}
}
func (f *liveIO) Close() error { f.once.Do(func() { close(f.end) }); return nil }

func got[T any](f *liveIO) []T {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []T
	for _, v := range f.sent {
		if x, ok := v.(T); ok {
			out = append(out, x)
		}
	}
	return out
}

// connect signs a paired device in, as a client does.
func connect(t *testing.T, s *Server, l access.List) (dev string, f *liveIO) {
	t.Helper()
	id, key, err := s.Store.NewDevice("d", l)
	if err != nil {
		t.Fatal(err)
	}
	f = &liveIO{scriptIO: &scriptIO{in: make(chan any)}, end: make(chan struct{})}
	go s.ServeConn(f, id)
	within(t, "no challenge", func() bool { return len(got[proto.Challenge](f)) == 1 })
	f.in <- proto.Hello{T: proto.THello, Dev: id, Mac: MAC(key, got[proto.Challenge](f)[0].Nonce)}
	within(t, "no welcome", func() bool { return len(got[proto.Welcome](f)) == 1 })
	t.Cleanup(func() { f.Close() })
	return id, f
}

// A device is told its list when it signs in, and again, without asking, when it changes, by whoever.
func TestADeviceIsToldItsList(t *testing.T) {
	st := store.OpenTest(t)
	s := &Server{Store: st, Log: slog.Default()}
	st.NewDevice("Laptop", access.Everything())
	dev, f := connect(t, s, access.Ordinary())
	if w := got[proto.Welcome](f)[0]; w.Manage || !maps.Equal(w.Access, access.Ordinary().Map()) || w.Access["sms"] != "read" || w.Access["devices"] != "" {
		t.Fatalf("welcome: %+v", w)
	}
	if err := s.SetAccess(dev, kinds("files", "read")); err != nil {
		t.Fatal(err)
	}
	within(t, "not told", func() bool { return len(got[proto.Access](f)) == 1 })
	if a := got[proto.Access](f)[0]; a.Manage || !maps.Equal(a.Access, map[string]string{"files": "read"}) {
		t.Fatalf("access: %+v", a)
	}
	if err := s.SetAccess(dev, kinds("files", "read")); err != nil { // the same again is no news
		t.Fatal(err)
	}
	st.SetAccess(dev, access.Everything()) // another process
	s.look(dev)
	within(t, "not told of a change in the database", func() bool { return len(got[proto.Access](f)) == 2 })
	if a := got[proto.Access](f)[1]; !a.Manage {
		t.Fatalf("access: %+v", a)
	}
}

// An app from before the access lists reads `admin` in the welcome and in the device list: it says what `manage` does. What it then
// asks for goes by its list all the same, and the refusal is an error it shows.
func TestAnAppWithoutAccessLists(t *testing.T) {
	type welcome struct {
		T     string `cbor:"t"`
		Dev   string `cbor:"dev"`
		Admin bool   `cbor:"admin"`
	}
	type deviceList struct {
		List []struct {
			ID    string `cbor:"id"`
			Admin bool   `cbor:"admin"`
		} `cbor:"list"`
	}
	as := func(v, into any) {
		t.Helper()
		b, err := proto.Marshal(v)
		if err == nil {
			err = proto.Decode(b, into)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	st := store.OpenTest(t)
	s := &Server{Store: st, Log: slog.Default()}
	boss, bf := connect(t, s, access.Everything())
	less := access.Everything()
	less.Manage = false
	plain, pf := connect(t, s, less)
	for _, c := range []struct {
		f    *liveIO
		want bool
	}{{bf, true}, {pf, false}} {
		var w welcome
		as(got[proto.Welcome](c.f)[0], &w)
		if w.Admin != c.want || w.Dev == "" {
			t.Errorf("welcome: %+v, want admin %v", w, c.want)
		}
	}
	bf.in <- proto.Header{T: proto.TDevices}
	within(t, "no device list", func() bool { return len(got[proto.DeviceList](bf)) == 1 })
	var l deviceList
	as(got[proto.DeviceList](bf)[0], &l)
	admins := map[string]bool{}
	for _, d := range l.List {
		admins[d.ID] = d.Admin
	}
	if !maps.Equal(admins, map[string]bool{boss: true, plain: false}) {
		t.Errorf("devices: %+v", l.List)
	}
	pf.in <- proto.Header{T: proto.TDevices}
	within(t, "not refused", func() bool { return len(got[proto.Error](pf)) == 1 })
	if e := got[proto.Error](pf)[0]; !strings.HasSuffix(e.Msg, "You can change that in Settings, Devices.") || len(got[proto.DeviceList](pf)) != 0 {
		t.Errorf("refused with %+v", e)
	}
	// one that manages but has less than everything still says admin, and is refused what is off
	few := kinds("files", "read")
	few.Manage = true
	_, ff := connect(t, s, few)
	var w welcome
	as(got[proto.Welcome](ff)[0], &w)
	ff.in <- proto.Hub{T: proto.THub, ID: 1, Op: "mail.folders"}
	within(t, "mail was not answered", func() bool { return len(got[proto.HubRes](ff)) == 1 })
	if r := got[proto.HubRes](ff)[0]; !w.Admin || r.OK || r.Err == "" {
		t.Errorf("mail switched off: %+v %+v", w, r)
	}
}

// slowBrowser has a page that takes as long as it is let.
type slowBrowser struct {
	browser.Session
	opened, closed chan struct{}
}

func (b *slowBrowser) New(context.Context) (browser.Session, error) { return b, nil }
func (b *slowBrowser) SetHandlers(browser.Handlers)                 {}
func (b *slowBrowser) SetSite(context.Context, string) error        { return nil }
func (b *slowBrowser) SetViewport(context.Context, int, int) error  { return nil }
func (b *slowBrowser) SetScale(context.Context, int) error          { return nil }
func (b *slowBrowser) SetCookies(context.Context, []byte) error     { return nil }
func (b *slowBrowser) Cookies(context.Context) ([]byte, error)      { return nil, nil }
func (b *slowBrowser) Close()                                       { close(b.closed) }
func (b *slowBrowser) Open(ctx context.Context, _ string, _ int, _ float64) error {
	close(b.opened)
	<-ctx.Done()
	return ctx.Err()
}

type slowFactory struct{ *slowBrowser }

func (slowFactory) Close() {}

// Switched off while a page loads: the loading ends, the tabs are closed, nothing of the page is sent, and the connection stays.
func TestTheCloudBrowserStopsAtOnce(t *testing.T) {
	st := store.OpenTest(t)
	b := &slowBrowser{opened: make(chan struct{}), closed: make(chan struct{})}
	s := &Server{Store: st, Log: slog.Default(), Browser: slowFactory{b}}
	st.NewDevice("Laptop", access.Everything())
	dev, f := connect(t, s, kinds("browser", "on"))
	f.in <- proto.Open{T: proto.TOpen, URL: "https://example.com", Width: 360, DPR: 1}
	<-b.opened
	if err := s.SetAccess(dev, kinds("files", "read")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-b.closed:
	case <-time.After(20 * time.Second):
		t.Fatal("the page is still open")
	}
	within(t, "not told why", func() bool { l := got[proto.Error](f); return len(l) == 1 && l[0].Code == access.Code })
	f.in <- proto.Header{T: proto.TPing}
	within(t, "the connection is gone", func() bool { return f.pongs() == 1 })
	f.in <- proto.Open{T: proto.TOpen, URL: "https://example.com", Width: 360, DPR: 1}
	within(t, "opened again", func() bool { return len(got[proto.Error](f)) == 2 })
}

// An answer that was being worked on when the kind went off isn't given.
func TestAnAnswerAfterTheAccessWent(t *testing.T) {
	st := store.OpenTest(t)
	asked, on := make(chan struct{}), make(chan struct{})
	real := fakehub.New()
	fh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case asked <- struct{}{}:
			<-on
		default:
		}
		real.ServeHTTP(w, r)
	}))
	defer fh.Close()
	s := &Server{Store: st, Log: slog.Default(), Hub: &davhub.Client{URL: fh.URL, Owner: fakehub.Owner, Token: fakehub.Token, HTTP: http.DefaultClient}}
	st.NewDevice("Laptop", access.Everything())
	dev, f := connect(t, s, kinds("mail", "read"))
	f.in <- proto.Hub{T: proto.THub, ID: 4, Op: "mail.unread"}
	<-asked
	if err := s.SetAccess(dev, kinds("files", "read")); err != nil {
		t.Fatal(err)
	}
	close(on)
	within(t, "no answer", func() bool { return len(got[proto.HubRes](f)) == 1 })
	if a := got[proto.HubRes](f)[0]; a.OK || a.Mails != nil || a.Code != access.Code || a.ID != 4 {
		t.Errorf("%+v", a)
	}
}

// ---- who can manage

func TestTheLastManagerStays(t *testing.T) {
	st := store.OpenTest(t)
	s := &Server{Store: st, Log: slog.Default()}
	a, _, _ := st.NewDevice("A", access.Everything())
	b, _, _ := st.NewDevice("B", access.Everything())
	if err := s.Revoke(b); err != nil {
		t.Fatal(err)
	}
	if err := s.Revoke(a); err != ErrLastManager {
		t.Errorf("signed out: %v", err)
	}
	if err := s.SetAccess(a, access.Ordinary()); err != ErrLastManager {
		t.Errorf("lost it: %v", err)
	}
	if l, err := st.Access(a); err != nil || !l.Same(access.Everything()) {
		t.Errorf("%+v %v", l, err)
	}
	less := access.Ordinary()
	less.Manage = true
	if err := s.SetAccess(a, less); err != nil { // the kinds are another matter
		t.Error(err)
	}
	s.WayBack = func() bool { return true }
	if err := s.Revoke(a); err != nil {
		t.Errorf("with a way back: %v", err)
	}
	if err := s.SetAccess(a, less); !errors.Is(err, store.ErrUnknown) {
		t.Errorf("a signed-out device got a list: %v", err)
	}
}
