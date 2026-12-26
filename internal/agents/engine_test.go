// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package agents

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/aigw"
	"github.com/phorepoc/cloud-companion/internal/store"
)

// fakeGW answers with say; no service is asked.
type fakeGW struct {
	mu    sync.Mutex
	room  int
	known bool
	asked []aigw.Question
	say   func(ctx context.Context, q aigw.Question, w func(string)) error
}

func (f *fakeGW) Ask(ctx context.Context, q aigw.Question, on func(string)) (bool, error) {
	f.mu.Lock()
	f.asked = append(f.asked, q)
	say := f.say
	f.mu.Unlock()
	return false, say(ctx, q, on)
}
func (f *fakeGW) Place(m string) aigw.Place {
	return aigw.Place{Service: "Lab", Known: true, Host: strings.TrimPrefix(m, "x/")}
}
func (f *fakeGW) Room(context.Context, string) (int, bool) { return f.room, f.known }
func (f *fakeGW) questions() []aigw.Question {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]aigw.Question(nil), f.asked...)
}

type event struct {
	kind string
	data map[string]any
	may  func(access.List) bool
}

type rig struct {
	t  *testing.T
	st *store.Store
	gw *fakeGW
	*Engine
	dev    string // a device that may do everything
	evMu   sync.Mutex
	events []event // that dev gets
	all    []event
}

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func echo(_ context.Context, q aigw.Question, w func(string)) error {
	w("You said: ")
	w(q.Messages[len(q.Messages)-1].Content)
	return nil
}

func newRig(t *testing.T) *rig {
	r := &rig{t: t, st: store.OpenTest(t), gw: &fakeGW{room: 32000, say: echo}}
	r.dev = r.device(access.Everything())
	r.Engine = New(r.st, r.gw, r.tell, quietLog())
	t.Cleanup(r.Close)
	return r
}

func (r *rig) tell(kind string, data map[string]any, may func(access.List) bool) {
	r.evMu.Lock()
	defer r.evMu.Unlock()
	e := event{kind, data, may}
	if r.all = append(r.all, e); may == nil || may(access.Everything()) {
		r.events = append(r.events, e)
	}
}

func (r *rig) agent(name string) store.Agent {
	r.t.Helper()
	a, err := r.Save(store.Agent{Name: name, Purpose: name + "'s purpose", Model: "x/" + strings.ToLower(name), Compact: true})
	if err != nil {
		r.t.Fatal(err)
	}
	return a
}

func (r *rig) open(a store.Agent) int64 {
	r.t.Helper()
	id, err := r.Open(a.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *rig) send(chat int64, s string) {
	r.t.Helper()
	if err := r.Send(chat, s, Origin{Via: "Laptop", Dev: r.dev}); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) chat(id int64) (Chat, []store.AgentMsg) {
	r.t.Helper()
	p, err := r.Chat(r.dev, id, 0, 100)
	if err != nil {
		r.t.Fatal(err)
	}
	return p.Chat, p.Messages
}

func (r *rig) until(what string, ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			r.t.Fatal("it never came to: " + what)
		}
	}
}

// quiet waits until nothing goes on in a conversation, and returns its messages in short.
func (r *rig) quiet(chat int64) string {
	r.t.Helper()
	r.until("quiet", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.runs[chat] == nil })
	_, ms := r.chat(chat)
	var l []string
	for _, m := range ms {
		who := m.Role
		if a, ok := r.st.Agent(m.Sender); ok {
			who = a.Name
		}
		s := who + ": " + m.Body
		if m.State != "" {
			s += " [" + m.State + "]"
		}
		l = append(l, s)
	}
	return strings.Join(l, " | ")
}

// shown is what a client that only follows the events has: every message as the events made it.
func (r *rig) shown() map[string]string {
	r.evMu.Lock()
	defer r.evMu.Unlock()
	out := map[string]string{}
	for _, e := range r.events {
		id := fmt.Sprint(e.data["id"])
		switch e.kind {
		case "message":
			m := e.data["message"].(map[string]any)
			out[fmt.Sprint(m["id"])] = m["body"].(string)
		case "text":
			if utf16Len(out[id]) != e.data["at"].(int) {
				r.t.Errorf("a piece at %v of %q", e.data["at"], out[id])
			}
			out[id] += e.data["text"].(string)
		case "gone":
			delete(out, id)
		}
	}
	return out
}

func TestAnAnswerStreamsAndIsKept(t *testing.T) {
	r := newRig(t)
	c := r.open(r.agent("Ada"))
	r.gw.say = func(_ context.Context, _ aigw.Question, w func(string)) error {
		for _, s := range []string{"Hel", "lo 👋", " there", "\x00"} {
			w(s)
			time.Sleep(tellEvery + 10*time.Millisecond)
		}
		return nil
	}
	r.send(c, "  Hi  ")
	if err := r.Send(c, "again", Origin{}); err != ErrBusy {
		t.Fatal(err)
	}
	if v, ms := r.chat(c); v.State != "writing" || len(ms) != 2 || ms[1].State != store.StateWriting || ms[0].Via != "Laptop" {
		t.Fatalf("%+v %+v", v, ms)
	}
	if s := r.quiet(c); s != "user: Hi | Ada: Hello 👋 there" {
		t.Fatal(s)
	}
	_, ms := r.chat(c)
	if got := r.shown()[fmt.Sprint(ms[1].ID)]; got != "Hello 👋 there" {
		t.Fatalf("a client that follows the events has %q", got)
	}
	if v, _ := r.chat(c); v.State != "" || v.Unread != 1 || v.Last != "Hello 👋 there" || v.Name != "Ada" || v.Where[0] != "ada" {
		t.Fatalf("%+v", v)
	}
	q := r.gw.questions()[0]
	if q.Model != "x/ada" || len(q.Messages) != 2 || !strings.HasPrefix(q.Messages[0].Content, "Ada's purpose") || q.Messages[1].Content != "Hi" {
		t.Fatalf("%+v", q)
	}
	r.Read(r.dev, c)
	r.send(c, "And?")
	r.quiet(c)
	if q := r.gw.questions()[1]; len(q.Messages) != 4 || q.Messages[2] != (aigw.Msg{Role: "assistant", Content: "Hello 👋 there"}) {
		t.Fatalf("%+v", q)
	}
}

// What a service wrote before it paused is told, however short the time since the words before.
func TestWordsBeforeAPauseAreTold(t *testing.T) {
	r := newRig(t)
	goOn := make(chan struct{})
	r.gw.say = func(ctx context.Context, q aigw.Question, w func(string)) error {
		w("One ")
		w("two ")
		w("three")
		<-goOn
		w(" four")
		return nil
	}
	chat := r.open(r.agent("Ada"))
	r.send(chat, "Count")
	_, ms := r.chat(chat)
	r.until("three words told", func() bool { return r.shown()[fmt.Sprint(ms[1].ID)] == "One two three" })
	close(goOn)
	if got := r.quiet(chat); !strings.HasSuffix(got, "Ada: One two three four") {
		t.Fatal(got)
	}
}

func TestStopFailureAndTryAgain(t *testing.T) {
	r := newRig(t)
	c := r.open(r.agent("Ada"))
	r.gw.say = func(ctx context.Context, _ aigw.Question, w func(string)) error {
		w("Half")
		<-ctx.Done()
		return ctx.Err()
	}
	r.send(c, "Hi")
	r.until("half", func() bool { _, ms := r.chat(c); return ms[1].Body == "Half" })
	r.Stop(r.dev, c)
	if s := r.quiet(c); s != "user: Hi | Ada: Half [stopped]" {
		t.Fatal(s)
	}
	r.gw.say = func(context.Context, aigw.Question, func(string)) error {
		return &aigw.AskError{Reason: aigw.Refused, Service: "Lab", Code: 401, Detail: "bad key"}
	}
	_, ms := r.chat(c)
	if err := r.Retry(r.dev, c, ms[1].ID); err != nil {
		t.Fatal(err)
	}
	r.quiet(c)
	_, ms = r.chat(c)
	if len(ms) != 2 || ms[1].State != store.StateFailed || ms[1].Error != "Lab refused its API key. See Services in Settings, AI." {
		t.Fatalf("%+v", ms)
	}
	if len(r.shown()) != 2 {
		t.Fatal("a client still shows the answer that was tried again")
	}
	r.gw.say = echo
	if err := r.Retry(r.dev, c, ms[1].ID); err != nil {
		t.Fatal(err)
	}
	if s := r.quiet(c); s != "user: Hi | Ada: You said: Hi" {
		t.Fatal(s)
	}
	_, ms = r.chat(c)
	if err := r.Retry(r.dev, c, ms[1].ID); err != ErrNothing {
		t.Fatal("a good answer was tried again:", err)
	}
	// stopped before it began
	r.gw.say = func(ctx context.Context, _ aigw.Question, _ func(string)) error { <-ctx.Done(); return ctx.Err() }
	r.send(c, "Once more")
	r.Stop(r.dev, c)
	if s := r.quiet(c); !strings.HasSuffix(s, "user: Once more | Ada:  [stopped]") {
		t.Fatal(s)
	}
}

func TestAFailureAfterwardsIsNotTriedAgain(t *testing.T) {
	r := newRig(t)
	c := r.open(r.agent("Ada"))
	r.gw.say = func(context.Context, aigw.Question, func(string)) error { return nil }
	r.send(c, "One")
	r.quiet(c)
	_, ms := r.chat(c)
	if ms[1].Error != "It gave no answer." {
		t.Fatalf("%+v", ms[1])
	}
	r.gw.say = echo
	r.send(c, "Two")
	r.quiet(c)
	if err := r.Retry(r.dev, c, ms[1].ID); err != ErrNothing {
		t.Fatal(err)
	}
	// the two messages are one to the model: it takes the sides in turn
	if q := r.gw.questions()[1]; len(q.Messages) != 2 || q.Messages[1].Content != "One\n\nTwo" {
		t.Fatalf("%+v", q)
	}
}

func TestLimits(t *testing.T) {
	r := newRig(t)
	c := r.open(r.agent("Ada"))
	for _, s := range []string{"", "  \n", strings.Repeat("ä", MaxText+1), "\xff"} {
		if r.Send(c, s, Origin{}) == nil {
			t.Errorf("%.10q was taken", s)
		}
	}
	r.gw.say = func(ctx context.Context, _ aigw.Question, w func(string)) error {
		for ctx.Err() == nil {
			w(strings.Repeat("ab ", 1000))
		}
		return ctx.Err()
	}
	r.send(c, "Write for ever")
	r.quiet(c)
	if _, ms := r.chat(c); ms[1].State != "" || len(ms[1].Body) > maxAnswer+3000 || !strings.Contains(ms[1].Error, "longest length") {
		t.Fatalf("%d %q %q", len(ms[1].Body), ms[1].State, ms[1].Error)
	}
	r.Whole = 50 * time.Millisecond
	r.gw.say = func(ctx context.Context, _ aigw.Question, w func(string)) error { <-ctx.Done(); return ctx.Err() }
	r.send(c, "Take for ever")
	r.quiet(c)
	if _, ms := r.chat(c); ms[3].State != store.StateFailed || !strings.Contains(ms[3].Error, "took longer") {
		t.Fatalf("%+v", ms[3])
	}
}

func TestOnlySoManyAnswersAtOnce(t *testing.T) {
	r := newRig(t)
	var mu sync.Mutex
	now, most := 0, 0
	r.gw.say = func(_ context.Context, _ aigw.Question, w func(string)) error {
		mu.Lock()
		now++
		most = max(most, now)
		mu.Unlock()
		time.Sleep(40 * time.Millisecond)
		mu.Lock()
		now--
		mu.Unlock()
		w("ok")
		return nil
	}
	var cs []int64
	for i := range 6 {
		cs = append(cs, r.open(r.agent(fmt.Sprintf("A%d", i))))
	}
	for _, c := range cs {
		r.send(c, "go")
	}
	r.until("one that waits", func() bool {
		r.evMu.Lock()
		defer r.evMu.Unlock()
		for _, e := range r.events {
			if e.kind == "chat" && e.data["chat"].(map[string]any)["state"] == "waiting" {
				return true
			}
		}
		return false
	})
	for _, c := range cs {
		if s := r.quiet(c); !strings.HasSuffix(s, ": ok") {
			t.Fatal(s)
		}
	}
	if most != atOnce {
		t.Fatal(most, "at once")
	}
	if len(r.slots) != 0 {
		t.Fatal("a place was not given back")
	}
}

// ---- memory

func TestAnOldConversationIsSummedUp(t *testing.T) {
	r := newRig(t)
	r.gw.room = 4096
	c := r.open(r.agent("Ada"))
	r.gw.say = func(_ context.Context, q aigw.Question, w func(string)) error {
		if q.Messages[0].Content == instruction {
			w("They like tea.")
			return nil
		}
		w(strings.Repeat("word ", 200))
		return nil
	}
	for i := range 12 {
		r.send(c, fmt.Sprintf("Message %d %s", i, strings.Repeat("x", 600)))
		if s := r.quiet(c); strings.Contains(s, "[") {
			t.Fatal(s)
		}
	}
	v, ms := r.chat(c)
	if len(v.Points) != 1 || v.Points[0].Kind != store.PointCompact || len(ms) != 24 {
		t.Fatalf("%+v, %d messages", v.Points, len(ms))
	}
	qs := r.gw.questions()
	last := qs[len(qs)-1]
	if n := size(last.Messages[0].Content, last.Messages[1:]); n > limit(4096)+400 {
		t.Fatal(n, "tokens were given")
	}
	if !strings.Contains(last.Messages[1].Content, "They like tea.") || last.Messages[1].Role != "user" || !strings.HasPrefix(last.Messages[len(last.Messages)-1].Content, "Message 11") {
		t.Fatalf("%+v", last.Messages[1])
	}
	if err := r.Clear(r.dev, c); err != nil {
		t.Fatal(err)
	}
	r.send(c, "What do I like?")
	r.quiet(c)
	qs = r.gw.questions()
	if last := qs[len(qs)-1]; len(last.Messages) != 2 {
		t.Fatalf("it was given more than the question: %+v", last)
	}
	if v, ms := r.chat(c); len(v.Points) != 1 || v.Points[0].Kind != store.PointClear || v.Points[0].Upto != ms[23].ID {
		t.Fatalf("%+v", v.Points)
	}
	for _, p := range r.st.AgentPoints(c) {
		if p.Summary != "" {
			t.Fatal("a summary of what was forgotten is still kept")
		}
	}
}

func TestSummingUpByHandAndWhenItFails(t *testing.T) {
	r := newRig(t)
	a := r.agent("Ada")
	c := r.open(a)
	if err := r.Compact(r.dev, c); err != ErrShort {
		t.Fatal(err)
	}
	r.send(c, "One")
	r.quiet(c)
	r.send(c, "Two")
	r.quiet(c)
	r.gw.say = func(context.Context, aigw.Question, func(string)) error {
		return &aigw.AskError{Reason: aigw.NotReachable, Service: "Lab"}
	}
	r.Compact(r.dev, c)
	if s := r.quiet(c); !strings.HasSuffix(s, "| note: The older messages could not be summed up. Lab could not be reached.") {
		t.Fatal(s)
	}
	r.gw.say = func(_ context.Context, q aigw.Question, w func(string)) error { w("<think>hm</think>Sum"); return nil }
	if err := r.Compact(r.dev, c); err != nil {
		t.Fatal(err)
	}
	if err := r.Send(c, "x", Origin{}); err != ErrBusy && err != nil {
		t.Fatal(err)
	}
	r.quiet(c)
	if p := r.st.AgentPoints(c); len(p) != 1 || p[0].Summary != "Sum" {
		t.Fatalf("%+v", p)
	}
}

func TestNoRoomAndNotToBeSummedUp(t *testing.T) {
	r := newRig(t)
	a := r.agent("Ada")
	a.Compact = false
	if _, err := r.Save(a); err != nil {
		t.Fatal(err)
	}
	c := r.open(a)
	r.gw.room, r.gw.known = 1200, true
	r.gw.say = func(_ context.Context, _ aigw.Question, w func(string)) error {
		w(strings.Repeat("word ", 300))
		return nil
	}
	full := false
	for range 5 {
		r.send(c, strings.Repeat("y", 900))
		if full = strings.HasSuffix(r.quiet(c), "[full]"); full {
			break
		}
	}
	if !full {
		t.Fatal("it was never full")
	}
	r.gw.say = func(_ context.Context, q aigw.Question, w func(string)) error { w("short"); return nil }
	r.Compact(r.dev, c)
	r.quiet(c)
	_, ms := r.chat(c)
	if err := r.Retry(r.dev, c, ms[len(ms)-1].ID); err != nil {
		t.Fatal(err)
	}
	if s := r.quiet(c); !strings.HasSuffix(s, "Ada: short") {
		t.Fatal(s)
	}
}

func TestTheServiceSaysItIsTooLong(t *testing.T) {
	r := newRig(t)
	c := r.open(r.agent("Ada"))
	r.send(c, "One")
	r.quiet(c)
	r.gw.say = func(_ context.Context, q aigw.Question, w func(string)) error {
		if q.Messages[0].Content == instruction {
			w("They said one.")
			return nil
		}
		if len(q.Messages) > 3 && !strings.Contains(q.Messages[1].Content, "They said one.") {
			w("Ha")
			return &aigw.AskError{Reason: aigw.Refused, Service: "Lab", Detail: "context window exceeded"}
		}
		w("Fine")
		return nil
	}
	r.send(c, "Two")
	if s := r.quiet(c); !strings.HasSuffix(s, "user: Two | Ada: Fine") {
		t.Fatal(s)
	}
	_, ms := r.chat(c)
	if got := r.shown()[fmt.Sprint(ms[3].ID)]; got != "Fine" {
		t.Fatal(got)
	}
}

// ---- a restart, and what is deleted

func TestARestartLeavesNothingThatHangs(t *testing.T) {
	r := newRig(t)
	a, b := r.agent("Ada"), r.agent("Bob")
	c := r.open(a)
	g, _ := r.NewGroup("", []string{a.ID, b.ID})
	r.gw.say = func(ctx context.Context, _ aigw.Question, w func(string)) error {
		w("Ha")
		<-ctx.Done()
		return ctx.Err()
	}
	r.send(c, "Hi")
	r.send(g, "Hello")
	r.until("both write", func() bool { return len(r.gw.questions()) == 2 })
	// the server goes away without a word: a second engine finds what the first one left
	e2 := New(r.st, r.gw, func(string, map[string]any, func(access.List) bool) {}, quietLog())
	defer e2.Close()
	for _, id := range []int64{c, g} {
		p, _ := e2.Chat(r.dev, id, 0, 9)
		v, ms := p.Chat, p.Messages
		if m := ms[len(ms)-1]; m.State != store.StateFailed || !strings.Contains(m.Error, "restarted") {
			t.Fatalf("%+v", m)
		}
		if id == g && (v.State != "paused" || len(v.Next) != 1 || v.Next[0] != b.ID) || id == c && v.State != "" {
			t.Fatalf("%+v", v)
		}
	}
}

func TestWhatIsDeletedStaysDeleted(t *testing.T) {
	r := newRig(t)
	a := r.agent("Ada")
	c := r.open(a)
	hold := make(chan struct{})
	r.gw.say = func(_ context.Context, _ aigw.Question, w func(string)) error {
		w("late")
		<-hold
		w(" words")
		return nil
	}
	r.send(c, "Hi")
	r.until("it writes", func() bool { _, ms := r.chat(c); return ms[1].Body != "" })
	if err := r.DeleteChat(r.dev, c); err != nil {
		t.Fatal(err)
	}
	n := len(r.events)
	close(hold)
	r.wg.Wait()
	if len(r.events) != n || len(r.st.AgentMsgsBefore(c, 0, 9)) != 0 {
		t.Fatal("something came after it was deleted")
	}
	c = r.open(a)
	r.send(c, "Hi")
	r.quiet(c)
	if err := r.Delete(a.ID); err != nil {
		t.Fatal(err)
	}
	if len(r.Chats(r.dev)) != 0 || len(r.st.AgentMsgsBefore(c, 0, 9)) != 0 {
		t.Fatal("the conversation outlived its agent")
	}
}

// ---- groups

func (r *rig) group(names ...string) (int64, []store.Agent) {
	r.t.Helper()
	var as []store.Agent
	var ids []string
	for _, n := range names {
		a := r.agent(n)
		as, ids = append(as, a), append(ids, a.ID)
	}
	g, err := r.NewGroup("Plans", ids)
	if err != nil {
		r.t.Fatal(err)
	}
	return g, as
}

// speaks has each agent answer by its model's name.
func (r *rig) speaks(f func(name, last string) string) {
	r.gw.say = func(_ context.Context, q aigw.Question, w func(string)) error {
		w(f(strings.TrimPrefix(q.Model, "x/"), q.Messages[len(q.Messages)-1].Content))
		return nil
	}
}

func TestAGroupAnswersInTurn(t *testing.T) {
	r := newRig(t)
	g, as := r.group("Ada", "Bob", "Cy")
	r.speaks(func(n, last string) string {
		switch n {
		case "ada":
			return "**Ada:** @Cy, what do you think?"
		case "bob":
			return "Nothing to add."
		}
		return "I agree"
	})
	r.send(g, "Hello all")
	if s := r.quiet(g); s != "user: Hello all | Ada: @Cy, what do you think? | Cy: I agree" {
		t.Fatal(s)
	}
	if n := len(r.shown()); n != 3 {
		t.Fatal(n, "messages are shown")
	}
	r.send(g, "@bob only you")
	r.quiet(g)
	qs := r.gw.questions()
	if q := qs[len(qs)-1]; q.Model != "x/bob" || len(qs) != 4 || strings.Contains(q.Messages[0].Content, "You were not asked") {
		t.Fatalf("%+v", q)
	}
	// Ada's words are data for Cy, with who asked
	cy := qs[1]
	if cy.Model != "x/cy" || !strings.Contains(cy.Messages[0].Content, `"Ada" asked you by name`) || !strings.Contains(cy.Messages[1].Content, `"agent":"Ada","text":"@Cy, what do you think?"`) {
		t.Fatalf("%+v", cy)
	}
	if v, _ := r.chat(g); v.Name != "Plans" || len(v.Members) != 3 || len(v.Where) != 3 {
		t.Fatalf("%+v", v)
	}
	// one leaves: what it wrote stays under its name
	r.Delete(as[0].ID)
	if v, ms := r.chat(g); !v.Members[0].Gone || v.Members[0].Name != "Ada" || ms[1].Sender != as[0].ID {
		t.Fatalf("%+v", v)
	}
}

func TestAgentsThatNeverStopWaitForTheOwner(t *testing.T) {
	r := newRig(t)
	g, _ := r.group("Ada", "Bob")
	r.speaks(func(n, _ string) string { return map[string]string{"ada": "@Bob go on", "bob": "@Ada go on"}[n] })
	r.send(g, "@Ada begin")
	r.quiet(g)
	v, ms := r.chat(g)
	if len(ms) != 1+Most || v.State != "paused" || len(v.Next) != 1 {
		t.Fatalf("%d messages, %+v", len(ms), v)
	}
	if err := r.GoOn(r.dev, g); err != nil {
		t.Fatal(err)
	}
	r.quiet(g)
	if _, ms := r.chat(g); len(ms) != 1+2*Most {
		t.Fatal(len(ms))
	}
	r.Stop(r.dev, g)
	if v, _ := r.chat(g); v.State != "" {
		t.Fatal("still waits after stop")
	}
	if err := r.GoOn(r.dev, g); err != ErrNothing {
		t.Fatal(err)
	}
}

func TestWritingIntoAGroupThatSpeaks(t *testing.T) {
	r := newRig(t)
	g, as := r.group("Ada", "Bob")
	hold := make(chan struct{})
	r.gw.say = func(ctx context.Context, q aigw.Question, w func(string)) error {
		select {
		case <-hold:
		case <-ctx.Done():
			return ctx.Err()
		}
		w(strings.TrimPrefix(q.Model, "x/"))
		return nil
	}
	r.send(g, "@Ada one")
	r.send(g, "@Bob two")
	close(hold)
	if s := r.quiet(g); s != "user: @Ada one | Ada: ada | user: @Bob two | Bob: bob" && s != "user: @Ada one | user: @Bob two | Ada: ada | Bob: bob" {
		t.Fatal(s)
	}
	// stop ends the one that writes and those behind it
	hold = make(chan struct{})
	r.send(g, "all of you")
	r.until("one writes", func() bool { return len(r.gw.questions()) == 3 })
	r.Stop(r.dev, g)
	if s := r.quiet(g); !strings.HasSuffix(s, "user: all of you | Ada:  [stopped]") {
		t.Fatal(s)
	}
	// an agent that is taken out while it writes
	r.send(g, "all of you")
	r.until("one writes", func() bool { return len(r.gw.questions()) == 4 })
	if err := r.SetGroup(r.dev, g, nil, []string{as[1].ID}); err != nil {
		t.Fatal(err)
	}
	close(hold)
	if s := r.quiet(g); !strings.HasSuffix(s, "Ada:  [stopped] | Bob: bob") {
		t.Fatal(s)
	}
}

func TestAFailureInAGroupStopsNobodyElse(t *testing.T) {
	r := newRig(t)
	g, _ := r.group("Ada", "Bob")
	bad := true
	r.gw.say = func(_ context.Context, q aigw.Question, w func(string)) error {
		if q.Model == "x/ada" && bad {
			return errors.New("odd")
		}
		w("fine")
		return nil
	}
	r.send(g, "Hello")
	if s := r.quiet(g); s != "user: Hello | Ada:  [failed] | Bob: fine" {
		t.Fatal(s)
	}
	bad = false
	_, ms := r.chat(g)
	if err := r.Retry(r.dev, g, ms[1].ID); err != nil {
		t.Fatal(err)
	}
	if s := r.quiet(g); s != "user: Hello | Bob: fine | Ada: fine" {
		t.Fatal(s)
	}
}

// ---- agents

func TestAgentsAreChecked(t *testing.T) {
	r := newRig(t)
	for _, a := range []store.Agent{{Model: "x/m"}, {Name: "A"}, {Name: strings.Repeat("a", 61), Model: "x/m"}, {Name: "A", Model: "x/m", Purpose: strings.Repeat("a", 4001)}, {ID: "nope", Name: "A", Model: "x/m"}} {
		if _, err := r.Save(a); err == nil {
			t.Errorf("%.30v was taken", a)
		}
	}
	a, b := r.agent("Ada"), r.agent("Ada")
	if a.Slug != "ada" || b.Slug != "ada-2" {
		t.Fatal(a.Slug, b.Slug)
	}
	a.Name = "Grace"
	if a, _ = r.Save(a); a.Slug != "ada" {
		t.Fatal("its address went with the name")
	}
	if len(r.Chats(r.dev)) != 2 {
		t.Fatal("an agent does not stand among the conversations")
	}
	if _, err := r.NewGroup("", nil); err == nil {
		t.Fatal("a group of nobody")
	}
	if _, err := r.NewGroup("", []string{"nope"}); err != ErrNotFound {
		t.Fatal(err)
	}
	g, _ := r.NewGroup("", []string{b.ID, a.ID, b.ID})
	if v, _ := r.chat(g); v.Name != "Ada, Grace" {
		t.Fatal(v.Name)
	}
	r.send(r.open(a), "Where is ΑΘΗΝΑ?")
	r.quiet(r.open(a))
	if got := r.Search(r.dev, "αθηνα"); len(got) != 1 || !strings.Contains(got[r.open(a)], "ΑΘΗΝΑ") {
		t.Fatal(got)
	}
	r.Archive(r.dev, r.open(a), true)
	if v, _ := r.chat(r.open(a)); !v.Archived {
		t.Fatal("not archived")
	}
}

func TestThoughtsAreNotShown(t *testing.T) {
	for in, want := range map[string]string{"<think>a</think>\nHi": "\nHi", "<thi": "", "<think>a": "", "Hi <think>": "Hi <think>", "\n<think>a</think>b": "b"} {
		eq(t, in, unthink(in), want)
	}
}

func TestThePhoneThatAskedGetsTheAnswer(t *testing.T) {
	r := newRig(t)
	c := r.open(r.agent("Ada"))
	got := make(chan string, 1)
	ask := func(s string) string {
		t.Helper()
		if err := r.Send(c, s, Origin{Via: "n9", Login: "n9", Done: func(_, text string) { got <- text }}); err != nil {
			t.Fatal(err)
		}
		return <-got
	}
	eq(t, "answer", ask("Hi"), "You said: Hi")
	r.quiet(c)
	r.gw.say = func(context.Context, aigw.Question, func(string)) error {
		return &aigw.AskError{Reason: aigw.NotReachable, Service: "Lab"}
	}
	eq(t, "no answer", ask("Hi"), "(No answer: Lab could not be reached)")
}
