// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package aigw

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func jsonText(v any) string { b, _ := json.Marshal(v); return string(b) }

// tools is a question with one tool, "look", whose calls are kept.
func tools(calls *[]string) Question {
	return Question{Tools: []Tool{{"look", "Looks something up", json.RawMessage(`{"type":"object","properties":{"at":{"type":"string"}}}`)}},
		Run: func(_ context.Context, c Call) string {
			*calls = append(*calls, c.Name+string(c.Args))
			return "seen " + c.ID
		}}
}

func TestToolsWithAnOpenAIService(t *testing.T) {
	var reqs []map[string]any
	g := says(t, Custom, func(w http.ResponseWriter, _ *http.Request, b map[string]any) {
		if reqs = append(reqs, b); len(reqs) == 1 {
			stream(w, `data: {"choices":[{"delta":{"content":"Let me look."}}]}`,
				`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"look","arguments":""}}]}}]}`,
				`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"at\":"}}]}}]}`,
				`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"x\"}"}},{"index":1,"id":"b","function":{"name":"look","arguments":"{}"}}]}}]}`,
				`data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`, "data: [DONE]")
			return
		}
		stream(w, `data: {"choices":[{"delta":{"content":"It is x."},"finish_reason":"stop"}]}`, "data: [DONE]")
	})
	var calls []string
	text, cut, err := ask(g, t.Context(), tools(&calls))
	if text != "Let me look.\n\nIt is x." || cut || err != nil || strings.Join(calls, " ") != `look{"at":"x"} look{}` {
		t.Fatalf("%q %v %v %v", text, cut, err, calls)
	}
	if s := jsonText(reqs[0]["tools"]); !strings.Contains(s, `"name":"look"`) || !strings.Contains(s, `"type":"function"`) {
		t.Fatal(s)
	}
	ms := reqs[1]["messages"].([]any)
	if s := jsonText(ms[2]); len(ms) != 5 || !strings.Contains(s, `"content":"Let me look."`) || !strings.Contains(s, `"arguments":"{\"at\":\"x\"}"`) || strings.Contains(s, "thinking") {
		t.Fatal(len(ms), s)
	}
	if s := jsonText(ms[3:]); s != `[{"content":"seen a","role":"tool","tool_call_id":"a"},{"content":"seen b","role":"tool","tool_call_id":"b"}]` {
		t.Fatal(s)
	}
}

// Servers differ in how they give calls: without an index, the same for all, arguments as an object, in one piece or not streamed.
func TestToolCallsAsServersGiveThem(t *testing.T) {
	for name, first := range map[string][]string{
		"no index":       {`data: {"choices":[{"delta":{"tool_calls":[{"id":"a","function":{"name":"look","arguments":"{\"at\":\"1\"}"}}]}}]}`, `data: {"choices":[{"delta":{"tool_calls":[{"id":"b","function":{"name":"look","arguments":"{\"at\":\"2\"}"}}]}}]}`},
		"one index":      {`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"look","arguments":"{\"at\":\"1\"}"}},{"index":0,"id":"b","function":{"name":"look","arguments":"{\"at\":\"2\"}"}}]}}]}`},
		"objects, no id": {`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"name":"look","arguments":{"at":"1"}}},{"index":1,"function":{"name":"look","arguments":{"at":"2"}}}]}}]}`},
	} {
		n := 0
		g := says(t, Custom, func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
			if n++; n == 1 {
				stream(w, append(first, "data: [DONE]")...)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"choices":[{"message":{"content":"Done"},"finish_reason":"stop"}]}`)
		})
		var calls []string
		if text, _, err := ask(g, t.Context(), tools(&calls)); text != "Done" || err != nil || strings.Join(calls, " ") != `look{"at":"1"} look{"at":"2"}` {
			t.Errorf("%s: %q %v %v", name, text, err, calls)
		}
	}
}

func TestToolsWithAnthropic(t *testing.T) {
	var reqs []map[string]any
	ev := func(s string) string { return "data: " + s + "\n" }
	g := says(t, Anthropic, func(w http.ResponseWriter, _ *http.Request, b map[string]any) {
		if reqs = append(reqs, b); len(reqs) == 1 {
			stream(w, ev(`{"type":"message_start","message":{"id":"m"}}`),
				ev(`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`), ev(`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Hm"}}`),
				ev(`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig=="}}`), ev(`{"type":"content_block_stop","index":0}`),
				ev(`{"type":"content_block_start","index":1,"content_block":{"type":"redacted_thinking","data":"zzz"}}`), ev(`{"type":"content_block_stop","index":1}`),
				ev(`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"tu","name":"look","input":{}}}`), ev(`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"at\":\"x\"}"}}`),
				ev(`{"type":"content_block_stop","index":2}`), ev(`{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`), ev(`{"type":"message_stop"}`))
			return
		}
		stream(w, ev(`{"type":"message_start","message":{"id":"m"}}`), ev(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"It is x."}}`), ev(`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`), ev(`{"type":"message_stop"}`))
	})
	var calls []string
	text, _, err := ask(g, t.Context(), tools(&calls))
	if text != "It is x." || err != nil || strings.Join(calls, " ") != `look{"at":"x"}` {
		t.Fatalf("%q %v %v", text, err, calls)
	}
	if s := jsonText(reqs[0]["tools"]); s != `[{"description":"Looks something up","input_schema":{"properties":{"at":{"type":"string"}},"type":"object"},"name":"look"}]` {
		t.Fatal(s)
	}
	ms := reqs[1]["messages"].([]any)
	if s := jsonText(ms[1]); s != `{"content":[{"signature":"sig==","thinking":"Hm","type":"thinking"},{"data":"zzz","type":"redacted_thinking"},{"id":"tu","input":{"at":"x"},"name":"look","type":"tool_use"}],"role":"assistant"}` {
		t.Fatal(s)
	}
	if s := jsonText(ms[2]); s != `{"content":[{"content":"seen tu","tool_use_id":"tu","type":"tool_result"}],"role":"user"}` {
		t.Fatal(s)
	}
}

// A model that never stops calling is asked MaxRounds times; what the last answer calls is not run.
func TestToolsHaveAnEnd(t *testing.T) {
	n, last := 0, ""
	g := says(t, Custom, func(w http.ResponseWriter, _ *http.Request, b map[string]any) {
		n++
		ms := b["messages"].([]any)
		last = jsonText(ms[len(ms)-1])
		stream(w, fmt.Sprintf(`data: {"choices":[{"delta":{"content":"%d","tool_calls":[{"index":0,"id":"c%d","function":{"name":"look","arguments":"{}"}}]}}]}`, n, n), "data: [DONE]")
	})
	var calls []string
	text, _, err := ask(g, t.Context(), tools(&calls))
	if err != nil || n != MaxRounds || len(calls) != MaxRounds-1 || !strings.HasSuffix(text, "7\n\n8") || !strings.Contains(last, "answer now") {
		t.Fatalf("%d requests, %d calls, %q, %v; %s", n, len(calls), text, err, last)
	}
}

func TestToolCallsThatAreNotRun(t *testing.T) {
	var many []string
	for i := range maxCalls + 1 {
		many = append(many, fmt.Sprintf(`{"index":%d,"id":"m%d","function":{"name":"look","arguments":"{}"}}`, i, i))
	}
	for name, c := range map[string]struct {
		calls, says string
		run         int
	}{
		"unknown":  {`{"index":0,"id":"a","function":{"name":"rm","arguments":"{}"}}`, "There is no such tool: rm", 0},
		"no JSON":  {`{"index":0,"id":"a","function":{"name":"look","arguments":"{\"at\""}}`, "no JSON object", 0},
		"too long": {`{"index":0,"id":"a","function":{"name":"look","arguments":"{\"at\":\"` + strings.Repeat("x", maxArgs) + `\"}"}}`, "too long", 0},
		"too many": {strings.Join(many, ","), "too many calls at once", maxCalls},
	} {
		n, got := 0, ""
		g := says(t, Custom, func(w http.ResponseWriter, _ *http.Request, b map[string]any) {
			if n++; n == 1 {
				stream(w, `data: {"choices":[{"delta":{"tool_calls":[`+c.calls+`]}}]}`, "data: [DONE]")
				return
			}
			got = jsonText(b["messages"])
			stream(w, `data: {"choices":[{"delta":{"content":"Sorry"},"finish_reason":"stop"}]}`)
		})
		var calls []string
		if text, _, err := ask(g, t.Context(), tools(&calls)); text != "Sorry" || err != nil || len(calls) != c.run || !strings.Contains(got, c.says) {
			t.Errorf("%s: %q %v, %d run; %s", name, text, err, len(calls), clipped(got, 400))
		}
	}
}

func TestACallThatTakesTooLong(t *testing.T) {
	was := callTime
	callTime = 20 * time.Millisecond
	defer func() { callTime = was }()
	n, got := 0, ""
	g := says(t, Custom, func(w http.ResponseWriter, _ *http.Request, b map[string]any) {
		if n++; n == 1 {
			stream(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"look","arguments":"{}"}}]}}]}`, "data: [DONE]")
			return
		}
		got = jsonText(b["messages"])
		stream(w, `data: {"choices":[{"delta":{"content":"Well"},"finish_reason":"stop"}]}`)
	})
	block := make(chan struct{})
	defer close(block)
	q := tools(new([]string))
	q.Run = func(context.Context, Call) string { <-block; return "late" }
	if text, _, err := ask(g, t.Context(), q); text != "Well" || err != nil || !strings.Contains(got, "It took too long") {
		t.Fatal(text, err, got)
	}
}

func TestRefusesTools(t *testing.T) {
	for detail, want := range map[string]bool{
		"registry.ollama.ai/library/gemma does not support tools": true, "No endpoints found that support tool use": true, "Unrecognized request argument supplied: functions": true,
		"model not found": false, "maximum context length is 4096 tokens": false,
	} {
		g := says(t, Custom, func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
			w.WriteHeader(400)
			io.WriteString(w, jsonText(map[string]any{"error": map[string]any{"message": detail}}))
		})
		if _, _, err := ask(g, t.Context(), tools(new([]string))); RefusesTools(err) != want {
			t.Errorf("%s: %v", detail, err)
		}
	}
	if RefusesTools(&AskError{Reason: Refused, Code: 401, Detail: "tools"}) || RefusesTools(&AskError{Reason: NotReachable, Detail: "tools"}) {
		t.Error("a refused key is no refused tool")
	}
}
