// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package news

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/agents"
	"github.com/phorepoc/cloud-companion/internal/aigw"
	"github.com/phorepoc/cloud-companion/internal/feeds"
	"github.com/phorepoc/cloud-companion/internal/store"
)

const good = "- The tram runs to the harbour now [1]\n- The library opens on Sunday as well [2]"

// model stands for the AI service. No service is asked.
type model struct {
	mu    sync.Mutex
	asked []aigw.Question
	say   func(ctx context.Context, w func(string)) error
}

func (m *model) Ask(ctx context.Context, q aigw.Question, w func(string)) (bool, error) {
	m.mu.Lock()
	m.asked = append(m.asked, q)
	say := m.say
	m.mu.Unlock()
	return false, say(ctx, w)
}
func (m *model) Place(string) aigw.Place                  { return aigw.Place{Service: "Lab", Known: true} }
func (m *model) Room(context.Context, string) (int, bool) { return 32000, true }
func (m *model) count() int                               { m.mu.Lock(); defer m.mu.Unlock(); return len(m.asked) }
func (m *model) does(f func(context.Context, func(string)) error) {
	m.mu.Lock()
	m.say = f
	m.mu.Unlock()
}
func (m *model) says(s string) {
	m.does(func(_ context.Context, w func(string)) error { w(s); return nil })
}

type rig struct {
	*testing.T
	*Service
	gw    *model
	e     *agents.Engine
	ada   store.Agent
	dev   string
	posts []feeds.Post
	mu    sync.Mutex
	now   time.Time
	told  int
}

func newRig(t *testing.T) *rig {
	r := &rig{T: t, gw: &model{}, now: time.Date(2026, 12, 26, 5, 0, 0, 0, time.UTC)}
	r.gw.says(good)
	for i := range 4 {
		r.posts = append(r.posts, post(fmt.Sprint("p", i+1), fmt.Sprint("f", i), fmt.Sprint("Story ", i+1), "<p>"+long+"</p>"))
	}
	st := store.OpenTest(t)
	r.dev = r.device(st, access.Everything())
	r.start(st)
	a, err := r.e.Save(store.Agent{Name: "Ada", Model: "x/ada", Compact: true})
	if err != nil {
		t.Fatal(err)
	}
	r.ada = a
	return r
}

func (r *rig) device(st *store.Store, l access.List) string {
	id, _, err := st.NewDevice("Laptop", l)
	if err != nil {
		r.Fatal(err)
	}
	return id
}

// start is the server starting with this database.
func (r *rig) start(st *store.Store) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	r.e = agents.New(st, r.gw, func(string, map[string]any, func(access.List) bool) {}, log)
	r.Cleanup(r.e.Close)
	r.Service = New(st, r.e, func(context.Context) []feeds.Post { return r.posts }, func() { r.mu.Lock(); r.told++; r.mu.Unlock() }, log)
	r.Now = func() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now }
}

func (r *rig) at(s string) {
	r.Helper()
	t, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		r.Fatal(err)
	}
	r.mu.Lock()
	r.now = t
	r.mu.Unlock()
}

func (r *rig) set(hour int, zone string) {
	r.Helper()
	if err := r.Set(Setting{r.ada.ID, &hour, zone}); err != nil {
		r.Fatal(err)
	}
}

// idle waits until nothing goes on.
func (r *rig) idle() {
	r.Helper()
	r.until("idle", func() bool { r.Service.mu.Lock(); defer r.Service.mu.Unlock(); return r.run == nil })
}

func (r *rig) until(what string, ok func() bool) {
	r.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			r.Fatal("it never came to: " + what)
		}
	}
}

// look has it look at the clock, and says how often a model was asked for that.
func (r *rig) look(at string) int {
	r.Helper()
	r.at(at)
	n := r.gw.count()
	r.Look()
	r.idle()
	return r.gw.count() - n
}

func (r *rig) said() []store.AgentMsg {
	r.Helper()
	id, err := r.e.Open(r.ada.ID)
	if err != nil {
		r.Fatal(err)
	}
	p, err := r.e.Chat(r.dev, id, 0, 100)
	if err != nil {
		r.Fatal(err)
	}
	return p.Messages
}

func TestNothingIsAskedBeforeAnAgentIsChosen(t *testing.T) {
	r := newRig(t)
	if n := r.look("2026-12-26 12:00"); n != 0 {
		t.Error("a model was asked")
	}
	if err := r.Make(r.dev, "Laptop"); err != ErrNone {
		t.Error(err)
	}
	if v := r.State(); v.Agent != "" || v.Hour != nil || v.Busy || v.Error != "" || v.Summary != nil {
		t.Errorf("%+v", v)
	}
	h, no := 7, 24
	for _, c := range []struct {
		s    Setting
		want error
	}{{Setting{"nobody", &h, "UTC"}, ErrAgent}, {Setting{r.ada.ID, &no, "UTC"}, ErrHour}, {Setting{r.ada.ID, &h, ""}, ErrHour}, {Setting{r.ada.ID, &h, "Local"}, ErrHour}, {Setting{r.ada.ID, &h, "Moon/Base"}, ErrHour}} {
		if err := r.Set(c.s); err != c.want {
			t.Errorf("%+v: %v", c.s, err)
		}
	}
	if r.State().Agent != "" {
		t.Error("a wrong choice was kept")
	}
}

func TestASummary(t *testing.T) {
	r := newRig(t)
	if err := r.Set(Setting{Agent: r.ada.ID}); err != nil {
		t.Fatal(err)
	}
	if n := r.look("2026-12-26 12:00"); n != 0 {
		t.Error("it is made only when asked")
	}
	if err := r.Make(r.dev, "Laptop"); err != nil {
		t.Fatal(err)
	}
	r.idle()
	v := r.State()
	if v.Busy || v.Error != "" || v.Summary == nil || len(v.Summary.Points) != 2 || v.Summary.Agent != "Ada" || v.Summary.TS != r.Now().Unix() {
		t.Fatalf("%+v", v)
	}
	if p := v.Summary.Points[0]; p.Text != "The tram runs to the harbour now" || p.Stories[0] != (Ref{"p1", "Story 1", "f0"}) {
		t.Errorf("%+v", p)
	}
	ms := r.said()
	if len(ms) != 2 || ms[0].Role != store.RoleUser || ms[0].Via != "Laptop" || !strings.HasPrefix(ms[0].Body, "Below are 4 news stories") || ms[1].Body != good || v.Summary.Chat != ms[0].Chat {
		t.Errorf("%+v", ms)
	}
	if ms[0].Kinds != "feeds" || ms[1].Kinds != "feeds" {
		t.Errorf("they tell of the feeds: %q %q", ms[0].Kinds, ms[1].Kinds)
	}
	if q := r.gw.asked[0]; len(q.Tools) != 0 || q.Run != nil {
		t.Error("it was given tools")
	}
	if r.told != 4 { // the choice; it begins, the agent has it, it is there
		t.Errorf("told %d times", r.told)
	}
	// a device without the feeds sees neither the messages nor the conversation
	l := access.Everything()
	delete(l.Kinds, access.Feeds)
	if c := r.e.Chats(r.device(r.St, l)); len(c) != 0 {
		t.Errorf("%+v", c)
	}
	// it is there after a restart, and its conversation is named only while there is one
	r.start(r.St)
	if w := r.State(); fmt.Sprint(*w.Summary) != fmt.Sprint(*v.Summary) || w.Agent != r.ada.ID {
		t.Errorf("%+v", w)
	}
	r.e.DeleteChat(r.dev, v.Summary.Chat)
	if w := r.State(); w.Summary == nil || w.Summary.Chat != 0 {
		t.Errorf("%+v", w)
	}
}

func TestTheHour(t *testing.T) {
	r := newRig(t)
	r.at("2026-12-26 12:00") // 14:00 in Athens
	r.set(7, "Europe/Athens")
	for _, c := range []struct {
		at   string
		want int
		why  string
	}{
		{"2026-12-26 12:01", 0, "the hour had passed when it was chosen"},
		{"2026-12-26 23:00", 0, "it is tomorrow there, and not seven"},
		{"2026-12-27 04:59", 0, "a minute before"},
		{"2026-12-27 05:00", 1, "seven there"},
		{"2026-12-27 05:01", 0, "a minute later"},
		{"2026-12-27 21:59", 0, "the same day"},
		{"2026-12-28 05:00", 1, "the next day"},
	} {
		if n := r.look(c.at); n != c.want {
			t.Errorf("%s (%s): %d", c.at, c.why, n)
		}
	}
	if ms := r.said(); ms[0].Via != via {
		t.Errorf("%+v", ms[0])
	}
	// another hour on a day that had its summary, or a zone where it is still yesterday
	r.set(9, "Europe/Athens")
	if r.look("2026-12-28 08:00") != 0 {
		t.Error("a second one for a later hour")
	}
	r.set(20, "America/Los_Angeles")
	if r.look("2026-12-29 03:59") != 0 || r.look("2026-12-29 04:30") != 0 {
		t.Error("a second one in another zone")
	}
	// off and on again
	r.Set(Setting{})
	r.set(23, "Europe/Athens")
	if r.look("2026-12-28 21:30") != 0 {
		t.Error("a second one after it was switched off and on")
	}
	if r.look("2026-12-29 21:30") != 1 {
		t.Error("the next day")
	}
}

func TestTheServerWasOff(t *testing.T) {
	r := newRig(t)
	r.set(7, "UTC")
	r.start(r.St)
	if r.look("2026-12-26 19:30") != 1 {
		t.Error("the hour was missed, and the day isn't over")
	}
	r.start(r.St)
	if r.look("2026-12-26 20:00") != 0 {
		t.Error("twice on one day, over a restart")
	}
	r.start(r.St)
	if r.look("2026-12-29 06:00") != 0 {
		t.Error("the days it was off are over")
	}
	// it goes away while the agent writes
	r.gw.does(func(ctx context.Context, w func(string)) error { <-ctx.Done(); return ctx.Err() })
	r.at("2026-12-29 07:00")
	n := r.gw.count()
	r.Look()
	r.until("asked", func() bool { return r.gw.count() == n+1 })
	db := r.St
	if !r.State().Busy {
		t.Error("it is being made")
	}
	r.start(db) // the other one is never heard of again
	if v := r.State(); v.Busy || v.Error != cutShort || v.Summary == nil {
		t.Errorf("%+v", v)
	}
	if r.look("2026-12-29 07:05") != 0 {
		t.Error("made again after the restart")
	}
}

func TestTheAgentIsBusy(t *testing.T) {
	r := newRig(t)
	r.set(23, "UTC")
	free := make(chan struct{})
	r.gw.does(func(ctx context.Context, w func(string)) error { <-free; w(good); return nil })
	chat, _ := r.e.Open(r.ada.ID)
	if err := r.e.Send(chat, "Hello", agents.Origin{Dev: r.dev}); err != nil {
		t.Fatal(err)
	}
	r.until("the answer began", func() bool { return r.gw.count() == 1 })
	if r.look("2026-12-26 23:59") != 0 {
		t.Error("asked in the middle of an answer")
	}
	if v := r.State(); v.Busy || v.Error != "" {
		t.Errorf("%+v", v)
	}
	if err := r.Make(r.dev, "Laptop"); err != nil {
		t.Fatal(err)
	}
	r.idle()
	if v := r.State(); v.Error != "Ada is still writing something else. Try again when that is done." {
		t.Errorf("%+v", v)
	}
	if r.look("2026-12-27 00:01") != 0 {
		t.Error("still busy")
	}
	close(free)
	r.until("the answer ended", func() bool { ms := r.said(); return ms[len(ms)-1].State == "" })
	r.until("the conversation is free", func() bool { return r.look("2026-12-27 00:02") == 1 })
	if r.look("2026-12-27 00:03") != 0 || r.State().Summary == nil {
		t.Error("once")
	}
	if r.look("2026-12-27 23:00") != 1 {
		t.Error("the next day has its own")
	}
}

func TestATryThatFails(t *testing.T) {
	r := newRig(t)
	r.set(7, "UTC")
	r.gw.does(func(context.Context, func(string)) error {
		return &aigw.AskError{Reason: aigw.NotReachable, Service: "Lab"}
	})
	if r.look("2026-12-26 07:00") != 1 || r.State().Error != "Lab could not be reached." {
		t.Errorf("%+v", r.State())
	}
	if r.look("2026-12-26 08:00") != 0 {
		t.Error("tried all day")
	}
	r.gw.says("I would rather not.")
	r.Make(r.dev, "Laptop")
	r.idle()
	if v := r.State(); v.Error != "The answer could not be used. You can read it in your conversation with Ada." || v.Summary != nil {
		t.Errorf("%+v", v)
	}
	// it broke off, with enough said
	r.gw.does(func(_ context.Context, w func(string)) error {
		w(good)
		return &aigw.AskError{Reason: aigw.Broken, Service: "Lab"}
	})
	r.Make(r.dev, "Laptop")
	r.idle()
	if v := r.State(); v.Error != "" || len(v.Summary.Points) != 2 {
		t.Errorf("%+v", v)
	}
	// the last one stays when the next fails
	r.posts = r.posts[:2]
	if r.look("2026-12-27 07:00") != 0 {
		t.Error("asked with nothing to sum up")
	}
	if v := r.State(); v.Error != tooFew || v.Summary == nil {
		t.Errorf("%+v", v)
	}
}

func TestStop(t *testing.T) {
	r := newRig(t)
	r.set(7, "UTC")
	r.gw.does(func(ctx context.Context, w func(string)) error { w(good); <-ctx.Done(); return ctx.Err() })
	r.Make(r.dev, "Laptop")
	r.until("asked", func() bool { return r.gw.count() == 1 })
	if err := r.Make(r.dev, "Laptop"); err != ErrBusy {
		t.Error(err)
	}
	if v := r.State(); !v.Busy || v.Error != "" {
		t.Errorf("%+v", v)
	}
	if err := r.Stop(r.dev); err != nil {
		t.Fatal(err)
	}
	r.idle()
	if v := r.State(); v.Error != stopped || v.Summary != nil {
		t.Errorf("%+v", v)
	}
	if ms := r.said(); ms[1].State != store.StateStopped {
		t.Errorf("%+v", ms[1])
	}
	if err := r.Stop(r.dev); err != nil {
		t.Error(err)
	}

	// before the agent was asked
	n, read := r.gw.count(), make(chan struct{})
	r.Service.Posts = func(context.Context) []feeds.Post { <-read; return r.posts }
	r.Make(r.dev, "Laptop")
	r.Stop(r.dev)
	close(read)
	if v := r.State(); v.Busy || v.Error != stopped {
		t.Errorf("%+v", v)
	}
	r.gw.says(good)
	r.Make(r.dev, "Laptop")
	r.idle()
	if got := r.gw.count() - n; got != 1 {
		t.Errorf("asked %d times", got)
	}
}

func TestALongAnswerIsCut(t *testing.T) {
	r := newRig(t)
	r.Set(Setting{Agent: r.ada.ID})
	r.gw.does(func(ctx context.Context, w func(string)) error {
		w("<think>" + strings.Repeat("hm ", 4000) + "</think>")
		w(good + "\n")
		for ctx.Err() == nil {
			w("and so on, ")
		}
		return ctx.Err()
	})
	r.Make(r.dev, "Laptop")
	r.idle()
	if v := r.State(); v.Error != "" || len(v.Summary.Points) != 2 {
		t.Errorf("%+v", v)
	}
	if n := len(r.said()[1].Body); n < maxAnswer || n > maxAnswer+100 {
		t.Errorf("%d characters", n)
	}
}

func TestTheAgentIsDeleted(t *testing.T) {
	r := newRig(t)
	r.set(7, "UTC")
	r.look("2026-12-26 07:00")
	r.gw.does(func(ctx context.Context, w func(string)) error { <-ctx.Done(); return ctx.Err() })
	r.Make(r.dev, "Laptop")
	r.until("asked", func() bool { return r.gw.count() == 2 })
	if err := r.e.Delete(r.ada.ID); err != nil {
		t.Fatal(err)
	}
	r.AgentGone("another")
	if r.State().Agent == "" {
		t.Error("another agent ended it")
	}
	r.AgentGone(r.ada.ID)
	if v := r.State(); v.Agent != "" || v.Hour != nil || v.Busy || v.Error != "" || v.Summary != nil {
		t.Errorf("%+v", v)
	}
	r.e.Close() // what was going on is over
	r.start(r.St)
	if v := r.State(); v.Agent != "" || v.Error != "" {
		t.Errorf("%+v", v)
	}
	if r.look("2026-12-27 07:00") != 0 {
		t.Error("it goes on")
	}
}

// The device that asked loses its access to the feeds while the agent writes: the answer ends, as every other.
func TestTheDeviceLosesTheFeeds(t *testing.T) {
	r := newRig(t)
	r.Set(Setting{Agent: r.ada.ID})
	var live access.Live
	r.e.Hold = func(dev string, may func(access.List) bool, cut func()) (func(), bool) {
		return live.Start(dev, may, cut), true
	}
	r.gw.does(func(ctx context.Context, w func(string)) error { <-ctx.Done(); return ctx.Err() })
	phone := r.device(r.St, access.Ordinary())
	r.Make(phone, "Phone")
	r.until("asked", func() bool { return r.gw.count() == 1 })
	l := access.Ordinary()
	delete(l.Kinds, access.Feeds)
	r.St.SetAccess(phone, l)
	live.Apply(phone, l)
	r.idle()
	if v := r.State(); v.Error != stopped {
		t.Errorf("%+v", v)
	}
}
