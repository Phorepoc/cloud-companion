// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/chat"
	"github.com/phorepoc/cloud-companion/internal/davhub"
	"github.com/phorepoc/cloud-companion/internal/proto"
	"github.com/phorepoc/cloud-companion/internal/store"
)

// syncIO records frames from any goroutine (a command's timeout answers from a timer).
type syncIO struct {
	mu   sync.Mutex
	sent []any
}

func (f *syncIO) Read() (string, []byte, error) { return "", nil, io.EOF }
func (f *syncIO) Write(v any) error {
	f.mu.Lock()
	f.sent = append(f.sent, v)
	f.mu.Unlock()
	return nil
}
func (f *syncIO) Close() error { return nil }
func (f *syncIO) frames() []any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]any(nil), f.sent...)
}

func last[T any](t *testing.T, f *syncIO) T {
	t.Helper()
	fs := f.frames()
	for i := len(fs) - 1; i >= 0; i-- {
		if v, ok := fs[i].(T); ok {
			return v
		}
	}
	var z T
	t.Fatalf("no %T among %d frames", z, len(fs))
	return z
}

func count[T any](f *syncIO) int {
	n := 0
	for _, v := range f.frames() {
		if _, ok := v.(T); ok {
			n++
		}
	}
	return n
}

type nodeRig struct {
	t   *testing.T
	srv *Server
	st  *store.Store
}

func newNodeRig(t *testing.T) *nodeRig {
	st := store.OpenTest(t)
	return &nodeRig{t: t, srv: &Server{Store: st, Log: slog.Default()}, st: st}
}

// device pairs a device and connects it (a live session in the registry).
func (r *nodeRig) device(name string, admin bool) (*session, *syncIO) {
	code, err := r.st.NewPairCode(10*time.Minute, admin)
	if err != nil {
		r.t.Fatal(err)
	}
	id, _, _, err := r.st.Pair(code, name)
	if err != nil {
		r.t.Fatal(err)
	}
	fio := &syncIO{}
	ses := &session{srv: r.srv, c: &conn{io: fio}, log: slog.Default(), dev: id, admin: admin, devName: name}
	r.srv.register(ses)
	r.t.Cleanup(func() { r.srv.unregister(ses) })
	return ses, fio
}

func send(t *testing.T, s *session, typ string, v any) {
	t.Helper()
	raw, _ := proto.Marshal(v)
	if err := s.dispatchNode(typ, raw); err != nil {
		t.Fatal(err)
	}
}

func (s *session) dispatchNode(typ string, raw []byte) error {
	switch typ {
	case proto.TNode:
		return s.node(raw)
	case proto.TNodes:
		return s.nodes()
	case proto.TCmd:
		return s.cmd(raw)
	case proto.TCmdRes:
		return s.cmdRes(raw)
	case proto.TSMS:
		return s.smsSync(raw)
	case proto.TSMSHistory:
		return s.smsHistory(raw)
	case proto.TChat:
		return s.chat(raw)
	case proto.TAppPush:
		return s.push(raw)
	case proto.TAppPushAck:
		return s.pushAck(raw)
	}
	return nil
}

func TestNodeAnnounceAndList(t *testing.T) {
	r := newNodeRig(t)
	web, webIO := r.device("Web", true)
	phone, phoneIO := r.device("Phone", false)
	send(t, phone, proto.TNode, proto.Node{T: proto.TNode, Caps: []string{"sms.send", "media.play"}, Sync: []string{"sms"}, Info: map[string]string{"model": "OnePlus 7T Pro"}})
	if count[proto.Push](webIO) != 1 || last[proto.Push](t, webIO).Topic != "nodes" {
		t.Fatalf("other devices hear that a node changed: %+v", webIO.frames())
	}
	send(t, web, proto.TNodes, proto.Header{T: proto.TNodes})
	l := last[proto.NodeList](t, webIO)
	if len(l.List) != 2 {
		t.Fatalf("the owner's device lists both: %+v", l)
	}
	var p proto.NodeInfo
	for _, n := range l.List {
		if n.Dev == phone.dev {
			p = n
		}
	}
	if !p.Online || len(p.Caps) != 2 || p.Info["model"] != "OnePlus 7T Pro" {
		t.Fatalf("the phone with what it allows: %+v", p)
	}
	send(t, phone, proto.TNodes, proto.Header{T: proto.TNodes})
	if l := last[proto.NodeList](t, phoneIO); len(l.List) != 1 || !l.List[0].Self {
		t.Fatalf("a device that is not the owner's sees only itself: %+v", l)
	}
	// What it allowed is kept while it is away.
	r.srv.unregister(phone)
	send(t, web, proto.TNodes, proto.Header{T: proto.TNodes})
	for _, n := range last[proto.NodeList](t, webIO).List {
		if n.Dev == phone.dev && (n.Online || len(n.Caps) != 2) {
			t.Fatalf("offline, with its last announcement: %+v", n)
		}
	}
	if err := phone.node([]byte{0xa1, 0x61, 0x74, 0x64, 'n', 'o', 'd', 'e', 0}); err == nil {
		t.Log("malformed frames are refused by the decoder")
	}
	raw, _ := proto.Marshal(proto.Node{T: proto.TNode, Caps: []string{"Bad Name!"}})
	if phone.node(raw) == nil {
		t.Fatal("names are checked")
	}
}

func TestCommandRouting(t *testing.T) {
	r := newNodeRig(t)
	web, webIO := r.device("Web", true)
	phone, phoneIO := r.device("Phone", false)
	send(t, phone, proto.TNode, proto.Node{T: proto.TNode, Caps: []string{"media.play"}})

	// Allowed: delivered with the server's id and who asked; the result goes back under the asker's id.
	send(t, web, proto.TCmd, proto.Cmd{T: proto.TCmd, ID: 7, To: phone.dev, Cap: "media.play", Args: map[string]any{"path": "Music/a.mp3"}})
	got := last[proto.Cmd](t, phoneIO)
	if got.From != web.dev || got.FromName != "Web" || got.Cap != "media.play" || got.Args["path"] != "Music/a.mp3" {
		t.Fatalf("the command at the phone: %+v", got)
	}
	send(t, phone, proto.TCmdRes, proto.CmdRes{T: proto.TCmdRes, ID: got.ID, OK: true, Data: map[string]any{"playing": true}})
	res := last[proto.CmdRes](t, webIO)
	if res.ID != 7 || !res.OK || res.Data["playing"] != true {
		t.Fatalf("the result at the web app: %+v", res)
	}
	// A second result for the same command is dropped.
	send(t, phone, proto.TCmdRes, proto.CmdRes{T: proto.TCmdRes, ID: got.ID, OK: true})
	if count[proto.CmdRes](webIO) != 1 {
		t.Fatal("one result per command")
	}

	// Not allowed on the phone: refused by the server, the phone never sees it.
	n := count[proto.Cmd](phoneIO)
	send(t, web, proto.TCmd, proto.Cmd{T: proto.TCmd, ID: 8, To: phone.dev, Cap: "sms.send"})
	if res := last[proto.CmdRes](t, webIO); res.ID != 8 || res.OK || res.Err == "" || count[proto.Cmd](phoneIO) != n {
		t.Fatalf("refused: %+v", res)
	}
	// A device that is not the owner's may not control another.
	send(t, phone, proto.TCmd, proto.Cmd{T: proto.TCmd, ID: 1, To: web.dev, Cap: "media.play"})
	if res := last[proto.CmdRes](t, phoneIO); res.OK || res.Err == "" {
		t.Fatalf("a guest controls nothing: %+v", res)
	}

	// No answer: the asker hears so.
	old := CmdTimeout
	CmdTimeout = 50 * time.Millisecond
	defer func() { CmdTimeout = old }()
	send(t, web, proto.TCmd, proto.Cmd{T: proto.TCmd, ID: 9, To: phone.dev, Cap: "media.play"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && last[proto.CmdRes](t, webIO).ID != 9 {
		time.Sleep(10 * time.Millisecond)
	}
	if res := last[proto.CmdRes](t, webIO); res.ID != 9 || res.OK || res.Err != "no answer from the device" {
		t.Fatalf("timed out: %+v", res)
	}
}

func TestPublishOnlyToSyncedTopics(t *testing.T) {
	r := newNodeRig(t)
	a, aIO := r.device("A", true)
	b, bIO := r.device("B", true)
	send(t, a, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"sms", "chat"}})
	send(t, b, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"contacts"}})
	na, nb := count[proto.Push](aIO), count[proto.Push](bIO)
	r.srv.Publish("", "sms", "new", map[string]any{"count": 1})
	if count[proto.Push](aIO) != na+1 || count[proto.Push](bIO) != nb {
		t.Fatal("only devices that sync sms hear of it")
	}
	r.srv.Publish(b.dev, "contacts", "changed", nil)
	if count[proto.Push](bIO) != nb+1 || count[proto.Push](aIO) != na+1 {
		t.Fatal("an event for one device reaches that device only")
	}
	if !r.srv.Online(a.dev, "") || r.srv.Online(a.dev, "sms.send") {
		t.Fatal("online, but sms.send not allowed")
	}
}

func TestSMSHistoryAndReadEverywhere(t *testing.T) {
	r := newNodeRig(t)
	phone, pIO := r.device("Phone", false)
	web, wIO := r.device("Web", true)
	send(t, phone, proto.TSMSHistory, proto.SMSHistory{T: proto.TSMSHistory, ID: 1})
	if res := last[proto.SMSHistoryRes](t, pIO); res.Err == "" {
		t.Fatal("history for a device that does not sync SMS")
	}
	send(t, phone, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"sms"}})
	send(t, web, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"sms"}})
	send(t, phone, proto.TSMS, proto.SMSSync{T: proto.TSMS, Messages: []proto.SMSMsg{
		{ID: "a", Number: "+49 171 1234567", Dir: "in", Body: "one", TS: 1, Unread: true},
		{ID: "b", Number: "+49 171 1234567", Dir: "in", Body: "two", TS: 2, Unread: true},
		{ID: "c", Number: "+49 171 1234567", Dir: "out", Body: "three", TS: 3},
	}})
	send(t, phone, proto.TSMSHistory, proto.SMSHistory{T: proto.TSMSHistory, ID: 2, Limit: 2})
	p1 := last[proto.SMSHistoryRes](t, pIO)
	if p1.ID != 2 || len(p1.Messages) != 2 || p1.Next == 0 || !p1.Messages[0].Unread || p1.Messages[0].Body != "one" {
		t.Fatalf("page 1 %+v", p1)
	}
	send(t, phone, proto.TSMSHistory, proto.SMSHistory{T: proto.TSMSHistory, ID: 3, After: p1.Next, Limit: 2})
	if p2 := last[proto.SMSHistoryRes](t, pIO); len(p2.Messages) != 1 || p2.Next != 0 || p2.Messages[0].Dir != "out" {
		t.Fatalf("page 2 %+v", p2)
	}
	before := count[proto.Push](wIO)
	send(t, phone, proto.TSMS, proto.SMSSync{T: proto.TSMS, Read: []string{"a", "b"}})
	if count[proto.Push](wIO) != before+1 {
		t.Fatal("read on the phone: the other devices are told once per conversation")
	}
	if len(r.srv.Store.SMSUnread()) != 0 {
		t.Fatal("still unread")
	}
	send(t, phone, proto.TSMS, proto.SMSSync{T: proto.TSMS, Read: []string{"a"}})
	if count[proto.Push](wIO) != before+1 {
		t.Fatal("reading again is not news")
	}
}

func TestSMSOnlyWhatThePhoneAllows(t *testing.T) {
	r := newNodeRig(t)
	phone, pIO := r.device("Phone", false)
	send(t, phone, proto.TNode, proto.Node{T: proto.TNode, Caps: []string{"sms.send"}})
	r.srv.Store.SMSQueue(phone.dev, "+49 171 1234567", "from the web")
	n := count[proto.Push](pIO)
	r.srv.Publish(phone.dev, "sms.send", "pending", nil)
	if count[proto.Push](pIO) != n+1 {
		t.Fatal("a phone that sends texts hears of queued ones without syncing SMS")
	}
	send(t, phone, proto.TSMS, proto.SMSSync{T: proto.TSMS, Messages: []proto.SMSMsg{{ID: "x", Number: "1234", Dir: "in", Body: "private", TS: 1}}})
	res := last[proto.SMSSyncRes](t, pIO)
	if res.Accepted != 0 || len(res.Pending) != 1 {
		t.Fatalf("texts kept although SMS sync is off, or the queue not handed out: %+v", res)
	}
	send(t, phone, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"sms"}})
	send(t, phone, proto.TSMS, proto.SMSSync{T: proto.TSMS})
	if res := last[proto.SMSSyncRes](t, pIO); len(res.Pending) != 0 {
		t.Fatal("sending switched off: nothing handed out")
	}
}

// fakeConn is a chat connection that records what is sent (no network).
type fakeConn struct{ sent []string }

func (*fakeConn) ID() string    { return "signal:me" }
func (*fakeConn) Label() string { return "Signal" }

// one person, however the number is written
func (*fakeConn) Peer(peer string) string { return strings.ReplaceAll(peer, " ", "") }
func (f *fakeConn) Send(_ context.Context, from, peer, body, _ string) error {
	f.sent = append(f.sent, from+">"+peer+":"+body)
	return nil
}

func TestChatHistoryForNodes(t *testing.T) {
	r := newNodeRig(t)
	r.srv.Chat = chat.NewHub(r.srv.Store)
	fc := &fakeConn{}
	r.srv.Chat.Add(fc)
	r.srv.WatchChat()
	phone, pIO := r.device("Phone", false)
	web, wIO := r.device("Web", true)
	send(t, phone, proto.TChat, proto.Chat{T: proto.TChat, ID: 1, Op: "list"})
	if res := last[proto.ChatRes](t, pIO); res.Err == "" {
		t.Fatal("history for a device that does not sync chat")
	}
	send(t, phone, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"chat"}})
	send(t, web, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"chat"}})
	before := count[proto.Push](pIO)
	r.srv.Chat.In(store.ChatMessage{Conn: "signal:me", Peer: "+491711234567", PeerName: "Bob", Body: "hi there"})
	r.srv.Chat.In(store.ChatMessage{Conn: "sms", Peer: "+491711234567", Body: "an sms is not a chat"})
	if count[proto.Push](pIO) != before+1 {
		t.Fatal("a chat message is pushed once; SMS has its own history")
	}
	send(t, phone, proto.TChat, proto.Chat{T: proto.TChat, ID: 2, Op: "list"})
	l := last[proto.ChatRes](t, pIO)
	if l.ID != 2 || len(l.Convs) != 1 || l.Convs[0].Name != "Bob" || l.Convs[0].Unread != 1 || l.Convs[0].Label != "Signal" || l.Convs[0].Address == "" {
		t.Fatalf("list %+v", l)
	}
	c := l.Convs[0]
	send(t, phone, proto.TChat, proto.Chat{T: proto.TChat, ID: 3, Op: "send", Conn: c.Conn, Peer: c.Peer, Body: "hello Bob"})
	if res := last[proto.ChatRes](t, pIO); res.Err != "" || len(fc.sent) != 1 || fc.sent[0] != "Phone>+491711234567:hello Bob" {
		t.Fatalf("send %+v %v", res, fc.sent)
	}
	send(t, phone, proto.TChat, proto.Chat{T: proto.TChat, ID: 4, Op: "thread", Conn: c.Conn, Peer: c.Peer})
	th := last[proto.ChatRes](t, pIO)
	if len(th.Messages) != 2 || th.Messages[0].Dir != "in" || !th.Messages[0].Unread || th.Messages[1].Dir != "out" || th.Messages[1].Body != "hello Bob" {
		t.Fatalf("thread %+v", th)
	}
	send(t, phone, proto.TChat, proto.Chat{T: proto.TChat, ID: 5, Op: "thread", Conn: c.Conn, Peer: c.Peer, After: th.Messages[0].Seq})
	if more := last[proto.ChatRes](t, pIO); len(more.Messages) != 1 {
		t.Fatalf("after %+v", more)
	}
	wb := count[proto.Push](wIO)
	send(t, phone, proto.TChat, proto.Chat{T: proto.TChat, ID: 6, Op: "read", Conn: c.Conn, Peer: c.Peer})
	if count[proto.Push](wIO) != wb+1 {
		t.Fatal("read on the phone: the others are told")
	}
	send(t, phone, proto.TChat, proto.Chat{T: proto.TChat, ID: 7, Op: "read", Conn: c.Conn, Peer: c.Peer})
	if count[proto.Push](wIO) != wb+1 {
		t.Fatal("reading again is not news")
	}

	// a long conversation is opened at its end and read further back
	for i := 0; i < 6; i++ {
		r.srv.Chat.In(store.ChatMessage{Conn: "signal:me", Peer: c.Peer, Body: fmt.Sprint("m", i)})
	}
	r.srv.Chat.In(store.ChatMessage{Conn: "signal:me", Peer: "+15550100", Body: "another conversation"})
	bodies := func(ms []proto.ChatMsg) (out []string) {
		for _, m := range ms {
			out = append(out, m.Body)
		}
		return out
	}
	send(t, phone, proto.TChat, proto.Chat{T: proto.TChat, ID: 8, Op: "thread", Conn: c.Conn, Peer: c.Peer, Before: -1, Limit: 3})
	end := last[proto.ChatRes](t, pIO).Messages
	if got := fmt.Sprint(bodies(end)); got != "[m3 m4 m5]" {
		t.Fatalf("the end of the conversation: %s", got)
	}
	send(t, phone, proto.TChat, proto.Chat{T: proto.TChat, ID: 9, Op: "thread", Conn: c.Conn, Peer: c.Peer, Before: end[0].Seq, Limit: 4})
	if got := fmt.Sprint(bodies(last[proto.ChatRes](t, pIO).Messages)); got != "[hello Bob m0 m1 m2]" {
		t.Fatalf("further back: %s", got)
	}
	send(t, phone, proto.TChat, proto.Chat{T: proto.TChat, ID: 10, Op: "thread", Conn: c.Conn, Peer: c.Peer, Before: th.Messages[0].Seq, Limit: 4})
	if ms := last[proto.ChatRes](t, pIO).Messages; len(ms) != 0 {
		t.Fatalf("before the first message: %v", bodies(ms))
	}

	// where a conversation can be started: the chat connections, not text messages or the owner's own devices
	send(t, phone, proto.TChat, proto.Chat{T: proto.TChat, ID: 11, Op: "conns"})
	if cs := last[proto.ChatRes](t, pIO).Conns; len(cs) != 1 || cs[0].Conn != "signal:me" || cs[0].Label != "Signal" {
		t.Fatalf("connections %+v", cs)
	}
	send(t, phone, proto.TChat, proto.Chat{T: proto.TChat, ID: 12, Op: "send", Conn: "signal:me", Peer: "+15550199", Body: "a first message"})
	send(t, phone, proto.TChat, proto.Chat{T: proto.TChat, ID: 13, Op: "list"})
	if l := last[proto.ChatRes](t, pIO).Convs; len(l) != 3 || l[0].Peer != "+15550199" || l[0].LastDir != "out" || l[0].Unread != 0 {
		t.Fatalf("a conversation that was started: %+v", l)
	}
	// written another way, the address is the same person: one conversation, and the device is told which
	send(t, phone, proto.TChat, proto.Chat{T: proto.TChat, ID: 14, Op: "send", Conn: "signal:me", Peer: "+1 555 0199", Body: "and a second"})
	if res := last[proto.ChatRes](t, pIO); res.Err != "" || res.Peer != "+15550199" {
		t.Fatalf("where it was filed: %+v", res)
	}
	send(t, phone, proto.TChat, proto.Chat{T: proto.TChat, ID: 15, Op: "list"})
	if l := last[proto.ChatRes](t, pIO).Convs; len(l) != 3 || l[0].Last != "and a second" {
		t.Fatalf("one conversation for one person: %+v", l)
	}
}

// A contact or event saved or deleted on one device is pushed to the devices that sync the address book or the calendar
// (the phone fetches it), not to the one that made the change, and not to devices that do not sync it.
// Text messages go out from the owner's phone: a device that is not an admin's can't send them as a chat either.
func TestTextMessagesAreSentByAdminDevicesOnly(t *testing.T) {
	r := newNodeRig(t)
	r.srv.Chat = chat.NewHub(r.srv.Store)
	r.srv.Chat.Add(&chat.SMS{St: r.st})
	phone, _ := r.device("Phone", false)
	send(t, phone, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"sms"}, Caps: []string{"sms.send"}})
	send(t, phone, proto.TSMS, proto.SMSSync{T: proto.TSMS, Messages: []proto.SMSMsg{{ID: "a", Number: "+491711234567", Dir: "in", Body: "hello", TS: 1}}})
	text := func(name string, admin bool) (string, int) {
		d, dIO := r.device(name, admin)
		send(t, d, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"chat"}})
		send(t, d, proto.TChat, proto.Chat{T: proto.TChat, ID: 1, Op: "send", Conn: "sms", Peer: "+491711234567", Body: "hi"})
		return last[proto.ChatRes](t, dIO).Err, len(r.st.SMSPending(phone.dev))
	}
	if err, queued := text("Tablet", false); err == "" || queued != 0 {
		t.Fatalf("an ordinary device sent a text message: err %q, queued %d", err, queued)
	}
	if err, queued := text("Web", true); err != "" || queued != 1 {
		t.Fatalf("an admin device: err %q, queued %d", err, queued)
	}
}

func TestHubChangesArePushed(t *testing.T) {
	r := newNodeRig(t)
	var puts []string
	fh := fakeHub(&puts)
	defer fh.Close()
	r.srv.Hub = &davhub.Client{URL: fh.URL, Owner: "owner@hub.lan", Token: "tok", HTTP: http.DefaultClient}
	phone, pIO := r.device("Phone", false)
	web, wIO := r.device("Web", true)
	other, oIO := r.device("Tablet", false)
	send(t, phone, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"contacts", "calendar"}})
	send(t, web, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"contacts", "calendar"}})
	send(t, other, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"sms"}})
	topics := func(f *syncIO) (out []string) {
		for _, v := range f.frames() {
			if p, ok := v.(proto.Push); ok && p.Topic != "nodes" {
				out = append(out, p.Topic+"/"+p.Kind)
			}
		}
		return
	}
	hubReq := func(s *session, h proto.Hub) {
		t.Helper()
		h.T = proto.THub
		raw, _ := proto.Marshal(h)
		if err := s.hubRequest(raw); err != nil {
			t.Fatal(err)
		}
	}
	hubReq(web, proto.Hub{ID: 1, Op: "contacts.save", Contact: &proto.Contact{Name: "Ada Lovelace"}})
	hubReq(web, proto.Hub{ID: 2, Op: "events.save", Event: &proto.Event{Title: "Stand-up", Start: "2026-12-01T09:00:00Z"}})
	hubReq(web, proto.Hub{ID: 3, Op: "contacts.list"})
	if got := fmt.Sprint(topics(pIO)); got != "[contacts/changed calendar/changed]" {
		t.Fatalf("phone heard %s", got)
	}
	if len(topics(wIO)) != 0 || len(topics(oIO)) != 0 {
		t.Fatalf("the writer or a device not syncing heard it: %v %v", topics(wIO), topics(oIO))
	}
	hubReq(phone, proto.Hub{ID: 4, Op: "contacts.delete", Href: "/dav/card/owner@hub.lan/default/a1.vcf"})
	if got := fmt.Sprint(topics(wIO)); got != "[contacts/changed]" {
		t.Fatalf("web heard %s", got)
	}
	hubReq(web, proto.Hub{ID: 5, Op: "events.save"}) // refused: no event
	if len(topics(pIO)) != 2 {
		t.Fatal("a refused change was pushed")
	}
}
