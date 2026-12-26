// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package aigw

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Tools for a model the server itself asks: it calls some, gets what they return, and goes on, until it answers without a call. The
// same for services that speak OpenAI's API and for Anthropic's, whose requests are translated (anthropic.go).

const (
	MaxRounds = 8 // requests for one answer; what the last one still calls is not run
	maxCalls  = 8 // of one request; the others are told to come again
	maxArgs   = 16 << 10
)

// callTime is how long one call may take.
var callTime = 30 * time.Second

// Tool is what a model may call. Schema is the JSON schema of its arguments.
type Tool struct {
	Name, Description string
	Schema            json.RawMessage
}

// Call is one call of a tool; Args is a JSON object.
type Call struct {
	ID, Name string
	Args     json.RawMessage
}

func toolSpecs(ts []Tool) []map[string]any {
	var out []map[string]any
	for _, t := range ts {
		out = append(out, map[string]any{"type": "function", "function": map[string]any{"name": t.Name, "description": t.Description, "parameters": t.Schema}})
	}
	return out
}

// callPart is a call, or a piece of one, as OpenAI's API gives it.
type callPart struct {
	Index    *int   `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name string          `json:"name"`
		Args json.RawMessage `json:"arguments"` // a string; some servers give the object itself
	} `json:"function"`
}

// call puts the pieces of calls together. Some servers give no index, or the same one to all of their calls: an id of its own begins
// a new call in any case.
func (a *answer) call(ps []callPart) {
	for _, p := range ps {
		at := len(a.calls) - 1
		if p.Index != nil && *p.Index >= 0 && *p.Index < len(a.calls) {
			at = *p.Index
		} else if p.Index != nil || p.ID != "" || at < 0 {
			at = len(a.calls)
		}
		if at < len(a.calls) && p.ID != "" && a.calls[at].ID != "" && a.calls[at].ID != p.ID {
			at = len(a.calls)
		}
		if at == len(a.calls) {
			if at >= 4*maxCalls {
				return
			}
			a.calls = append(a.calls, Call{})
		}
		c := &a.calls[at]
		if c.ID == "" {
			c.ID = p.ID
		}
		if c.Name == "" {
			c.Name = p.Function.Name
		}
		var s string
		if json.Unmarshal(p.Function.Args, &s) != nil {
			s = string(p.Function.Args)
		}
		if len(c.Args) <= maxArgs {
			c.Args = append(c.Args, s...)
		}
	}
}

// turn is a message of a conversation with tools in it: Msg, the calls of an answer, or what one returned.
type turn struct {
	Role    string            `json:"role"`
	Content string            `json:"content"`
	Calls   []oaToolCall      `json:"tool_calls,omitempty"`
	CallID  string            `json:"tool_call_id,omitempty"`
	Think   []json.RawMessage `json:"phe_thinking,omitempty"` // taken out of the request by ToAnthropic
}

// work asks with tools.
func (g *Gateway) work(ctx context.Context, q Question, onText func(string)) (bool, error) {
	var ms []turn
	for _, m := range q.Messages {
		ms = append(ms, turn{Role: m.Role, Content: m.Content})
	}
	known := map[string]bool{}
	for _, t := range q.Tools {
		known[t.Name] = true
	}
	said := false // something was written in an earlier round
	for round := 1; ; round++ {
		var text strings.Builder
		r, err := g.once(ctx, q, ms, func(s string) {
			if text.Len() == 0 && said {
				onText("\n\n") // what it wrote before it looked something up stays, apart from what follows
			}
			text.WriteString(s)
			onText(s)
		})
		if err != nil || len(r.calls) == 0 || round == MaxRounds || r.cut {
			return r.cut, err
		}
		said = said || text.Len() > 0
		t := turn{Role: "assistant", Content: text.String(), Think: r.think}
		var results []turn
		for i, c := range r.calls {
			if c.ID == "" {
				c.ID = fmt.Sprintf("call_%d_%d", round, i+1)
			}
			var o oaToolCall
			o.ID, o.Type = c.ID, "function"
			var args map[string]json.RawMessage
			bad := len(c.Args) > maxArgs || len(strings.TrimSpace(string(c.Args))) > 0 && json.Unmarshal(c.Args, &args) != nil
			if bad || len(args) == 0 {
				c.Args = json.RawMessage("{}")
			}
			o.Function.Name, o.Function.Arguments = c.Name, string(c.Args)
			t.Calls = append(t.Calls, o)
			var res string
			switch {
			case !known[c.Name]:
				res = failed("There is no such tool: " + clipped(c.Name, 60))
			case bad:
				res = failed("The arguments are no JSON object, or too long")
			case i >= maxCalls:
				res = failed(fmt.Sprintf("Those were too many calls at once: %d at most. Ask again for this one", maxCalls))
			default:
				res = run(ctx, q, c)
			}
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			results = append(results, turn{Role: "tool", Content: res, CallID: c.ID})
		}
		if round == MaxRounds-1 {
			results[len(results)-1].Content += "\n(No more tools from here on: answer now with what you have.)"
		}
		ms = append(append(ms, t), results...)
	}
}

func failed(why string) string {
	b, _ := json.Marshal(map[string]string{"error": why})
	return string(b)
}

func clipped(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// run is one call, for as long as it may take. One that does not heed its context goes on without anybody waiting for it.
func run(ctx context.Context, q Question, c Call) string {
	ctx, cancel := context.WithTimeout(ctx, callTime)
	defer cancel()
	out := make(chan string, 1)
	go func() { out <- q.Run(ctx, c) }()
	select {
	case s := <-out:
		return s
	case <-ctx.Done():
		return failed("It took too long")
	}
}

var toolsRe = regexp.MustCompile(`(?i)\btools?\b|\bfunctions?\b|tool_choice|function.call`)

// RefusesTools: the service, or the model, cannot take tools. It is asked again without them.
func RefusesTools(err error) bool {
	var e *AskError
	if !errors.As(err, &e) || e.Reason != Refused {
		return false
	}
	switch e.Code {
	case 0, 400, 404, 422, 500, 501:
		return toolsRe.MatchString(e.Detail)
	}
	return false
}
