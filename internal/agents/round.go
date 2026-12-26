// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package agents

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Most is how many messages agents write in a group without a word from the owner: agents that never stop naming each other cost no
// more than that.
const Most = 6

// Round is who speaks in a group of the owner and several agents, one after the other. What the owner writes goes to those it names,
// in that order, or else to everybody in turn. An agent that names another gives that one the next turn. After Most messages it waits
// (Paused) until the owner writes or says that it goes on; so does one that was kept and read again. Used under the engine's lock.
type Round struct {
	queue []Turn
	said  int // messages of agents since the owner wrote, or let it go on
	held  bool
	now   *Turn
	fresh bool // the owner wrote while somebody was speaking
}

// Turn is one agent's. By is the agent that wanted it, empty: the owner. Must: the owner named it, so it answers in any case.
type Turn struct {
	Agent string `json:"agent"`
	By    string `json:"by,omitempty"`
	Must  bool   `json:"must,omitempty"`
}

func (r *Round) Waiting() []Turn { return r.queue }
func (r *Round) Paused() bool    { return r.now == nil && len(r.queue) > 0 && (r.held || r.said >= Most) }
func (r *Round) Over() bool      { return r.now == nil && len(r.queue) == 0 }

func once(l []Turn) []Turn {
	seen := map[string]bool{}
	out := []Turn{}
	for _, t := range l {
		if !seen[t.Agent] {
			seen[t.Agent] = true
			out = append(out, t)
		}
	}
	return out
}

// Wrote: the owner wrote to named, or to all members. It comes before all that was still to be said.
func (r *Round) Wrote(named, members []string) {
	var l []Turn
	for _, t := range r.queue {
		if t.Must && t.By == "" {
			l = append(l, t)
		}
	}
	for _, a := range named {
		l = append(l, Turn{Agent: a, Must: true})
	}
	if len(named) == 0 {
		for _, a := range members {
			l = append(l, Turn{Agent: a})
		}
	}
	r.queue = once(append(l, r.queue...))
	r.said, r.held, r.fresh = 0, false, r.now != nil
}

// Next is whose turn it is now; nil: nobody's, or it waits for the owner.
func (r *Round) Next() *Turn {
	if r.held || r.said >= Most || len(r.queue) == 0 {
		return nil
	}
	t := r.queue[0]
	r.queue, r.now = r.queue[1:], &t
	return r.now
}

// Spoke: who had the turn wrote something (message) or not, and named others in it.
func (r *Round) Spoke(message bool, named []string) {
	who := r.now
	if who == nil {
		return
	}
	if message {
		r.said++
	}
	var l []Turn
	for _, n := range named {
		if n != who.Agent {
			l = append(l, Turn{n, who.Agent, slices.ContainsFunc(r.queue, func(t Turn) bool { return t.Agent == n && t.Must })})
		}
	}
	if r.fresh {
		l = append(slices.Clone(r.queue), l...)
	} else {
		l = append(l, r.queue...)
	}
	r.queue, r.now, r.fresh = once(l), nil, false
}

func (r *Round) GoOn() { r.said, r.held = 0, false }

// Stop: the owner stopped it. What they wrote meanwhile, and nobody has seen yet, stays to be answered.
func (r *Round) Stop() {
	if !r.fresh {
		r.queue = nil
		return
	}
	r.queue = slices.DeleteFunc(r.queue, func(t Turn) bool { return t.By != "" })
}

// Without: the agent is not in the group any more.
func (r *Round) Without(agent string) {
	r.queue = slices.DeleteFunc(r.queue, func(t Turn) bool { return t.Agent == agent })
}

type kept struct {
	Said  int    `json:"said"`
	Queue []Turn `json:"queue"`
}

// String is the round to be kept, empty when it is over. Whoever speaks now is not in it: if the server goes away in the middle, what
// they had written stands as failed and can be tried again.
func (r *Round) String() string {
	if len(r.queue) == 0 {
		return ""
	}
	b, _ := json.Marshal(kept{r.said, r.queue})
	return string(b)
}

// ReadRound is a round as it was kept. It does not go on by itself.
func ReadRound(s string) *Round {
	var k kept
	if json.Unmarshal([]byte(s), &k) != nil {
		return &Round{}
	}
	return &Round{queue: once(k.Queue), said: k.Said, held: true}
}

// ---- names

// Named is an agent and what it is called in a group.
type Named struct{ ID, Name string }

// Names are what agents are called where there are several: the second of a name gets a number.
func Names(agents []Named) []Named {
	taken, seen := map[string]bool{}, map[string]bool{}
	for _, a := range agents {
		taken[strings.ToLower(strings.TrimSpace(a.Name))] = true
	}
	out := make([]Named, len(agents))
	for i, a := range agents {
		n := strings.TrimSpace(a.Name)
		if low := strings.ToLower(n); !seen[low] {
			seen[low] = true
		} else {
			for k := 2; ; k++ {
				if c := fmt.Sprintf("%s %d", n, k); !taken[strings.ToLower(c)] {
					taken[strings.ToLower(c)] = true
					n = c
					break
				}
			}
		}
		out[i] = Named{a.ID, n}
	}
	return out
}

type mention struct {
	agent, name string
	from, to    int
}

func wordAt(s string) bool { // s begins with a letter or a digit
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func wordBefore(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// hasFold: s begins with name, large and small letters being one. Returns how many bytes of s it is.
func hasFold(s, name string) (int, bool) {
	n := 0
	for range name {
		if n >= len(s) {
			return 0, false
		}
		_, size := utf8.DecodeRuneInString(s[n:])
		n += size
	}
	return n, n > 0 && strings.EqualFold(s[:n], name)
}

// mentions are where text has one of the names as a whole, the longest that fits.
func mentions(text string, names []Named) []mention {
	by := slices.DeleteFunc(slices.Clone(names), func(n Named) bool { return n.Name == "" })
	sort.SliceStable(by, func(i, j int) bool { return len(by[i].Name) > len(by[j].Name) })
	var out []mention
next:
	for i := 0; i < len(text); {
		if !wordBefore(text[:i]) {
			for _, n := range by {
				if l, ok := hasFold(text[i:], n.Name); ok && !(wordBefore(n.Name) && wordAt(text[i+l:])) {
					out = append(out, mention{n.ID, n.Name, i, i + l})
					i += l
					continue next
				}
			}
		}
		_, size := utf8.DecodeRuneInString(text[i:])
		i += size
	}
	return out
}

func (m mention) at(text string) bool {
	return strings.HasSuffix(text[:m.from], "@") && !wordBefore(text[:max(m.from-1, 0)])
}

// called: a line begins with it, and it is spoken to there: "News editor, …" or "News editor: …".
func (m mention) called(text string) bool {
	line := text[strings.LastIndexByte(text[:m.from], '\n')+1 : m.from]
	rest := strings.TrimLeft(text[m.to:], "*_")
	return strings.Trim(line, " \t\r*_>#-") == "" && (strings.HasPrefix(rest, ",") || strings.HasPrefix(rest, ":"))
}

func who(text string, names []Named, is func(mention) bool) []string {
	var out []string
	for _, m := range mentions(text, names) {
		if is(m) && !slices.Contains(out, m.agent) {
			out = append(out, m.agent)
		}
	}
	return out
}

// Wanted is whom the owner names, in that order: "@news editor" anywhere, "news editor, …" at the beginning of a line, or the name
// anywhere just as it is written. "What should I cook?" is not for the agent "Cook" alone.
func Wanted(text string, names []Named) []string {
	return who(text, names, func(m mention) bool { return m.at(text) || m.called(text) || text[m.from:m.to] == m.name })
}

// Addressed is whom an agent speaks to: "@News editor" anywhere, or "News editor, …" at the beginning of a line. One it only speaks of
// is not asked.
func Addressed(text string, names []Named) []string {
	return who(text, names, func(m mention) bool { return m.at(text) || m.called(text) })
}

// ---- nothing to say

// Pass is what an agent answers that has nothing to say.
const Pass = "NOTHING TO ADD"

var (
	passes     = []string{"nothing to add", "i have nothing to add"}
	notLetters = regexp.MustCompile(`[^\p{L}]+`)
)

func plain(s string) string {
	return strings.TrimSpace(notLetters.ReplaceAllString(strings.ToLower(s), " "))
}

func Passes(text string) bool {
	p := plain(text)
	return p == "" || slices.Contains(passes, p)
}

// MayPass: an answer that begins with text can still become that.
func MayPass(text string) bool {
	p := plain(text)
	return slices.ContainsFunc(passes, func(s string) bool { return strings.HasPrefix(s, p) })
}

// Clean is an answer without its writer's own name in front, which some models put there.
func Clean(text, name string) string {
	t := strings.TrimLeftFunc(text, unicode.IsSpace)
	start := strings.TrimLeft(t, "*_")
	n, ok := hasFold(start, name)
	if !ok {
		return text
	}
	if after, ok := strings.CutPrefix(strings.TrimLeft(start[n:], "*_"), ":"); ok {
		return strings.TrimLeft(after, "*_ \n")
	}
	return text
}
