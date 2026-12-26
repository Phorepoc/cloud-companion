// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package access is what a paired device or a service may do with the owner's data, in one place (docs/access.md): the kinds of
// data and their levels, the list each device has, and the table (table.go) that says what every REST route, frame, operation,
// event and command needs. Whoever serves a request asks here; there are no other checks. What isn't in the table is refused.
package access

import (
	"encoding/json"
	"slices"
	"strings"
)

// Kind is a kind of the owner's data, or something a device can use.
type Kind string

const (
	SMS      Kind = "sms"      // text messages
	Chat     Kind = "chat"     // chats on the connected networks
	Mail     Kind = "mail"     //
	Contacts Kind = "contacts" //
	Calendar Kind = "calendar" //
	Files    Kind = "files"    //
	Feeds    Kind = "feeds"    //
	Photos   Kind = "photos"   // on or off: there is nothing to change in them here
	Music    Kind = "music"    // on or off: songs are files, changed there
	Browser  Kind = "browser"  // the cloud browser
	Android  Kind = "android"  // Android in the browser
	AI       Kind = "ai"       // the connected AI models
	Devices  Kind = "devices"  // the other devices: see them, send them pages and music, run what they allow
)

// Level is how far a kind is open: Read or Change for data, On for what is only on or off. No level is off.
type Level string

const (
	Off    Level = ""
	Read   Level = "read"
	Change Level = "change"
	On     Level = "on"
)

// info is a kind's levels and its words in a sentence.
type info struct {
	kind   Kind
	levels []Level
	name   string // "text messages", as in "can only read text messages"
}

var kinds = []info{
	{SMS, []Level{Read, Change}, "text messages"},
	{Chat, []Level{Read, Change}, "chats"},
	{Mail, []Level{Read, Change}, "mail"},
	{Contacts, []Level{Read, Change}, "contacts"},
	{Calendar, []Level{Read, Change}, "the calendar"},
	{Files, []Level{Read, Change}, "files"},
	{Feeds, []Level{Read, Change}, "feeds"},
	{Photos, []Level{On}, "photos"},
	{Music, []Level{On}, "music"},
	{Browser, []Level{On}, "the cloud browser"},
	{Android, []Level{On}, "Android"},
	{AI, []Level{On}, "AI models"},
	{Devices, []Level{On}, "other devices"},
}

// Kinds lists every kind, in the order the clients show them.
func Kinds() []Kind {
	out := make([]Kind, len(kinds))
	for i, k := range kinds {
		out[i] = k.kind
	}
	return out
}

// Levels are the levels a kind can be set to, besides off; none for a kind that doesn't exist.
func (k Kind) Levels() []Level {
	for _, i := range kinds {
		if i.kind == k {
			return i.levels
		}
	}
	return nil
}

func (k Kind) name() string {
	for _, i := range kinds {
		if i.kind == k {
			return i.name
		}
	}
	return string(k)
}

func (l Level) rank() int {
	switch l {
	case Read:
		return 1
	case Change, On:
		return 2
	}
	return 0
}

// List is what one device, or one phone login, may do. The zero List allows nothing.
type List struct {
	Manage bool           // Settings: devices, features, connections and the rest of the server
	Kinds  map[Kind]Level // a kind that is not here is off
}

// Allows says whether the list opens a kind at least this far.
func (l List) Allows(k Kind, need Level) bool {
	return need.rank() > 0 && l.Kinds[k].rank() >= need.rank()
}

// Everything is the list of a device that manages Cloud Companion, as a sign-in with a passkey or a password gives.
func Everything() List {
	l := List{Manage: true, Kinds: map[Kind]Level{}}
	for _, i := range kinds {
		l.Kinds[i.kind] = i.levels[len(i.levels)-1]
	}
	return l
}

// Ordinary is the list of a device paired without another one: everything a phone syncs, text messages to read, and neither
// Android, nor the other devices, nor the server.
func Ordinary() List {
	l := Everything()
	l.Manage = false
	l.Kinds[SMS] = Read
	delete(l.Kinds, Android)
	delete(l.Kinds, Devices)
	return l
}

// LoginKinds are the kinds a phone login (SIP, XMPP and WebDAV) can reach.
var LoginKinds = []Kind{SMS, Chat, Files}

// LoginPrefix goes before a login's name where devices and logins are kept together (Live).
const LoginPrefix = "login:"

// NewLogin is the list of a new phone login: all it can reach.
func NewLogin() List {
	return Everything().only(LoginKinds)
}

func (l List) only(ks []Kind) List {
	out := List{Kinds: map[Kind]Level{}}
	for _, k := range ks {
		if v := l.Kinds[k]; v != Off {
			out.Kinds[k] = v
		}
	}
	return out
}

// Covers says whether a list allows everything another one does.
func (l List) Covers(o List) bool {
	for k, v := range o.Kinds {
		if !l.Allows(k, v) {
			return false
		}
	}
	return l.Manage || !o.Manage
}

// Same says whether two lists allow the same.
func (l List) Same(o List) bool {
	if l.Manage != o.Manage {
		return false
	}
	for _, i := range kinds {
		if l.Kinds[i.kind] != o.Kinds[i.kind] {
			return false
		}
	}
	return true
}

// Map is the list as it goes to a client: a kind that is off is not in it.
func (l List) Map() map[string]string {
	out := map[string]string{}
	for _, i := range kinds {
		if v := l.Kinds[i.kind]; v != Off {
			out[string(i.kind)] = string(v)
		}
	}
	return out
}

// FromMap reads a list a client sent. allowed limits the kinds (nil: all). An unknown kind or level is an error: a list is never
// kept other than it was asked for.
func FromMap(m map[string]string, allowed []Kind) (map[Kind]Level, error) {
	out := map[Kind]Level{}
	for k, v := range m {
		kind := Kind(k)
		ls := kind.Levels()
		if ls == nil || allowed != nil && !slices.Contains(allowed, kind) {
			return nil, &badList{"there is no access for " + clip(k)}
		}
		if v == "" || v == "off" {
			continue
		}
		if !slices.Contains(ls, Level(v)) {
			return nil, &badList{"there is no level " + clip(v) + " for " + kind.name()}
		}
		out[kind] = Level(v)
	}
	return out, nil
}

type badList struct{ msg string }

func (e *badList) Error() string { return e.msg }

func clip(s string) string { return strings.ToValidUTF8(s[:min(len(s), 20)], "") }

// String is the kinds as the database keeps them (Manage has its own column).
func (l List) String() string {
	b, _ := json.Marshal(l.Map()) // a map's keys come out sorted
	return string(b)
}

// Parse reads what String wrote. What it can't read is off.
func Parse(manage bool, s string) List {
	l := List{Manage: manage, Kinds: map[Kind]Level{}}
	var m map[string]string
	if json.Unmarshal([]byte(s), &m) != nil {
		return l
	}
	for k, v := range m {
		if slices.Contains(Kind(k).Levels(), Level(v)) {
			l.Kinds[Kind(k)] = Level(v)
		}
	}
	return l
}

// Refusal says what a device lacks. Every way in answers with its sentence and Code, so that a client can tell it from other
// errors.
type Refusal struct{ Msg string }

// Code marks a refusal, next to its sentence, in every answer that can carry one.
const Code = "access"

func (r *Refusal) Error() string { return r.Msg }

// refuse words what l lacks for k at need. who is "This device" or "This login", where the place its list is set.
func refuse(l List, k Kind, need Level, who, where string) *Refusal {
	what := " has no access to " + k.name()
	switch {
	case need == On && k != Photos && k != Music && k != Devices:
		what = " can't use " + k.name()
	case l.Kinds[k] == Read:
		what = " can only read " + k.name()
	}
	return &Refusal{who + what + ". You can change that in " + where + "."}
}

// Check says why the list doesn't open a kind this far to a device, or nil when it does.
func (l List) Check(k Kind, need Level) *Refusal {
	if l.Allows(k, need) {
		return nil
	}
	return refuse(l, k, need, "This device", "Settings, Devices")
}

// CheckRead is Check for several kinds that lie together: a device sees them all or nothing of it. what is where they are, "the AI
// workspace". The sentence names every kind that is missing.
func (l List) CheckRead(ks []Kind, what string) *Refusal {
	var out []string
	for _, i := range kinds { // in their order
		if slices.Contains(ks, i.kind) && !l.Allows(i.kind, i.levels[0]) {
			out = append(out, i.name)
		}
	}
	if len(out) == 0 {
		return nil
	}
	names := out[len(out)-1]
	if len(out) > 1 {
		names = strings.Join(out[:len(out)-1], ", ") + " and " + names
	}
	return &Refusal{"To see " + what + ", this device also needs access to " + names + ". You can change that in Settings, Devices."}
}

// CheckLogin is Check for a phone login.
func (l List) CheckLogin(k Kind, need Level) *Refusal {
	if l.Allows(k, need) {
		return nil
	}
	return refuse(l, k, need, "This login", "Settings, Connections")
}

// CheckManage says why a device can't manage Cloud Companion, or nil when it can.
func (l List) CheckManage() *Refusal {
	if l.Manage {
		return nil
	}
	return &Refusal{"This device can't manage Cloud Companion. You can change that in Settings, Devices."}
}
