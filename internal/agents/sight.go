// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package agents

import (
	"slices"
	"strings"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/store"
)

// Who sees a conversation. A device needs the AI models in its access list, and may read every kind of the owner's data that the
// conversation holds: what lies in the AI workspace now, with the windows of the newest question, and whatever the messages since the
// agents last forgot may tell of. Each message is kept with the kinds that were there when it was written, so taking a thing out does
// not open what was said about it; Clear does. A device that lacks one of them gets nothing of the conversation, no name and no
// event, only a sentence that says which kinds are missing, and once that it is gone when that came while it was looking.
//
// The list is looked at for each call, for each event, and for each tool an agent uses. An answer belongs to the device that asked,
// and ends when that one's list no longer allows it (hold).

// kinds is a set of kinds in the order of access.Kinds. It is not changed in place.
type kinds []access.Kind

// both is the kinds of all sets.
func both(sets ...kinds) kinds {
	var out kinds
	for _, k := range access.Kinds() {
		if slices.ContainsFunc(sets, func(s kinds) bool { return slices.Contains(s, k) }) {
			out = append(out, k)
		}
	}
	return out
}

// has says whether all kinds of o are in it.
func (s kinds) has(o kinds) bool {
	return !slices.ContainsFunc(o, func(k access.Kind) bool { return !slices.Contains(s, k) })
}

func (s kinds) String() string {
	var l []string
	for _, k := range s {
		l = append(l, string(k))
	}
	return strings.Join(l, ",")
}

// parse reads what String wrote.
func parse(s string) kinds {
	var out kinds
	for k := range strings.SplitSeq(s, ",") {
		if k != "" {
			out = append(out, access.Kind(k))
		}
	}
	return both(out)
}

// kindOf is the kind of a thing in the workspace; a text that came from outside has none.
func kindOf(i store.WorkspaceItem) kinds {
	switch i.Kind {
	case "event":
		return kinds{access.Calendar}
	case "mail":
		return kinds{access.Mail}
	case "file":
		return kinds{access.Files}
	case "post":
		return kinds{access.Feeds}
	case "chat":
		conn, _, _ := strings.Cut(i.Ref, " ")
		return kinds{access.ConnKind(conn)}
	case "text":
		return nil
	}
	return access.Kinds() // it can't be put in
}

// windows of the web desktop that can be put in, and the kind each shows. Settings has none: what it shows no kind covers.
var windowKind = map[string]access.Kind{
	"browse": access.Browser, "mail": access.Mail, "calendar": access.Calendar, "contacts": access.Contacts, "files": access.Files,
	"photos": access.Photos, "feeds": access.Feeds, "music": access.Music, "android": access.Android,
}

// windowKinds is what a window shows on a device with the list l; ok is false for one that can't be put in. The lock is held.
func (e *Engine) windowKinds(id string, l access.List) (ks kinds, ok bool) {
	if id != "chats" {
		k, ok := windowKind[id]
		return kinds{k}, ok
	}
	// Chats shows the text messages with the names of contacts, and the conversations with agents, as far as the device sees them
	for _, k := range []access.Kind{access.SMS, access.Contacts} {
		if l.Allows(access.SMS, access.Read) && l.Allows(k, access.Read) {
			ks = both(ks, kinds{k})
		}
	}
	for _, c := range e.St.AgentConvs() {
		if h := e.holds(c.ID); sees(l, h) {
			ks = both(ks, h)
		}
	}
	return ks, true
}

const (
	thisSpace = "the AI workspace"
	thisChat  = "this conversation"
)

// sees says whether a list opens what holds these kinds.
func sees(l access.List, ks kinds) bool {
	return allowed(l) && l.CheckRead(ks, "") == nil
}

// saidIn is of which kinds the messages tell that the agents still have. The lock is held.
func (e *Engine) saidIn(chat int64) kinds {
	if ks, ok := e.said[chat]; ok {
		return ks
	}
	var after int64
	for _, p := range e.St.AgentPoints(chat) {
		if p.Kind == store.PointClear {
			after = max(after, p.Upto)
		}
	}
	l, err := e.St.AgentKinds(chat, after)
	if err != nil {
		return access.Kinds() // not known now: nobody who lacks one sees it
	}
	ks := parse(strings.Join(l, ","))
	e.said[chat] = ks
	return ks
}

// holds is of which kinds a conversation holds something. The lock is held.
func (e *Engine) holds(chat int64) kinds {
	ks := e.saidIn(chat)
	if e.isSpace(chat) {
		ks = both(ks, e.lies())
	}
	return ks
}

// lies is of which kinds something lies in the workspace. The lock is held.
func (e *Engine) lies() kinds {
	s := &e.space
	if !s.known {
		s.kinds, s.known = nil, true
		for _, i := range e.St.WorkspaceItems() {
			s.kinds = both(s.kinds, kindOf(i))
		}
		if slices.Contains(e.St.WorkspaceApps(), appCalendar) {
			s.kinds = both(s.kinds, kinds{access.Calendar})
		}
	}
	ks := s.kinds
	for _, w := range s.windows {
		ks = both(ks, w.kinds)
	}
	return ks
}

// look says why a device can't see a conversation, nil when it can. No device: a phone login, which only its agent opens, and only
// where nothing of the owner's lies. The lock is held.
func (e *Engine) look(dev string, chat int64) error {
	_, err := e.sight(dev, chat)
	return err
}

func (e *Engine) sight(dev string, chat int64) (access.List, error) {
	if dev == "" {
		if len(e.holds(chat)) > 0 {
			return access.List{}, ErrNotFound
		}
		return access.List{}, nil
	}
	l, err := e.list(dev)
	if err != nil {
		return l, err
	}
	what := thisChat
	if e.isSpace(chat) {
		what = thisSpace
	}
	if no := l.CheckRead(e.holds(chat), what); no != nil {
		return l, no
	}
	return l, nil
}

// list is what a device may do now; it fails when that isn't to use the AI models.
func (e *Engine) list(dev string) (access.List, error) {
	l, err := e.St.Access(dev)
	if err != nil {
		return access.List{}, &access.Refusal{Msg: "Pair this device first."}
	}
	if no := l.Check(access.AI, access.On); no != nil {
		return l, no
	}
	return l, nil
}

// open is a conversation that a device sees. The lock is held.
func (e *Engine) open(dev string, chat int64) (store.AgentConv, error) {
	c, ok := e.St.AgentConv(chat)
	if !ok {
		return c, ErrNotFound
	}
	return c, e.look(dev, chat)
}

// tell gives an event of a conversation to the devices that see it. The lock is held, so events come in the order things happened.
func (e *Engine) tell(chat int64, kind string, data map[string]any) {
	e.Tell(kind, data, e.eyes(chat))
}

// eyes says who sees a conversation as it is now. The devices that did when it was last told of, and don't any more, are told that it
// is gone: their events end with that. The lock is held.
func (e *Engine) eyes(chat int64) func(access.List) bool {
	is := e.holds(chat)
	if was, ok := e.told[chat]; ok && !was.has(is) {
		lost := func(l access.List) bool { return sees(l, was) && !sees(l, is) }
		e.Tell("deleted", map[string]any{"chat": chat}, lost)
	}
	e.told[chat] = is
	return func(l access.List) bool { return sees(l, is) }
}

// write adds messages, each with the kinds that the conversation holds now, and those that one of them brings. The lock is held.
func (e *Engine) write(chat int64, ms ...store.AgentMsg) ([]store.AgentMsg, error) {
	is := e.holds(chat)
	for _, m := range ms {
		is = both(is, parse(m.Kinds))
	}
	for i := range ms {
		ms[i].Kinds = is.String()
	}
	ms, err := e.St.AddAgentMsgs(chat, ms...)
	if err == nil {
		e.said[chat] = is
	}
	return ms, err
}

// grown follows a conversation that came to hold more while an answer is written: what is written from now on may tell of that too,
// and the device that asked has to be one that may read it. The lock is held.
func (e *Engine) grown(chat int64) {
	r := e.runs[chat]
	is := e.holds(chat)
	if r == nil || r.needs.Load() == nil || r.needs.Load().has(is) {
		return
	}
	r.needs.Store(&is)
	if r.msg.ID != 0 {
		if err := e.St.SetAgentKinds(r.msg.ID, is.String()); err == nil {
			r.msg.Kinds, e.said[chat] = is.String(), both(e.saidIn(chat), is)
		} else {
			e.refuse(r, r.asker)
		}
	}
	if r.asker != "" && e.look(r.asker, chat) != nil {
		e.refuse(r, r.asker)
	}
}

// forget drops what is kept of a conversation that is deleted. The lock is held.
func (e *Engine) forget(chat int64) {
	delete(e.said, chat)
	delete(e.told, chat)
}
