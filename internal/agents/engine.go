// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package agents is the owner's agents (docs/agents.md): contacts that are a model of one of the connected AI services, with one
// ongoing conversation each, and groups of several. Everything is thought here, on the server: browsers and clients show it.
//
// An agent has its conversation and nothing else; in the AI workspace also what the owner put into it (workspace.go), and tools that
// read it. Everywhere else it is asked without tools, and this package has no way to write to a connection or to a person: an answer goes into the conversation, and to the one phone login that asked for it. What starts one is a call of Send,
// Retry or GoOn, which only requests of paired devices and the phone logins the owner chose lead to (internal/webui, Conn); what arrives on
// a connection never does. Agents answer each other in a group only, and Round ends that.
package agents

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/aigw"
	"github.com/phorepoc/cloud-companion/internal/store"
)

const (
	MaxText    = 16_000 // characters of one message of the owner
	maxAnswer  = 64_000 // characters of an answer
	MaxAgents  = 50
	MaxMembers = 8 // of a group
	maxChats   = 200
	atOnce     = 3    // answers at once; the others wait
	history    = 1000 // messages of a conversation that are read for an answer

	saveEvery = time.Second
	tellEvery = 120 * time.Millisecond
)

// What a caller is told; each is a sentence for the owner.
var (
	ErrNotFound = errors.New("It is not there any more.")
	ErrBusy     = errors.New("An answer is still being written. Wait for it, or stop it.")
	ErrNobody   = errors.New("There is no agent left in this group.")
	ErrNothing  = errors.New("There is nothing to do here.")
	ErrShort    = errors.New("There is nothing older to sum up yet.")
)

// Gateway is what the engine needs of aigw.Gateway.
type Gateway interface {
	Ask(ctx context.Context, q aigw.Question, onText func(string)) (cut bool, err error)
	Place(model string) aigw.Place
	Room(ctx context.Context, model string) (n int, known bool)
}

type Engine struct {
	St *store.Store
	GW Gateway
	// Tell gives an event to the owner's browsers and clients (docs/agents.md): to those whose device's access list may agrees with,
	// all that have the AI models when it is nil. It is called in order and must not wait.
	Tell func(kind string, data map[string]any, may func(access.List) bool)
	Log  *slog.Logger
	// Hold notes what goes on for a device, so that it ends when the device's access list no longer allows it (server.Hold). Nil:
	// nobody's list is looked at.
	Hold func(dev string, may func(access.List) bool, cut func()) (done func(), ok bool)
	// Shelf is where the things in the AI workspace are read from. It is set before the first request.
	Shelf Shelf
	// Whole and Quiet are how long an answer may take in all, and without a word.
	Whole, Quiet time.Duration

	mu    sync.Mutex
	runs  map[int64]*run // by conversation: what is going on in it
	space space
	// by conversation (sight.go): the kinds its messages tell of, as far as the agents have them, and those it held when it was last told of
	said, told map[int64]kinds
	slots      chan struct{}
	ctx        context.Context
	end        context.CancelFunc
	wg         sync.WaitGroup
}

// run is a conversation in which something goes on: answers, one after the other, or its older part being summed up.
type run struct {
	chat   int64
	group  bool
	round  *Round
	first  *store.AgentMsg // the row of the first answer, made with the message it answers
	before func(context.Context)

	msg     store.AgentMsg // the answer being written; ID 0: none
	doing   string         // what the owner sees while nothing is written: "waiting" | "compacting"
	cancel  context.CancelFunc
	dev     string                // the device it goes on for: the last one that asked. Empty: a phone login, which the agent itself allows
	asker   string                // the device it goes on for now, whose list is held
	held    int                   // which hold of a list is the current one
	needs   atomic.Pointer[kinds] // what that device may have to read, besides the AI models
	stopped bool                  // by the owner, or because the device that asked may no longer
	why     string                // why it was stopped, when it was not the owner
	dead    bool                  // the conversation is deleted
	done    func(agent, text string)
	most    int                  // Origin.Most
	last    store.AgentMsg       // the answer that ended last
	over    func(store.AgentMsg) // Origin.Over
	// in the AI workspace: what the answer prepared so far, and what the things said that were read
	buttons []Button
	texts   map[int64]string
}

// New starts the engine. What a server that went away was writing is ended first.
func New(st *store.Store, gw Gateway, tell func(string, map[string]any, func(access.List) bool), log *slog.Logger) *Engine {
	ctx, end := context.WithCancel(context.Background())
	e := &Engine{St: st, GW: gw, Tell: tell, Log: log, Whole: 10 * time.Minute, Quiet: 3 * time.Minute,
		runs: map[int64]*run{}, said: map[int64]kinds{}, told: map[int64]kinds{}, slots: make(chan struct{}, atOnce), ctx: ctx, end: end}
	if cut := st.CutAgentMsgs("The server was restarted before the answer was complete."); len(cut) > 0 {
		log.Info("agents: answers ended by a restart", "count", len(cut))
	}
	e.loadSpace()
	for _, c := range st.AgentConvs() {
		e.told[c.ID] = e.holds(c.ID)
	}
	return e
}

// Close ends every answer that is being written, as stopped.
func (e *Engine) Close() {
	e.end()
	e.wg.Wait()
}

// Address is how the owner's phones write an agent, on the SIP and XMPP fronts.
func Address(slug string) string { return connID + "." + slug }

// ---- agents

func newID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Save keeps a new agent (no ID) or the changes to one, and returns it with its id and address.
func (e *Engine) Save(a store.Agent) (store.Agent, error) {
	a.Name, a.Purpose = strings.Join(strings.Fields(a.Name), " "), strings.TrimSpace(a.Purpose)
	switch {
	case a.Name == "":
		return a, errors.New("Give the agent a name.")
	case utf8.RuneCountInString(a.Name) > 60:
		return a, errors.New("The name is too long: 60 characters at most.")
	case utf8.RuneCountInString(a.Purpose) > 4000:
		return a, errors.New("What it is for is too long: 4,000 characters at most.")
	case a.Model == "":
		return a, errors.New("Choose a model.")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	all := e.St.Agents()
	made := a.ID == ""
	if made {
		if len(all) >= MaxAgents {
			return a, fmt.Errorf("There are %d agents, and no more fit.", MaxAgents)
		}
		a.ID = newID()
	} else if i := slices.IndexFunc(all, func(o store.Agent) bool { return o.ID == a.ID }); i < 0 {
		return a, ErrNotFound
	} else {
		a.Slug, a.Created = all[i].Slug, all[i].Created
	}
	// its address stays when it is renamed: phones have it in their conversations
	if base := store.AgentSlug(a.Name); a.Slug == "" {
		a.Slug = base
		for n := 2; slices.ContainsFunc(all, func(o store.Agent) bool { return o.Slug == a.Slug }); n++ {
			a.Slug = fmt.Sprintf("%s-%d", base, n)
		}
	}
	if err := e.St.SaveAgent(a); err != nil {
		return a, err
	}
	if made {
		if _, err := e.St.AgentConvOf(a.ID); err != nil { // it stands among the conversations at once
			return a, err
		}
	}
	e.Tell("changed", nil, nil)
	got, _ := e.St.Agent(a.ID)
	return got, nil
}

// Delete removes an agent with its conversation, and takes it out of its groups.
func (e *Engine) Delete(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.St.Agent(id); !ok {
		return ErrNotFound
	}
	for _, c := range e.St.AgentConvs() {
		if c.Kind == store.AgentChat && c.Agent == id {
			e.kill(c.ID)
			defer e.Tell("deleted", map[string]any{"chat": c.ID}, e.eyes(c.ID))
			defer e.forget(c.ID)
		} else if slices.ContainsFunc(c.Members, func(m store.AgentMember) bool { return m.Agent == id }) {
			e.leaves(c, id)
			defer e.tellChat(c.ID)
		}
	}
	err := e.St.DeleteAgent(id)
	if err == nil && e.space.on && len(e.St.Agents()) == 0 { // nobody is left who could work in it
		err = e.closeSpace()
	}
	e.Tell("changed", nil, nil)
	return err
}

// kill ends what goes on in a conversation that is deleted: nothing of it is told or kept any more.
func (e *Engine) kill(chat int64) {
	if r := e.runs[chat]; r != nil {
		r.dead = true
		r.halt()
		delete(e.runs, chat)
	}
}

func (r *run) halt() {
	if r.cancel != nil {
		r.cancel()
	}
}

func (e *Engine) leaves(c store.AgentConv, agent string) {
	if r := e.runs[c.ID]; r != nil {
		r.round.Without(agent)
		if r.msg.ID != 0 && r.msg.Sender == agent {
			r.stopped = true
			r.halt()
		}
		return
	}
	r := ReadRound(c.Turns)
	r.Without(agent)
	e.St.SetAgentTurns(c.ID, r.String())
}

// ---- conversations

// Open returns the conversation with an agent, for whoever may write to it.
func (e *Engine) Open(agent string) (int64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.St.Agent(agent); !ok {
		return 0, ErrNotFound
	}
	id, err := e.St.AgentConvOf(agent)
	if err == nil {
		e.tellChat(id)
	}
	return id, err
}

func (e *Engine) members(l []string) ([]string, error) {
	var out []string
	for _, m := range l {
		if _, ok := e.St.Agent(m); !ok {
			return nil, ErrNotFound
		}
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("Choose at least one agent.")
	}
	if len(out) > MaxMembers {
		return nil, fmt.Errorf("A group has %d agents at most.", MaxMembers)
	}
	return out, nil
}

func groupTitle(s string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > 60 {
		return "", errors.New("The name is too long: 60 characters at most.")
	}
	return s, nil
}

// NewGroup makes a group of agents.
func (e *Engine) NewGroup(title string, members []string) (int64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	title, err := groupTitle(title)
	if err != nil {
		return 0, err
	}
	if members, err = e.members(members); err != nil {
		return 0, err
	}
	if len(e.St.AgentConvs()) >= maxChats {
		return 0, errors.New("There are too many conversations. Delete one first.")
	}
	id, err := e.St.NewAgentConv(store.GroupChat, "", title, members)
	if err == nil {
		e.tellChat(id)
	}
	return id, err
}

// SetGroup changes a group's name and its agents; nil leaves them. What it does, as everything below, it does for a device that sees
// the conversation.
func (e *Engine) SetGroup(dev string, chat int64, title *string, members []string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.open(dev, chat)
	if err != nil {
		return err
	}
	if c.Kind != store.GroupChat {
		return ErrNotFound
	}
	if title != nil {
		t, err := groupTitle(*title)
		if err != nil {
			return err
		}
		if e.isSpace(chat) && t != c.Title {
			return errors.New("The AI workspace keeps its name.")
		}
		if err := e.St.SetAgentConvTitle(chat, t); err != nil {
			return err
		}
	}
	if members != nil {
		l, err := e.members(members)
		if err != nil {
			return err
		}
		if err := e.St.SetAgentMembers(chat, l); err != nil {
			return err
		}
		for _, m := range c.Members {
			if !m.Gone && !slices.Contains(l, m.Agent) {
				e.leaves(c, m.Agent)
			}
		}
	}
	e.tellChat(chat)
	return nil
}

func (e *Engine) DeleteChat(dev string, chat int64) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, err := e.open(dev, chat); err != nil {
		return err
	}
	who := e.eyes(chat)
	e.kill(chat)
	space := e.isSpace(chat)
	if space { // it goes with what is in it; the next use begins a new one
		if err := e.emptySpace(); err != nil {
			return err
		}
	}
	err := e.St.DeleteAgentConv(chat)
	e.forget(chat)
	e.Tell("deleted", map[string]any{"chat": chat}, who)
	if space {
		e.tellSpace()
	}
	return err
}

func (e *Engine) Archive(dev string, chat int64, on bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, err := e.open(dev, chat); err != nil {
		return err
	}
	err := e.St.ArchiveAgentConv(chat, on)
	e.tellChat(chat)
	return err
}

func (e *Engine) Read(dev string, chat int64) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, err := e.open(dev, chat); err != nil {
		return err
	}
	was, err := e.St.ReadAgentConv(chat)
	if was {
		e.tellChat(chat)
	}
	return err
}

// Clear makes the agents forget what was said so far. The messages stay, for the devices that may read all they tell of.
func (e *Engine) Clear(dev string, chat int64) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, err := e.open(dev, chat); err != nil {
		return err
	}
	if e.runs[chat] != nil {
		return ErrBusy
	}
	l := e.St.AgentMsgsBefore(chat, 0, 1)
	if len(l) == 0 {
		return ErrNothing
	}
	if err := e.St.AddAgentPoint(store.AgentPoint{Chat: chat, Kind: store.PointClear, Upto: l[0].ID}); err != nil {
		return err
	}
	e.St.SetAgentTurns(chat, "")
	delete(e.said, chat)
	if e.isSpace(chat) { // they came with a question that is forgotten
		e.space.windows = nil
	}
	e.tellChat(chat)
	return nil
}

// ---- what goes on

// Origin is where a message of the owner's was written: a device, or a phone login with what is done with the answer.
type Origin struct {
	Via   string // its name
	Dev   string // a device's id
	Login string
	Done  func(agent, text string) // it is called under the engine's lock: it must not wait, nor call the engine
	// Server: this server asks by itself, as the owner had set it up (internal/news); no device's list is looked at
	Server bool
	// Tells is of which kinds of the owner's data the text tells (sight.go)
	Tells []access.Kind
	// Most is how many characters the answer has at most, 0: as any other
	Most int
	// Over is called once, without a lock, when all that was asked for is over: with the last answer as it was left, no ID when there is none
	Over func(store.AgentMsg)

	// from AskWorkspace: the windows in it, and the time zone the owner is in
	windows *[]Window
	zone    *time.Location
}

// Send takes a message of the owner's and has it answered.
func (e *Engine) Send(chat int64, text string, o Origin) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.sendTo(chat, text, o)
}

func (e *Engine) sendTo(chat int64, text string, o Origin) error {
	text = strings.TrimSpace(noNUL(text))
	if text == "" {
		return errors.New("Write something first.")
	}
	if !utf8.ValidString(text) {
		return errors.New("The message is not text.")
	}
	if n := utf8.RuneCountInString(text); n > MaxText {
		return fmt.Errorf("The message is too long: %d characters, and %d fit.", n, MaxText)
	}
	c, there := e.St.AgentConv(chat)
	if !there {
		return ErrNotFound
	}
	if !o.Server {
		if err := e.look(o.Dev, chat); err != nil {
			return err
		}
	}
	mine := store.AgentMsg{Role: store.RoleUser, Body: text, Via: o.Via, Sender: o.Login, Kinds: kinds(o.Tells).String()}
	r := e.runs[chat]
	if c.Kind == store.AgentChat {
		if r != nil {
			return ErrBusy
		}
		if _, ok := e.St.Agent(c.Agent); !ok {
			return ErrNotFound
		}
		ms, err := e.write(chat, mine, store.AgentMsg{Role: store.RoleAgent, Sender: c.Agent, State: store.StateWriting})
		if err != nil {
			return err
		}
		if !o.Server { // the owner may not have looked
			e.St.ReadAgentConv(chat)
		}
		e.tellMsg(ms[0])
		round := &Round{}
		round.Wrote([]string{c.Agent}, nil)
		e.start(&run{chat: chat, dev: o.Dev, round: round, first: &ms[1], done: o.Done, most: o.Most, over: o.Over})
		return nil
	}
	in := present(c)
	if len(in) == 0 {
		return ErrNobody
	}
	if e.isSpace(chat) {
		e.takes(o)
		e.grown(chat) // the windows came
	}
	ms, err := e.write(chat, mine)
	if err != nil {
		return err
	}
	e.St.ReadAgentConv(chat)
	round := ReadRound(c.Turns)
	if r != nil {
		round = r.round
		r.dev = o.Dev // what is written now goes on for the one that had asked; the next answers are for this one
	}
	var ids []string
	for _, m := range in {
		ids = append(ids, m.ID)
	}
	named := Wanted(text, in)
	if e.isSpace(chat) {
		if len(in) == 1 { // nobody else could be meant
			named = ids
		}
		e.tellChat(chat) // it may be its first message: the conversation comes before it
	}
	round.Wrote(named, ids)
	e.St.SetAgentTurns(chat, round.String())
	e.tellMsg(ms[0])
	if r == nil {
		e.start(&run{chat: chat, dev: o.Dev, group: true, round: round})
	} else {
		e.tellChat(chat)
	}
	return nil
}

// present are the agents of a group that are in it, and what each is called there.
func present(c store.AgentConv) []Named {
	var l []Named
	for _, m := range c.Members {
		if !m.Gone {
			l = append(l, Named{m.Agent, m.Name})
		}
	}
	return Names(l)
}

// Stop ends what is being written; what is there of it stays.
func (e *Engine) Stop(dev string, chat int64) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.open(dev, chat)
	if err != nil {
		return err
	}
	r := e.runs[chat]
	if r == nil { // a round that waits for the owner: they do not want the rest
		if c.Turns != "" {
			e.St.SetAgentTurns(chat, "")
			e.tellChat(chat)
		}
		return nil
	}
	r.stopped = true
	r.round.Stop()
	r.halt()
	return nil
}

// Retry has a message that failed, or was stopped, written anew.
func (e *Engine) Retry(dev string, chat, msg int64) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.open(dev, chat)
	if err != nil {
		return err
	}
	if e.runs[chat] != nil {
		return ErrBusy
	}
	// only while nothing was written to it since: an answer in the middle of an older conversation would be out of place
	l := e.St.AgentMsgsAfter(chat, msg-1, 50)
	if len(l) == 0 || l[0].ID != msg || l[0].Role != store.RoleAgent || l[0].State == "" || slices.ContainsFunc(l, func(m store.AgentMsg) bool { return m.Role == store.RoleUser }) {
		return ErrNothing
	}
	if list, err := e.sight(dev, chat); err != nil || dev != "" && !sees(list, parse(l[0].Kinds)) {
		return ErrNothing // it is above what the agents forgot, and not shown to this device
	}
	agent := l[0].Sender
	if _, ok := e.St.Agent(agent); !ok || c.Kind == store.GroupChat && !slices.ContainsFunc(present(c), func(n Named) bool { return n.ID == agent }) {
		return ErrNobody
	}
	if err := e.St.DeleteAgentMsg(msg); err != nil {
		return err
	}
	e.tell(chat, "gone", map[string]any{"chat": chat, "id": msg})
	round := ReadRound(c.Turns)
	round.Without(agent)
	round.Wrote([]string{agent}, nil)
	e.start(&run{chat: chat, dev: dev, group: c.Kind == store.GroupChat, round: round})
	return nil
}

// GoOn lets a group go on that waits for the owner.
func (e *Engine) GoOn(dev string, chat int64) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.open(dev, chat)
	if err != nil {
		return err
	}
	if e.runs[chat] != nil {
		return ErrBusy
	}
	round := ReadRound(c.Turns)
	if round.Over() {
		return ErrNothing
	}
	round.GoOn()
	e.start(&run{chat: chat, dev: dev, group: true, round: round})
	return nil
}

// Compact sums the older messages up now, in a group for each agent.
func (e *Engine) Compact(dev string, chat int64) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.open(dev, chat)
	if err != nil {
		return err
	}
	if e.runs[chat] != nil {
		return ErrBusy
	}
	in := present(c)
	in = slices.DeleteFunc(in, func(n Named) bool { return cut(e.given(chat, n.ID, in).lines, 0) == 0 })
	if len(in) == 0 {
		return ErrShort
	}
	round := &Round{}
	if c.Turns != "" { // a group that waits goes on waiting
		round = ReadRound(c.Turns)
	}
	r := &run{chat: chat, dev: dev, group: c.Kind == store.GroupChat, round: round, doing: "compacting"}
	r.before = func(ctx context.Context) {
		for _, n := range in {
			a, ok := e.St.Agent(n.ID)
			if !ok || ctx.Err() != nil {
				continue
			}
			room, _ := e.GW.Room(ctx, a.Model)
			if _, err := e.shorten(ctx, r, a, present(c), 0, room, 0); err != nil && ctx.Err() == nil {
				e.note(r, a, err)
			}
		}
	}
	e.start(r)
	return nil
}

// note tells the owner in the conversation that a summary failed; the conversation goes on without it.
func (e *Engine) note(r *run, a store.Agent, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if r.dead {
		return
	}
	who := ""
	if r.group {
		who = " for " + a.Name
	}
	if ms, err := e.write(r.chat, store.AgentMsg{Role: store.RoleNote, Body: "The older messages could not be summed up" + who + ". " + e.words(err, a)}); err == nil {
		e.tellMsg(ms[0])
	}
}

// start has a run go on in the background. The lock is held.
func (e *Engine) start(r *run) {
	e.runs[r.chat] = r
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.loop(r)
		if r.over != nil {
			r.over(r.last)
		}
	}()
}

// allowed is what a device needs for what an agent does for it.
func allowed(l access.List) bool { return l.Allows(access.AI, access.On) }

// hold ties what a run does next to the list of the device it is for. The lock is held, and the run can be halted.
func (e *Engine) hold(r *run) (done func()) {
	r.held++
	is := e.holds(r.chat)
	r.asker = r.dev
	r.needs.Store(&is)
	if r.dev == "" || e.Hold == nil {
		return func() {}
	}
	dev, n := r.dev, r.held
	done, ok := e.Hold(dev, func(l access.List) bool { return sees(l, *r.needs.Load()) }, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if n == r.held {
			e.refuse(r, dev)
		}
	})
	if !ok {
		e.refuse(r, dev)
	}
	return done
}

// refuse ends what a run does for a device whose list doesn't allow it. The lock is held.
func (e *Engine) refuse(r *run, dev string) {
	r.stopped, r.why = true, "It was stopped: the device that asked has no access to it now."
	if r.dev == dev { // else somebody else asked for the rest
		r.round.Stop()
	}
	r.halt()
}

func (e *Engine) loop(r *run) {
	if r.before != nil {
		e.mu.Lock()
		ctx, cancel := context.WithTimeout(e.ctx, e.Whole)
		if r.cancel = cancel; r.stopped {
			cancel()
		}
		done := e.hold(r)
		e.tellChat(r.chat)
		e.mu.Unlock()
		if e.slot(ctx) {
			r.before(ctx)
			<-e.slots
		}
		done()
		cancel()
	}
	for {
		e.mu.Lock()
		r.doing, r.cancel, r.msg, r.buttons = "", nil, store.AgentMsg{}, nil
		var t *Turn
		c, ok := e.St.AgentConv(r.chat)
		if ok && !r.dead && e.ctx.Err() == nil {
			t = r.round.Next()
		}
		if t == nil {
			if !r.dead {
				delete(e.runs, r.chat)
				if m := r.first; m != nil { // stopped before it began
					m.State = store.StateStopped
					e.St.SetAgentMsg(m.ID, "", m.State, "")
					e.tellMsg(*m)
					r.last = *m
				}
				if r.group && ok {
					e.St.SetAgentTurns(r.chat, r.round.String())
				}
				e.tellChat(r.chat)
			}
			e.mu.Unlock()
			return
		}
		a, ok := e.St.Agent(t.Agent)
		if in := present(c); !ok || r.group && !slices.ContainsFunc(in, func(n Named) bool { return n.ID == a.ID }) {
			r.round.Spoke(false, nil)
			e.mu.Unlock()
			continue
		}
		if r.first != nil {
			r.msg, r.first = *r.first, nil
		} else {
			ms, err := e.write(r.chat, store.AgentMsg{Role: store.RoleAgent, Sender: a.ID, State: store.StateWriting})
			if err != nil {
				r.round.Spoke(false, nil)
				r.round.Stop()
				e.mu.Unlock()
				continue
			}
			r.msg = ms[0]
		}
		ctx, cancel := context.WithTimeout(e.ctx, e.Whole)
		r.cancel, r.stopped, r.why = cancel, false, ""
		done := e.hold(r)
		if r.group {
			e.St.SetAgentTurns(r.chat, r.round.String())
		}
		e.tellMsg(r.msg)
		e.tellChat(r.chat)
		e.mu.Unlock()

		e.answer(ctx, r, c, a, *t)
		done()
		cancel()
	}
}

func (e *Engine) slot(ctx context.Context) bool {
	select {
	case e.slots <- struct{}{}:
		return ctx.Err() == nil || func() bool { <-e.slots; return false }()
	default:
	}
	select {
	case e.slots <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (e *Engine) doing(r *run, what string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if r.doing != what && !r.dead {
		r.doing = what
		e.tellChat(r.chat)
	}
}

// answer has one agent write its answer and keeps what came of it.
func (e *Engine) answer(ctx context.Context, r *run, c store.AgentConv, a store.Agent, t Turn) {
	in := present(c)
	me := a.Name
	by := ""
	var others []other
	for _, n := range in {
		switch n.ID {
		case a.ID:
			me = n.Name
		default:
			o, _ := e.St.Agent(n.ID)
			others = append(others, other{n.Name, o.Purpose})
		}
		if n.ID == t.By {
			by = n.Name
		}
	}
	system := alonePrompt(a.Purpose, me)
	may := false // whether it may say that it has nothing to add
	clean := func(s string) string { return unthink(s) }
	if r.group {
		may = !t.Must
		has := onlyThis
		e.mu.Lock()
		if e.isSpace(r.chat) {
			has = spaceThis
		}
		e.mu.Unlock()
		system = groupPrompt(a.Purpose, me, others, t.Must, by, has)
		clean = func(s string) string { return Clean(unthink(s), me) }
	}
	var hear sync.Mutex // for what follows: words come from the service, and are told by a timer when it pauses
	var raw strings.Builder
	var said, saved time.Time
	var later *time.Timer
	over := false
	sent := "" // what the clients have
	tell := func() {
		text := strings.TrimLeft(clean(raw.String()), " \n\r\t")
		if text == sent || may && MayPass(text) {
			return
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		if r.dead || r.stopped {
			return
		}
		r.msg.Body = text
		if rest, ok := strings.CutPrefix(text, sent); ok {
			e.tell(r.chat, "text", map[string]any{"chat": r.chat, "id": r.msg.ID, "at": utf16Len(sent), "text": rest})
		} else {
			e.tellMsg(r.msg)
		}
		sent = text
		if time.Since(saved) >= saveEvery {
			saved = time.Now()
			e.St.SetAgentMsg(r.msg.ID, text, store.StateWriting, "")
		}
	}
	full := false
	var cutOff bool
	err := ctx.Err()
	if err == nil {
		select {
		case e.slots <- struct{}{}:
		default:
			e.doing(r, "waiting")
			if !e.slot(ctx) {
				err = ctx.Err()
			}
		}
	}
	if err == nil {
		saved = time.Now()
		cutOff, full, err = e.ask(ctx, r, a, in, system, func(s string) {
			hear.Lock()
			defer hear.Unlock()
			raw.WriteString(noNUL(s))
			if wait := tellEvery - time.Since(said); wait <= 0 {
				said = time.Now()
				tell()
			} else if later == nil {
				later = time.AfterFunc(wait, func() {
					hear.Lock()
					defer hear.Unlock()
					if later = nil; !over {
						said = time.Now()
						tell()
					}
				})
			}
		}, func() {
			hear.Lock()
			raw.Reset()
			hear.Unlock()
			e.mu.Lock()
			r.buttons = nil
			e.mu.Unlock()
		}, func() bool {
			return raw.Len() >= maxAnswer && utf8.RuneCountInString(raw.String()) >= maxAnswer ||
				r.most > 0 && raw.Len() >= r.most && utf8.RuneCountInString(clean(raw.String())) >= r.most // what it thought doesn't count
		})
		<-e.slots
		hear.Lock()
		if over = true; later != nil {
			later.Stop()
		}
		hear.Unlock()
	}

	text := strings.TrimSpace(clean(raw.String()))
	e.mu.Lock()
	defer e.mu.Unlock()
	if r.dead {
		return
	}
	m := &r.msg
	m.Body, m.State, m.Error = text, "", ""
	switch {
	case r.stopped || e.ctx.Err() != nil:
		m.State, m.Error = store.StateStopped, r.why
	case full:
		m.State, m.Error = store.StateFull, "This conversation is longer than the agent can take in. Compact sums up the older messages, Clear makes it forget them."
	case errors.Is(err, context.DeadlineExceeded):
		m.State, m.Error = store.StateFailed, fmt.Sprintf("It took longer than %s and was stopped.", spell(e.Whole))
	case err != nil:
		m.State, m.Error = store.StateFailed, e.words(err, a)
	case may && Passes(text) && len(r.buttons) == 0:
		e.St.DeleteAgentMsg(m.ID)
		e.tell(r.chat, "gone", map[string]any{"chat": r.chat, "id": m.ID})
		r.round.Spoke(false, nil)
		return
	case text == "" && len(r.buttons) == 0:
		m.State, m.Error = store.StateFailed, "It gave no answer."
	case cutOff:
		m.Error = "The answer ends here: it reached its longest length."
	}
	if err := e.St.SetAgentMsg(m.ID, m.Body, m.State, m.Error); err != nil {
		e.Log.Warn("agents: an answer was not kept", "chat", r.chat, "err", err)
	}
	if m.State == "" && len(r.buttons) > 0 { // what an answer prepared that failed, or was stopped, is not offered
		b, _ := json.Marshal(r.buttons)
		if err := e.St.SetAgentButtons(m.ID, b); err == nil {
			m.Buttons = b
		}
	}
	e.tellMsg(*m)
	r.last = *m
	var named []string
	if r.group && m.State == "" {
		named = Addressed(text, in)
	}
	r.round.Spoke(m.State == "", named)
	if r.done != nil {
		if m.State != "" {
			text = "(No answer: " + strings.TrimSuffix(cmpOr(m.Error, "it was stopped"), ".") + ")"
		}
		r.done(a.ID, text)
		r.done = nil
	}
}

// noNUL: a database may refuse a text with NUL in it.
func noNUL(s string) string { return strings.ReplaceAll(s, "\x00", "") }

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func spell(d time.Duration) string {
	if d < 2*time.Minute {
		return fmt.Sprintf("%d seconds", int(d.Seconds()))
	}
	return fmt.Sprintf("%d minutes", int(d.Minutes()))
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if n++; r > 0xffff {
			n++
		}
	}
	return n
}

// unthink is an answer without the thoughts some models write in front of it.
func unthink(s string) string {
	t := strings.TrimLeft(s, " \n\r\t")
	rest, ok := strings.CutPrefix(t, "<think>")
	if !ok {
		if strings.HasPrefix("<think>", t) {
			return "" // it may be the beginning of one
		}
		return s
	}
	_, after, _ := strings.Cut(rest, "</think>")
	return after
}

// given is what an agent gets of a conversation.
func (e *Engine) given(chat int64, agent string, names []Named) given {
	upto, summary := since(e.St.AgentPoints(chat), agent)
	return give(e.St.AgentMsgsAfter(chat, upto, history), summary, agent, names)
}

// ask puts the conversation to the agent's model, with its older part summed up when it is long. again: the answer begins anew;
// enough: it is as long as it may be. full: there is no room, and the older part is not to be summed up.
func (e *Engine) ask(ctx context.Context, r *run, a store.Agent, names []Named, system string, onText func(string), again func(), enough func() bool) (cutOff, full bool, err error) {
	e.doing(r, "")
	room, known := e.GW.Room(ctx, a.Model)
	if room < 1024 {
		room = 1024
	}
	most := room - min(aigw.DefaultMaxTokens, room/6) // what is left for the answer
	g := e.given(r.chat, a.ID, names)
	ms := g.messages()
	n := size(system, ms)
	if n > limit(room) {
		old := cut(g.lines, 0) > 0
		if a.Compact {
			least := limit(room) / 5 // with little that is older, each message would sum up the one before
			if n > most {
				least = 0
			}
			did, err := e.shorten(ctx, r, a, names, limit(room)/4, room, least)
			if ctx.Err() != nil {
				return false, false, ctx.Err()
			}
			if err != nil {
				e.note(r, a, err)
			}
			if did {
				g = e.given(r.chat, a.ID, names)
				ms = g.messages()
			}
		} else if known && n > most && old {
			return false, true, nil
		}
	}
	tools, share := true, 1
	for try := 0; ; try++ {
		sent := ms
		w := e.work(ctx, r, a.Model, (most-size(system, ms))/share, tools)
		if w != nil {
			sent = w.given(ms)
		}
		q := aigw.Question{Model: a.Model, Messages: append([]aigw.Msg{{Role: "system", Content: system}}, sent...), MaxTokens: aigw.DefaultMaxTokens, Quiet: e.Quiet}
		if w != nil && len(w.tools) > 0 {
			q.Tools, q.Run = w.tools, w.call
		}
		if left := room - size(system, sent) - toolTokens(q.Tools); known && left < q.MaxTokens { // some services refuse what could become too long
			q.MaxTokens = max(left, 256)
		}
		long := false
		actx, stop := context.WithCancel(ctx)
		cutOff, err = e.GW.Ask(actx, q, func(s string) {
			if !long {
				if onText(s); enough() {
					long = true
					stop()
				}
			}
		})
		stop()
		if long {
			return true, false, nil
		}
		if len(q.Tools) > 0 && ctx.Err() == nil && aigw.RefusesTools(err) && !tooLong(err) { // asked again without: it gets the things as text
			e.mu.Lock()
			e.space.noTools[a.Model] = true
			e.mu.Unlock()
			again()
			tools = false
			try--
			continue
		}
		if err != nil && w != nil && share == 1 && tooLong(err) { // first with less of what is in the workspace
			again()
			share = 4
			try--
			continue
		}
		if err == nil || try > 0 || !tooLong(err) || cut(g.lines, 0) == 0 {
			return cutOff, false, err
		}
		if !a.Compact {
			return false, true, nil
		}
		again()
		did, serr := e.shorten(ctx, r, a, names, 0, room, 0)
		if !did || serr != nil {
			return false, false, err
		}
		g = e.given(r.chat, a.ID, names)
		ms = g.messages()
	}
}

// shorten sums up what is older than about keep tokens. False when there is less than least of it.
func (e *Engine) shorten(ctx context.Context, r *run, a store.Agent, names []Named, keep, room, least int) (bool, error) {
	g := e.given(r.chat, a.ID, names)
	at := cut(g.lines, keep)
	old := given{g.summary, g.lines[:at]}
	if at == 0 || size("", old.messages()) < least {
		return false, nil
	}
	e.doing(r, "compacting")
	defer e.doing(r, "")
	text, err := sum(old, room, func(ms []aigw.Msg) (string, error) {
		var b strings.Builder
		_, err := e.GW.Ask(ctx, aigw.Question{Model: a.Model, Messages: ms, MaxTokens: 1024, Quiet: e.Quiet}, func(s string) {
			if b.Len() < 8*summaryMax {
				b.WriteString(s)
			}
		})
		return unthink(b.String()), err
	})
	if err != nil {
		return false, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if r.dead || ctx.Err() != nil {
		return false, ctx.Err()
	}
	if err := e.St.AddAgentPoint(store.AgentPoint{Chat: r.chat, Agent: a.ID, Kind: store.PointCompact, Upto: g.lines[at-1].id, Summary: text}); err != nil {
		return false, err
	}
	e.tellChat(r.chat)
	return true, nil
}

// words are why there is no answer, for the owner.
func (e *Engine) words(err error, a store.Agent) string {
	var ae *aigw.AskError
	if !errors.As(err, &ae) {
		if errors.Is(err, errNoSummary) {
			return "The model gave no summary."
		}
		return "Something went wrong here on the server."
	}
	_, model, _ := aigw.Split(a.Model)
	switch ae.Reason {
	case aigw.NotConnected:
		return "The service of its model is not connected, or switched off. Choose another model, or see Services in Settings, AI."
	case aigw.NotReachable:
		return ae.Service + " could not be reached."
	case aigw.Broken:
		return "The connection to " + ae.Service + " broke before the answer was complete."
	case aigw.TooQuiet:
		return fmt.Sprintf("Nothing came from %s for %s.", ae.Service, spell(e.Quiet))
	}
	switch ae.Code {
	case 401, 403:
		return ae.Service + " refused its API key. See Services in Settings, AI."
	case 402, 429:
		return ae.Service + " had too many requests, or there is no credit left."
	case 404:
		return ae.Service + " does not have the model " + model + ". Choose another one for the agent."
	}
	s := ae.Service + " had a problem and gave no answer."
	if ae.Detail != "" {
		s = strings.TrimSuffix(s, ".") + ": " + ae.Detail
	}
	return s
}
