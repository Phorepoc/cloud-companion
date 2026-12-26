// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package agents

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

var (
	abc   = []string{"a", "b", "c"}
	names = []Named{{"a", "Travel helper"}, {"b", "News"}, {"c", "News editor"}}
)

// run is everybody who speaks until it is quiet or waits; says: whom each names (ok false: it has nothing to add).
func (r *Round) run(says func(string) ([]string, bool)) string {
	var b strings.Builder
	for t := r.Next(); t != nil; t = r.Next() {
		b.WriteString(t.Agent)
		var to []string
		ok := true
		if says != nil {
			to, ok = says(t.Agent)
		}
		r.Spoke(ok, to)
	}
	return b.String()
}

func wrote(named, members []string) *Round {
	r := &Round{}
	r.Wrote(named, members)
	return r
}

func eq(t *testing.T, what string, got, want any) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func pingPong(a string) ([]string, bool) { return map[string][]string{"a": {"b"}, "b": {"a"}}[a], true }

func TestEverybodyIsAskedInTurnOrThoseWhoAreNamed(t *testing.T) {
	eq(t, "all", wrote(nil, abc).run(nil), "abc")
	r := wrote([]string{"c", "a"}, abc)
	eq(t, "named", r.run(nil), "ca")
	eq(t, "kept", r.String(), "")
}

func TestWhoIsNamedByAnAgentIsNext(t *testing.T) {
	first := true
	eq(t, "order", wrote(nil, abc).run(func(a string) ([]string, bool) {
		if a == "a" && first {
			first = false
			return []string{"c", "a"}, true
		}
		return nil, true
	}), "acb")
	r := wrote([]string{"a"}, abc)
	r.Next()
	r.Spoke(true, []string{"b"})
	eq(t, "by", *r.Next(), Turn{"b", "a", false})
	r.Spoke(true, nil)
	if r.Next() != nil || !r.Over() {
		t.Error("it goes on")
	}
}

func TestTwoThatNameEachOtherForEverWaitForTheOwner(t *testing.T) {
	r := wrote([]string{"a"}, abc)
	eq(t, "first", r.run(pingPong), "ababab")
	if !r.Paused() || r.Next() != nil {
		t.Fatal("it does not wait")
	}
	r.GoOn()
	eq(t, "gone on", r.run(pingPong), "ababab")
	k := ReadRound(r.String())
	if !k.Paused() || k.Next() != nil {
		t.Fatal("a round that was kept goes on by itself")
	}
	k.Wrote([]string{"c"}, abc)
	eq(t, "the owner comes first", k.run(pingPong), "cababa")
}

func TestEightWhoHaveMuchToSayAndEightWhoHaveNothing(t *testing.T) {
	eight := strings.Split("12345678", "")
	r := wrote(nil, eight)
	eq(t, "much", r.run(nil), "123456")
	r.GoOn()
	eq(t, "rest", r.run(nil), "78")
	eq(t, "nothing", wrote(nil, eight).run(func(string) ([]string, bool) { return nil, false }), "12345678")
}

func TestWhatTheOwnerWritesMeanwhileComesFirst(t *testing.T) {
	r := wrote([]string{"a"}, abc)
	r.Next()
	r.Wrote([]string{"c"}, abc)
	r.Spoke(true, []string{"b"})
	eq(t, "waiting", r.Waiting(), []Turn{{"c", "", true}, {"b", "a", false}})
	q := wrote(nil, abc)
	q.Next()
	for _, a := range []string{"c", "b", "c"} {
		q.Wrote([]string{a}, abc)
	}
	q.Spoke(true, nil)
	eq(t, "three quickly", q.run(nil), "cb")
	e := wrote(nil, abc)
	e.Next()
	e.Wrote(nil, abc)
	e.Spoke(true, nil)
	eq(t, "to nobody", e.run(nil), "abc")
}

func TestStop(t *testing.T) {
	r := wrote(nil, abc)
	r.Next()
	r.Stop()
	r.Spoke(true, nil)
	if !r.Over() {
		t.Error("not over")
	}
	w := wrote([]string{"a"}, abc)
	w.Next()
	w.Wrote([]string{"b"}, abc)
	w.Stop()
	w.Spoke(true, nil)
	eq(t, "what nobody has seen", w.run(nil), "b")
}

func TestWhoLeavesIsNotAsked(t *testing.T) {
	r := wrote(nil, abc)
	r.Next()
	r.Without("b")
	r.Spoke(false, nil)
	eq(t, "left", r.run(nil), "c")
}

func TestARoundThatWasCut(t *testing.T) {
	r := wrote(nil, abc)
	r.Next()
	k := ReadRound(r.String())
	k.GoOn()
	eq(t, "the others", k.run(nil), "bc")
	if !ReadRound("").Over() || !ReadRound("{").Over() {
		t.Error("nothing is not over")
	}
}

func TestWhomTheOwnerNames(t *testing.T) {
	for in, want := range map[string]string{
		"Travel helper, where to?": "a", "where to, travel HELPER?": "", "where to, @travel HELPER?": "a", "@News editor and @travel helper: go": "ca",
		"News editor": "c", "News?": "b", "any news?": "", "Hi.\nnews: what is new?": "b", "today in the news, rain": "", "newspaper, renews": "", "travel, helper": "",
		"News editor, then News, then News editor": "cb",
	} {
		eq(t, in, strings.Join(Wanted(in, names), ""), want)
	}
	for in, want := range map[string]string{"What should I cook tonight?": "", "What should I make, Cook?": "x", "cook, what now?": "x", "ask @cook": "x"} {
		eq(t, in, strings.Join(Wanted(in, []Named{{"x", "Cook"}}), ""), want)
	}
	eq(t, "umlaut", Wanted("frag @Müller!", []Named{{"x", "MÜLLER"}}), []string{"x"})
	eq(t, "signs", Wanted("C++ help", []Named{{"x", "C++"}}), []string{"x"})
	eq(t, "no name", len(Wanted("hello", []Named{{"x", ""}})), 0)
}

func TestWhomAnAgentSpeaksTo(t *testing.T) {
	for in, want := range map[string]string{
		"I am not sure. @News editor, is that so?": "c", "Sure.\nNews editor: is that so?": "c", "**Travel helper**, look": "a",
		"As News editor said, it rains": "", "News editor is right": "", "mail me@news.example": "", "@News editor @Travel helper": "ca",
	} {
		eq(t, in, strings.Join(Addressed(in, names), ""), want)
	}
}

func TestTwoOfOneName(t *testing.T) {
	n := Names([]Named{{"x", "Home server"}, {"y", "home server"}, {"z", "Home server 2"}, {"w", "Home server"}})
	eq(t, "names", n, []Named{{"x", "Home server"}, {"y", "home server 3"}, {"z", "Home server 2"}, {"w", "Home server 4"}})
	eq(t, "3", Wanted("home server 3, hi", n), []string{"y"})
	eq(t, "2027", Wanted("Home server 2027", n), []string{"x"})
}

func TestNothingToAdd(t *testing.T) {
	for _, s := range []string{"NOTHING TO ADD", " **Nothing to add.**", "", "(I have nothing to add)", "NOTHING_TO_ADD"} {
		eq(t, s, Passes(s), true)
	}
	for _, s := range []string{"Nothing to add but this", "Nothing"} {
		eq(t, s, Passes(s), false)
	}
	for _, s := range []string{"", "N", "NOTHING", "nothing to", "I ha"} {
		eq(t, s, MayPass(s), true)
	}
	for _, s := range []string{"Now", "Nothing to add but"} {
		eq(t, s, MayPass(s), false)
	}
}

func TestItsOwnNameInFrontGoes(t *testing.T) {
	for _, c := range [][3]string{{"Travel helper: Hi", "Travel helper", "Hi"}, {"**travel helper:** Hi", "Travel helper", "Hi"}, {"News: Hi", "Travel helper", "News: Hi"}, {"Travel helper here", "Travel helper", "Travel helper here"}} {
		eq(t, c[0], Clean(c[0], c[1]), c[2])
	}
	if !slices.Equal(Wanted("", names), nil) {
		t.Error("nobody is named in nothing")
	}
}
