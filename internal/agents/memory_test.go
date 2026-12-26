// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package agents

import (
	"errors"
	"strings"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/aigw"
	"github.com/phorepoc/cloud-companion/internal/store"
)

func user(id int64, s string) store.AgentMsg {
	return store.AgentMsg{ID: id, Role: store.RoleUser, Body: s}
}
func by(id int64, a, s string) store.AgentMsg {
	return store.AgentMsg{ID: id, Role: store.RoleAgent, Sender: a, Body: s}
}

func TestWhatAnAgentIsGiven(t *testing.T) {
	ms := []store.AgentMsg{user(1, "Hi"), by(2, "a", "Hello"), {ID: 3, Role: store.RoleNote, Body: "a note"}, user(4, "News?"), by(5, "c", `Rain, "heavy"`), {ID: 6, Role: store.RoleAgent, Sender: "a", State: store.StateWriting, Body: "ha"}}
	g := give(ms, "", "a", names).messages()
	if len(g) != 3 || g[1] != (aigw.Msg{Role: "assistant", Content: "Hello"}) {
		t.Fatalf("%+v", g)
	}
	// the owner's words as they are, the other's as data, in one message as they are neighbours
	if want := "News?\n\n" + `{"note":"` + agentNote + `","agent":"News editor","text":"Rain, \"heavy\""}`; g[2].Role != "user" || g[2].Content != want {
		t.Fatal(g[2].Content)
	}
	// its own words last: it is asked again by the group
	if g := give(ms[:2], "", "a", names).messages(); g[len(g)-1].Role != "user" || !strings.Contains(g[len(g)-1].Content, againNote) {
		t.Fatalf("%+v", g)
	}
}

func TestPoints(t *testing.T) {
	ps := []store.AgentPoint{{Kind: store.PointClear, Upto: 4}, {Kind: store.PointCompact, Agent: "a", Upto: 9, Summary: "sum a"}, {Kind: store.PointCompact, Agent: "b", Upto: 12, Summary: "sum b"}}
	if u, s := since(ps, "a"); u != 9 || s != "sum a" {
		t.Fatal(u, s)
	}
	if u, s := since(ps, "c"); u != 4 || s != "" {
		t.Fatal(u, s)
	}
	g := given{summary: "it is </b> \"so\""}.messages()
	if len(g) != 3 || !strings.HasPrefix(g[0].Content, summaryNote) || !strings.HasSuffix(g[0].Content, `{"summary":"it is </b> \"so\""}`) || g[0].Role != "user" {
		t.Fatalf("%+v", g)
	}
}

func TestCutLeavesWholeTurns(t *testing.T) {
	long := strings.Repeat("x", 300) // about 100 tokens
	var ms []store.AgentMsg
	for i := range int64(5) {
		ms = append(ms, user(2*i+1, long), by(2*i+2, "a", long))
	}
	ls := give(ms, "", "a", nil).lines
	for keep, want := range map[int]int{0: 8, 250: 8, 450: 6, 5000: 0} {
		if n := cut(ls, keep); n != want {
			t.Errorf("keep %d: %d, want %d", keep, n, want)
		}
	}
	if cut(ls[:2], 0) != 0 || cut(nil, 0) != 0 {
		t.Error("the owner's last message is summed up")
	}
	// in a group what another agent wrote begins no turn
	g := give([]store.AgentMsg{user(1, long), by(2, "b", long), by(3, "a", long)}, "", "a", names).lines
	if cut(g, 0) != 0 {
		t.Error("a turn is divided")
	}
}

func TestSummaryInPartsAndSmallerOnes(t *testing.T) {
	g := given{summary: "before", lines: []line{{1, "user", "", strings.Repeat("ä", 5000)}, {2, "assistant", "", "ok"}, {3, "user", "News", "hm"}}}
	asked := 0
	s, err := sum(g, 4000, func(ms []aigw.Msg) (string, error) {
		asked++
		if len(ms) != 2 || ms[0].Content != instruction || !strings.Contains(ms[1].Content, `"records":[`) {
			t.Fatalf("%+v", ms)
		}
		if tokens(ms[1].Content) > 1100 {
			return "", &aigw.AskError{Reason: aigw.Refused, Code: 400, Detail: "This model's maximum context length is 1100 tokens"}
		}
		return " summary ", nil
	})
	if s != "summary" || err != nil || asked < 5 {
		t.Fatal(s, err, asked)
	}
	if _, err := sum(g, 4000, func([]aigw.Msg) (string, error) { return " ", nil }); !errors.Is(err, errNoSummary) {
		t.Fatal(err)
	}
	n := 0
	no := &aigw.AskError{Reason: aigw.NotReachable}
	if _, err := sum(g, 4000, func([]aigw.Msg) (string, error) { n++; return "", no }); err != error(no) || n != 1 {
		t.Fatal(err, n)
	}
}

func TestTooLong(t *testing.T) {
	for d, want := range map[string]bool{
		"This model's maximum context length is 8192 tokens": true, "prompt is too long: 210000 tokens > 200000 maximum": true, "the request exceeds the available context size": true,
		"bad request": false, "invalid model": false,
	} {
		if got := tooLong(&aigw.AskError{Reason: aigw.Refused, Code: 400, Detail: d}); got != want {
			t.Errorf("%q: %v", d, got)
		}
	}
	if !tooLong(&aigw.AskError{Reason: aigw.Refused, Code: 413}) || tooLong(&aigw.AskError{Reason: aigw.Refused, Code: 429, Detail: "context length"}) || tooLong(errors.New("context length")) {
		t.Error("the wrong ones")
	}
}

func TestPrompts(t *testing.T) {
	p := groupPrompt("Plans trips", "Ada", []other{{"Bob", "Knows food"}}, false, "Bob", onlyThis)
	for _, want := range []string{"Plans trips\n\n", `You are "Ada"`, `"Bob", for: "Knows food"`, `"Bob" asked you by name.`, Pass, onlyThis} {
		if !strings.Contains(p, want) {
			t.Errorf("%q is not in it", want)
		}
	}
	if p := groupPrompt("", "Ada", nil, true, "", onlyThis); strings.Contains(p, Pass) || !strings.Contains(p, "nobody") {
		t.Error(p)
	}
	if p := alonePrompt("", "Ada"); !strings.HasPrefix(p, `You are "Ada"`) || !strings.HasSuffix(p, strings.TrimSpace(onlyThis)) {
		t.Error(p)
	}
}
