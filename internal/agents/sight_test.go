// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/aigw"
	"github.com/phorepoc/cloud-companion/internal/store"
)

func without(ks ...access.Kind) access.List {
	l := access.Everything()
	for _, k := range ks {
		delete(l.Kinds, k)
	}
	return l
}

// hears is the events, by kind, that a device with a list got since the last time.
func (r *rig) hears(l access.List, from *int) []string {
	r.evMu.Lock()
	defer r.evMu.Unlock()
	var out []string
	for _, e := range r.all[*from:] {
		if e.may != nil && !e.may(l) {
			continue
		}
		s := e.kind
		if e.kind == "workspace" && e.data == nil {
			s = "ask"
		}
		out = append(out, s)
	}
	*from = len(r.all)
	return out
}

func refusal(err error) string {
	var no *access.Refusal
	if errors.As(err, &no) {
		return no.Msg
	}
	return fmt.Sprint("not a refusal: ", err)
}

func mail(ref string) NewItem { return NewItem{Kind: "mail", Ref: ref} }

// A device whose list lacks one kind that is in the workspace gets nothing of it: no contents, no name, no event. What was said with
// the thing there still counts once it is taken out, until the conversation is cleared.
func TestADeviceThatLacksAKind(t *testing.T) {
	r, f, _ := inSpace(t)
	f.put("m1", "Lunch in Porto")
	list := without(access.Mail, access.Calendar)
	dev, at := r.device(list), 0
	if w := r.Workspace(dev); w.Chat == nil || w.Missing != "" {
		t.Fatalf("nothing is in it yet: %+v", w)
	}
	r.hears(list, &at)
	r.add(nil, []NewItem{mail("m1")}, "calendar")
	if got := fmt.Sprint(r.hears(list, &at)); got != "[ask]" && got != "[ask deleted]" && got != "[deleted ask]" {
		t.Errorf("events: %v", got)
	}
	const sentence = "To see the AI workspace, this device also needs access to mail and the calendar. You can change that in Settings, Devices."
	blind := func(when string) {
		t.Helper()
		if w := r.Workspace(dev); !w.On || w.Chat != nil || len(w.Items)+len(w.Apps) != 0 || w.Missing != sentence {
			t.Errorf("%s: %+v", when, w)
		}
		c := r.Workspace(r.dev).Chat.ID
		if l := r.Chats(dev); slices.ContainsFunc(l, func(x Chat) bool { return x.ID == c }) || len(r.Search(dev, "porto")) != 0 {
			t.Errorf("%s: %+v", when, l)
		}
		_, chat := r.Chat(dev, c, 0, 9)
		_, ask := r.AskWorkspace("Hi", "", nil, Origin{Dev: dev})
		for what, err := range map[string]error{"chat": chat, "ask": ask, "send": r.Send(c, "Hi", Origin{Dev: dev}), "stop": r.Stop(dev, c), "clear": r.Clear(dev, c), "read": r.Read(dev, c),
			"archive": r.Archive(dev, c, true), "delete": r.DeleteChat(dev, c), "compact": r.Compact(dev, c), "go on": r.GoOn(dev, c), "retry": r.Retry(dev, c, 1), "group": r.SetGroup(dev, c, nil, nil),
			"add": r.AddToWorkspace(t.Context(), dev, nil, []NewItem{file("trip.txt")}, nil), "take out": r.TakeOut(dev, nil, []int64{1}, nil, nil)} {
			if s := refusal(err); s != sentence {
				t.Errorf("%s, %s: %s", when, what, s)
			}
		}
	}
	blind("put in")

	r.gw.say = func(_ context.Context, _ aigw.Question, w func(string)) error { w("Lunch is in Porto"); return nil }
	c := r.question("Where is lunch?")
	r.quiet(c)
	if got := r.hears(list, &at); len(got) != 0 {
		t.Errorf("it heard of what was said: %v", got)
	}
	blind("said")

	w := r.Workspace(r.dev)
	if err := r.TakeOut(r.dev, nil, []int64{w.Items[0].Item}, []string{"calendar"}, nil); err != nil {
		t.Fatal(err)
	}
	blind("taken out")
	if e := New(r.st, r.gw, r.tell, quietLog()); e.Workspace(dev).Missing != sentence {
		t.Error("a restart opens it")
	}
	if got := r.hears(list, &at); len(got) != 0 {
		t.Errorf("events: %v", got)
	}

	if err := r.Clear(r.dev, c); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(r.hears(list, &at)); got != "[workspace chat]" {
		t.Errorf("events: %v", got)
	}
	if w := r.Workspace(dev); w.Missing != "" || w.Chat == nil || w.Chat.Last != "" {
		t.Errorf("cleared: %+v %+v", w, w.Chat)
	}
	p, err := r.Chat(dev, c, 0, 9)
	if err != nil || len(p.Messages) != 0 || p.More || !strings.Contains(p.Missing, "all older messages") || !strings.Contains(p.Missing, "mail and the calendar") {
		t.Errorf("%+v %v", p, err)
	}
	if len(r.Search(dev, "porto")) != 0 || len(r.Search(r.dev, "porto")) != 1 {
		t.Error("the search")
	}
	if p, _ := r.Chat(r.dev, c, 0, 9); len(p.Messages) != 2 || p.Missing != "" {
		t.Errorf("%+v", p)
	}
	// what is said now is for both
	if _, err := r.AskWorkspace("And now?", "", nil, Origin{Dev: dev}); err != nil {
		t.Fatal(err)
	}
	r.quiet(c)
	if p, _ := r.Chat(dev, c, 0, 1); len(p.Messages) != 1 || !p.More {
		t.Errorf("%+v", p)
	}
	if p, _ := r.Chat(dev, c, 0, 2); len(p.Messages) != 2 || p.More && p.Missing != "" {
		t.Errorf("%+v", p)
	}

	// put in once more and switched off: the conversation stays, for whoever may read all of it
	r.add(nil, []NewItem{mail("m1")})
	r.question("Again?")
	r.quiet(c)
	if err := r.SetWorkspace(false); err != nil {
		t.Fatal(err)
	}
	if w := r.Workspace(dev); w.On || w.Missing != "" {
		t.Errorf("off: %+v", w)
	}
	if _, err := r.Chat(dev, c, 0, 9); !strings.HasPrefix(refusal(err), "To see this conversation, this device also needs access to mail.") {
		t.Error(err)
	}
	if _, err := r.Chat(r.dev, c, 0, 9); err != nil {
		t.Error(err)
	}
}

// The answer to a pager never leaves a device without what it may see: hidden messages do not end the pages.
func TestPagesOverWhatIsHidden(t *testing.T) {
	r, _, _ := inSpace(t)
	r.add(nil, []NewItem{file("trip.txt")})
	c := r.question("first")
	r.quiet(c)
	r.TakeOut(r.dev, nil, []int64{r.Workspace(r.dev).Items[0].Item}, nil, nil)
	r.Clear(r.dev, c)
	r.St.AddAgentMsgs(c, store.AgentMsg{Role: store.RoleUser, Body: "open"})
	for i := range 30 {
		r.St.AddAgentMsgs(c, store.AgentMsg{Role: store.RoleUser, Body: fmt.Sprint("hidden ", i), Kinds: "files"})
	}
	r.Clear(r.dev, c)
	r.St.AddAgentMsgs(c, store.AgentMsg{Role: store.RoleUser, Body: "newest"})
	dev := r.device(without(access.Files))
	p, err := r.Chat(dev, c, 0, 1)
	if err != nil || len(p.Messages) != 1 || p.Messages[0].Body != "newest" || !p.More || p.Missing != "" {
		t.Fatalf("%+v %v", p, err)
	}
	if p, _ = r.Chat(dev, c, p.Messages[0].ID, 1); len(p.Messages) != 1 || p.Messages[0].Body != "open" || p.More || p.Missing == "" {
		t.Fatalf("%+v", p)
	}
}

// A device puts in what it may read, and nothing else.
func TestPutInByWhoMayReadIt(t *testing.T) {
	r, f, _ := inSpace(t)
	f.put("xmpp:a bob", "Hi")
	f.put("sms 491", "Your code is 123")
	f.put("m1", "Lunch")
	dev := r.device(access.List{Kinds: map[access.Kind]access.Level{access.AI: access.On, access.Files: access.Read, access.Calendar: access.Read}})
	for _, n := range []NewItem{mail("m1"), {Kind: "chat", Ref: "xmpp:a bob"}, {Kind: "chat", Ref: "sms 491"}, {Kind: "post", Ref: "m1"}} {
		if s := refusal(r.AddToWorkspace(t.Context(), dev, nil, []NewItem{file("trip.txt"), n}, nil)); !strings.HasSuffix(s, "You can change that in Settings, Devices.") {
			t.Errorf("%v: %s", n, s)
		}
	}
	if len(r.Workspace(r.dev).Items) != 0 {
		t.Fatal("a part of it was put in")
	}
	if err := r.AddToWorkspace(t.Context(), dev, nil, []NewItem{file("trip.txt"), {Kind: "text", Text: "Dropped"}}, []string{"calendar"}); err != nil {
		t.Fatal(err) // to read them is enough
	}
	r.add(nil, []NewItem{{Kind: "chat", Ref: "sms 491"}})
	if s := r.Workspace(dev).Missing; !strings.Contains(s, "access to text messages.") {
		t.Error(s)
	}
	if w := r.Workspace(r.device(without(access.Chat))); w.Missing != "" {
		t.Error("text messages are not chats: ", w.Missing)
	}
}

// Windows count as what they show, on the device that asks.
func TestTheKindsOfWindows(t *testing.T) {
	r, _, _ := inSpace(t)
	win := func(id string) Window { return Window{ID: id, Name: id, Text: "It says 7"} }
	some := r.device(access.List{Kinds: map[access.Kind]access.Level{access.AI: access.On, access.Feeds: access.Read}})
	for _, id := range []string{"mail", "android", "photos"} {
		if _, err := r.AskWorkspace("Hi", "", []Window{win("feeds"), win(id)}, Origin{Dev: some}); !strings.Contains(refusal(err), "Settings, Devices") {
			t.Errorf("%s: %v", id, err)
		}
	}
	c, err := r.AskWorkspace("Hi", "", []Window{win("feeds"), win("chats")}, Origin{Dev: some})
	if err != nil {
		t.Fatal(err)
	}
	r.quiet(c)
	is := func(want string) {
		t.Helper()
		r.mu.Lock()
		defer r.mu.Unlock()
		if got := r.holds(c).String(); got != want {
			t.Errorf("it holds %q, not %q", got, want)
		}
	}
	is("feeds")
	r.question("Hi", win("chats"))
	r.quiet(c)
	is("sms,contacts,feeds")
	r.TakeOut(r.dev, nil, nil, nil, []string{"chats"})
	is("sms,contacts,feeds")
	r.Clear(r.dev, c)
	is("")
}

// An answer ends when the device that asked may not read all of it any more: by its list, or by what is put in meanwhile.
func TestTheWorkspaceEndsAnswers(t *testing.T) {
	r, f, _ := inSpace(t)
	live := r.watched()
	f.put("m1", "Lunch")
	said, on := make(chan string, 9), make(chan struct{})
	r.gw.say = slowly(said, on)
	list := without(access.Mail)
	dev := r.device(list)
	c, err := r.AskWorkspace("Hi", "", nil, Origin{Dev: dev})
	if err != nil {
		t.Fatal(err)
	}
	<-said
	r.add(nil, []NewItem{file("trip.txt")}) // it may read that
	delete(list.Kinds, access.Photos)       // and photos are not in it
	r.st.SetAccess(dev, list)
	live.Apply(dev, list)
	r.mu.Lock()
	if r.runs[c] == nil || r.runs[c].stopped {
		t.Error("it was cut for nothing")
	}
	r.mu.Unlock()
	r.add(nil, []NewItem{mail("m1")})
	if s := r.quiet(c); s != "user: Hi | Ada: One [stopped]" {
		t.Fatal(s)
	}
	if ms := r.st.AgentMsgsBefore(c, 0, 9); ms[1].Kinds != "mail,files" {
		t.Errorf("what was written while it was there: %q", ms[1].Kinds)
	}

	// the list changes in the middle of an answer
	list = access.Everything()
	dev = r.device(list)
	if _, err := r.AskWorkspace("More", "", nil, Origin{Dev: dev}); err != nil {
		t.Fatal(err)
	}
	<-said
	list = without(access.Files)
	r.st.SetAccess(dev, list)
	live.Apply(dev, list)
	if s := r.quiet(c); !strings.HasSuffix(s, "user: More | Ada: One [stopped]") {
		t.Fatal(s)
	}
	if _, ms := r.chat(c); !strings.HasPrefix(ms[3].Error, "It was stopped: the device that asked") {
		t.Errorf("%+v", ms[3])
	}
	if n := len(live.Who()); n != 0 {
		t.Errorf("%d are still noted", n)
	}
	// nothing in it is asked for by a list that lost it, also where no notice came
	r.Hold = nil
	r.gw.say = func(ctx context.Context, q aigw.Question, w func(string)) error {
		r.st.SetAccess(dev, without(access.Files))
		return uses(`read_item {"item":1}`)(ctx, q, w)
	}
	r.st.SetAccess(dev, access.Everything())
	r.AskWorkspace("Read it", "", nil, Origin{Dev: dev})
	if s := r.quiet(c); !strings.Contains(s, "The workspace is closed") || strings.Contains(s, "train") {
		t.Error(s)
	}
}

// A question that this server asks by itself brings its kind: the conversation is gone from a device that lacks it, and from the phone
// logins, until it is cleared.
func TestAQuestionThatTellsOfAKind(t *testing.T) {
	r := newRig(t)
	a := r.agent("Ada")
	c := r.open(a)
	list, at := without(access.Feeds), 0
	dev := r.device(list)
	r.send(c, "Hi")
	r.quiet(c)
	r.hears(list, &at)
	unread, _ := r.chat(c)
	got := make(chan store.AgentMsg, 2)
	o := Origin{Server: true, Via: "Daily summary", Tells: []access.Kind{access.Feeds}, Over: func(m store.AgentMsg) { got <- m }}
	if err := r.Send(c, "The news", o); err != nil {
		t.Fatal(err)
	}
	if m := <-got; m.Body != "You said: The news" || m.Kinds != "feeds" || m.State != "" {
		t.Errorf("%+v", m)
	}
	if v, _ := r.chat(c); v.Unread != unread.Unread+1 {
		t.Errorf("%d unread, and %d before", v.Unread, unread.Unread)
	}
	if l := fmt.Sprint(r.hears(list, &at)); l != "[deleted]" {
		t.Errorf("it heard %s", l)
	}
	if _, err := r.Chat(dev, c, 0, 9); refusal(err) != "To see this conversation, this device also needs access to feeds. You can change that in Settings, Devices." || len(r.Chats(dev)) != 0 {
		t.Error(err)
	}
	if err := r.Send(c, "Hi", Origin{Login: "n9"}); err != ErrNotFound {
		t.Errorf("a phone login: %v", err)
	}
	if err := r.Send(c, "The news", o); err != nil { // the next day
		t.Fatal(err)
	}
	<-got
	r.quiet(c)
	if err := r.Clear(r.dev, c); err != nil {
		t.Fatal(err)
	}
	if p, err := r.Chat(dev, c, 0, 9); err != nil || len(p.Messages) != 2 || p.Missing == "" {
		t.Errorf("%+v %v", p, err)
	}
	// a conversation that is deleted meanwhile
	r.gw.say = func(ctx context.Context, _ aigw.Question, _ func(string)) error { <-ctx.Done(); return ctx.Err() }
	if err := r.Send(c, "The news", o); err != nil {
		t.Fatal(err)
	}
	if err := r.DeleteChat(r.dev, c); err != nil {
		t.Fatal(err)
	}
	if m := <-got; m.ID != 0 {
		t.Errorf("%+v", m)
	}
}
