// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package agents

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/phorepoc/cloud-companion/internal/store"
)

// Member is an agent of a conversation, as clients get it. A name is what it is called there.
type Member struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Gone bool   `json:"gone,omitempty"`
}

// Point is where the agents' memory begins: a line in the conversation.
type Point struct {
	Kind  string `json:"kind"`            // clear | compact
	Upto  int64  `json:"upto"`            // the last message before it
	Agent string `json:"agent,omitempty"` // of a compact: whose memory
}

// Chat is a conversation as clients get it.
type Chat struct {
	ID       int64    `json:"id"`
	Kind     string   `json:"kind"`
	Name     string   `json:"name"`
	Title    string   `json:"title,omitempty"` // the name the owner gave a group
	Members  []Member `json:"members"`
	Archived bool     `json:"archived,omitempty"`
	Unread   int      `json:"unread"`
	Last     string   `json:"last"`
	LastRole string   `json:"last_role,omitempty"`
	LastFrom string   `json:"last_sender,omitempty"`
	LastTS   int64    `json:"last_ts"`
	State    string   `json:"state,omitempty"`   // writing | waiting | compacting | paused; empty: nothing goes on
	Speaker  string   `json:"speaker,omitempty"` // the agent that writes
	Next     []string `json:"next,omitempty"`    // the agents that have still to speak
	Where    []string `json:"where"`             // where its agents run
	Points   []Point  `json:"points,omitempty"`
	// Workspace: it is the AI workspace's (workspace.go)
	Workspace bool `json:"workspace,omitempty"`
}

// view is a conversation with what goes on in it; models are the agents' (store.AgentModels). The lock is held.
func (e *Engine) view(c store.AgentConv, models map[string]string) Chat {
	v := Chat{ID: c.ID, Kind: c.Kind, Title: c.Title, Archived: c.Archived, Unread: c.Unread, Last: snippet(c.Last), LastRole: c.LastRole, LastFrom: c.LastSender, LastTS: c.LastTS, Members: []Member{}, Where: []string{}, Workspace: e.isSpace(c.ID)}
	if !e.holds(c.ID).has(parse(c.LastKinds)) { // it tells of what the agents forgot: not for everybody who sees the rest
		v.Last, v.LastRole, v.LastFrom = "", "", ""
	}
	round := ReadRound(c.Turns)
	in := present(c)
	var names []string
	for _, m := range c.Members {
		name := m.Name
		for _, n := range in {
			if n.ID == m.Agent && !m.Gone {
				name = n.Name
				names = append(names, name)
			}
		}
		v.Members = append(v.Members, Member{m.Agent, name, m.Gone})
		if model, ok := models[m.Agent]; ok && !m.Gone {
			if w := e.GW.Place(model).String(); w != "" && !slices.Contains(v.Where, w) {
				v.Where = append(v.Where, w)
			}
		}
	}
	if v.Name = c.Title; v.Name == "" {
		v.Name = strings.Join(names, ", ")
	}
	if v.Name == "" {
		v.Name = "Group"
	}
	if r := e.runs[c.ID]; r != nil {
		round = r.round
		v.State, v.Speaker = "writing", r.msg.Sender
		if r.doing != "" {
			v.State = r.doing
		}
	} else if round.Paused() {
		v.State = "paused"
	}
	for _, t := range round.Waiting() {
		v.Next = append(v.Next, t.Agent)
	}
	for _, p := range e.St.AgentPoints(c.ID) {
		v.Points = append(v.Points, Point{p.Kind, p.Upto, p.Agent})
	}
	return v
}

func snippet(s string) string {
	s = strings.Join(strings.Fields(clip(s, 600)), " ")
	if r := []rune(s); len(r) > 140 {
		return string(r[:140]) + "…"
	}
	return s
}

// Chats are all conversations that a device sees, the one with the newest message first. The AI workspace's stands there once something
// was said in it.
func (e *Engine) Chats(dev string) []Chat {
	e.mu.Lock()
	defer e.mu.Unlock()
	out, models := []Chat{}, e.St.AgentModels()
	l, err := e.list(dev)
	if err != nil {
		return out
	}
	for _, c := range e.St.AgentConvs() {
		if !e.hidden(c) && sees(l, e.holds(c.ID)) {
			out = append(out, e.view(c, models))
		}
	}
	return out
}

// Page is a piece of a conversation.
type Page struct {
	Chat     Chat             `json:"chat"`
	Messages []store.AgentMsg `json:"messages"`
	More     bool             `json:"more"`              // there are older messages
	Missing  string           `json:"missing,omitempty"` // why older messages that the agents forgot are left out for this device
}

// Chat is one conversation with its newest messages before an id (0: the newest of all). A message that the agents forgot can tell of
// more than the conversation holds now: a device that may not read all of that doesn't get it.
func (e *Engine) Chat(dev string, id, before int64, limit int) (p Page, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	sc, err := e.open(dev, id)
	if err != nil {
		return p, err
	}
	l, err := e.sight(dev, id)
	if err != nil {
		return p, err
	}
	var missing kinds
	msgs := []store.AgentMsg{}
	for len(msgs) <= limit {
		some := e.St.AgentMsgsBefore(id, before, limit+1)
		for i := len(some) - 1; i >= 0; i-- {
			if ks := parse(some[i].Kinds); sees(l, ks) {
				msgs = append(msgs, some[i])
			} else {
				missing = both(missing, ks)
			}
		}
		if len(some) <= limit {
			break
		}
		before = some[0].ID
	}
	if len(msgs) > limit {
		msgs, p.More = msgs[:limit], true
	}
	slices.Reverse(msgs)
	if no := l.CheckRead(missing, "all older messages"); no != nil && !p.More {
		p.Missing = no.Msg
	}
	if r := e.runs[id]; r != nil { // the one being written is saved now and then only
		for i := range msgs {
			if msgs[i].ID == r.msg.ID {
				msgs[i] = r.msg
			}
		}
	}
	p.Chat, p.Messages = e.view(sc, e.St.AgentModels()), msgs
	return p, nil
}

// Search is which conversations that a device sees have q in a message, and the newest message that has it.
func (e *Engine) Search(dev, q string) map[int64]string {
	out := map[int64]string{}
	if q = strings.ToLower(strings.TrimSpace(q)); q == "" {
		return out
	}
	open := map[int64]bool{}
	e.mu.Lock()
	l, err := e.list(dev)
	if err == nil {
		for _, c := range e.St.AgentConvs() {
			open[c.ID] = !e.hidden(c) && sees(l, e.holds(c.ID))
		}
	}
	e.mu.Unlock()
	e.St.EachAgentMsg(func(chat int64, body, ks string) {
		if open[chat] && out[chat] == "" && strings.Contains(strings.ToLower(body), q) && sees(l, parse(ks)) {
			out[chat] = around(body, q)
		}
	})
	return out
}

func around(s, q string) string {
	s = strings.Join(strings.Fields(s), " ")
	if i := strings.Index(strings.ToLower(s), q); i > 40 && i < len(s) {
		for i -= 40; i > 0 && s[i] != ' '; i-- {
		}
		s = "…" + strings.TrimSpace(s[i:])
	}
	return snippet(s)
}

// tellChat and tellMsg send what clients show. The lock is held, so events come in the order things happened.
func (e *Engine) tellChat(id int64) {
	if e.isSpace(id) {
		e.tellSpace()
	}
	if c, ok := e.St.AgentConv(id); ok && !e.hidden(c) {
		e.tell(id, "chat", asMap(map[string]any{"chat": e.view(c, e.St.AgentModels())}))
	}
}

func (e *Engine) tellMsg(m store.AgentMsg) {
	e.tell(m.Chat, "message", asMap(map[string]any{"chat": m.Chat, "message": m}))
}

func asMap(v any) map[string]any {
	b, _ := json.Marshal(v)
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.UseNumber()
	var m map[string]any
	d.Decode(&m)
	numbers(m)
	return m
}

// numbers makes whole numbers of JSON's: an id must not become a fraction on its way.
func numbers(v any) any {
	switch t := v.(type) {
	case json.Number:
		n, _ := t.Int64()
		return n
	case map[string]any:
		for k := range t {
			t[k] = numbers(t[k])
		}
	case []any:
		for i := range t {
			t[i] = numbers(t[i])
		}
	}
	return v
}
