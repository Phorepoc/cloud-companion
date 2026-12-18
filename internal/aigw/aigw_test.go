// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package aigw

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// oaFake stands in for an OpenAI-style service: its models, and a streamed answer that names the model it was asked for.
func oaFake(t *testing.T, key string, models ...string) (*httptest.Server, *[]map[string]any) {
	var got []map[string]any
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if key != "" && r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"message":"Incorrect API key provided"}}`))
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/models"):
			var data []map[string]string
			for _, m := range models {
				data = append(data, map[string]string{"id": m})
			}
			json.NewEncoder(w).Encode(map[string]any{"data": data})
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			got = append(got, in)
			w.Header().Set("Content-Type", "text/event-stream")
			for _, word := range []string{"hello", " from ", in["model"].(string)} {
				b, _ := json.Marshal(map[string]any{"choices": []map[string]any{{"delta": map[string]string{"content": word}}}})
				w.Write([]byte("data: " + string(b) + "\n\n"))
			}
			w.Write([]byte("data: [DONE]\n\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s, &got
}

func gw(cs ...Conn) *Gateway { return &Gateway{Conns: func() []Conn { return cs }} }

func TestModelsAcrossServices(t *testing.T) {
	ol, _ := oaFake(t, "", "qwen3:1.7b")
	nous, _ := oaFake(t, "nk", "Hermes-4-70B", "Hermes-4-405B")
	bad, _ := oaFake(t, "right", "x")
	g := gw(
		Conn{ID: "local", Kind: Ollama, Name: "This server", URL: ol.URL, Enabled: true},
		Conn{ID: "nous", Kind: Nous, Name: "Nous Portal", URL: nous.URL + "/v1", Key: "nk", Enabled: true},
		Conn{ID: "work", Kind: Custom, Name: "Work", URL: bad.URL + "/v1", Key: "wrong", Enabled: true},
		Conn{ID: "off", Kind: Custom, Name: "Off", URL: bad.URL, Enabled: false},
	)
	ms, st := g.Models(t.Context())
	var ids []string
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	if strings.Join(ids, ",") != "local/qwen3:1.7b,nous/Hermes-4-405B,nous/Hermes-4-70B" {
		t.Fatalf("models: %v", ids)
	}
	if len(st) != 3 || st[2].Error == "" || !strings.Contains(st[2].Error, "refused the API key") {
		t.Fatalf("status: %+v", st)
	}
}

func TestChatPassesThroughWithTheServicesModel(t *testing.T) {
	nous, got := oaFake(t, "nk", "Hermes-4-70B")
	g := gw(Conn{ID: "nous", Kind: Nous, Name: "Nous Portal", URL: nous.URL + "/v1", Key: "nk", Enabled: true})
	rec := httptest.NewRecorder()
	body := `{"model":"nous/Hermes-4-70B","stream":true,"messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"x"}}]}`
	g.Chat(rec, httptest.NewRequest("POST", "/v1/chat/completions", nil), []byte(body))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"hello"`) || !strings.HasSuffix(rec.Body.String(), "data: [DONE]\n\n") {
		t.Fatalf("answer: %d %q", rec.Code, rec.Body.String())
	}
	if len(*got) != 1 || (*got)[0]["model"] != "Hermes-4-70B" || (*got)[0]["tools"] == nil {
		t.Fatalf("the service got %v", *got)
	}
}

func TestChatErrors(t *testing.T) {
	s, _ := oaFake(t, "right", "m")
	g := gw(Conn{ID: "o", Kind: OpenAI, Name: "OpenAI", URL: s.URL + "/v1", Key: "wrong", Enabled: true})
	for _, c := range []struct {
		body string
		code int
		want string
	}{
		{`{"model":"m","messages":[]}`, 400, "must be one of"},
		{`{"model":"nope/m","messages":[]}`, 404, "no connected service"},
		{`{"model":"o/m","messages":[{"role":"user","content":"x"}]}`, 502, "refused the API key: Incorrect API key"},
	} {
		rec := httptest.NewRecorder()
		g.Chat(rec, httptest.NewRequest("POST", "/", nil), []byte(c.body))
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: %d %s", c.body, rec.Code, rec.Body.String())
		}
	}
}

func TestToAnthropic(t *testing.T) {
	var req map[string]json.RawMessage
	json.Unmarshal([]byte(`{"model":"anthropic/claude-x","max_tokens":100,"temperature":0.5,"stop":"END","messages":[
		{"role":"system","content":"Be brief."},
		{"role":"user","content":[{"type":"text","text":"What is this?"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}]},
		{"role":"assistant","content":null,"tool_calls":[{"id":"t1","type":"function","function":{"name":"look","arguments":"{\"q\":1}"}}]},
		{"role":"tool","tool_call_id":"t1","content":"a cat"},
		{"role":"user","content":"thanks"}],
		"tools":[{"type":"function","function":{"name":"look","description":"Looks","parameters":{"type":"object"}}}],
		"tool_choice":"required"}`), &req)
	out, err := ToAnthropic("claude-x", req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	var o struct {
		Model, System string
		MaxTokens     int      `json:"max_tokens"`
		Stop          []string `json:"stop_sequences"`
		Messages      []struct {
			Role    string
			Content []map[string]any
		}
		Tools      []map[string]any
		ToolChoice map[string]any `json:"tool_choice"`
	}
	json.Unmarshal(b, &o)
	if o.Model != "claude-x" || o.System != "Be brief." || o.MaxTokens != 100 || len(o.Stop) != 1 || o.ToolChoice["type"] != "any" {
		t.Fatalf("top: %s", b)
	}
	// user (text, image), assistant (tool_use), user (tool_result + thanks: merged, the API takes turns)
	if len(o.Messages) != 3 || o.Messages[0].Content[1]["type"] != "image" || o.Messages[1].Content[0]["type"] != "tool_use" ||
		o.Messages[2].Content[0]["type"] != "tool_result" || o.Messages[2].Content[1]["text"] != "thanks" {
		t.Fatalf("messages: %s", b)
	}
	if o.Messages[1].Content[0]["input"].(map[string]any)["q"] != float64(1) || o.Tools[0]["input_schema"] == nil {
		t.Fatalf("tools: %s", b)
	}
}

const anthropicStream = `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","usage":{"input_tokens":5}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: ping
data: {"type":"ping"}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Let me look."}}

event: content_block_start
data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"look","input":{}}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"q\":"}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"1}"}}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":9}}

event: message_stop
data: {"type":"message_stop"}

`

func TestAnthropicStreamAndTools(t *testing.T) {
	var got map[string]any
	var hdr http.Header
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr = r.Header.Clone()
		switch r.URL.Path {
		case "/v1/models":
			w.Write([]byte(`{"data":[{"id":"claude-x","display_name":"Claude X"}]}`))
		case "/v1/messages":
			json.NewDecoder(r.Body).Decode(&got)
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, anthropicStream)
		}
	}))
	defer s.Close()
	g := gw(Conn{ID: "anthropic", Kind: Anthropic, Name: "Anthropic", URL: s.URL + "/v1", Key: "ak", Enabled: true})
	ms, _ := g.Models(t.Context())
	if len(ms) != 1 || ms[0].ID != "anthropic/claude-x" || ms[0].Name != "Claude X" || hdr.Get("x-api-key") != "ak" || hdr.Get("anthropic-version") == "" {
		t.Fatalf("models %v, headers %v", ms, hdr)
	}
	rec := httptest.NewRecorder()
	g.Chat(rec, httptest.NewRequest("POST", "/", nil), []byte(`{"model":"anthropic/claude-x","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	if got["model"] != "claude-x" || got["stream"] != true || got["max_tokens"] != float64(DefaultMaxTokens) {
		t.Fatalf("sent %v", got)
	}
	var text, args, name, finish string
	for _, l := range strings.Split(rec.Body.String(), "\n") {
		d, ok := strings.CutPrefix(l, "data: ")
		if !ok || d == "[DONE]" {
			continue
		}
		var c struct {
			Choices []struct {
				Delta struct {
					Content   string
					ToolCalls []struct {
						Index    int
						ID       string
						Function struct{ Name, Arguments string }
					} `json:"tool_calls"`
				}
				FinishReason *string `json:"finish_reason"`
			}
		}
		json.Unmarshal([]byte(d), &c)
		ch := c.Choices[0]
		text += ch.Delta.Content
		for _, tc := range ch.Delta.ToolCalls {
			name += tc.Function.Name
			args += tc.Function.Arguments
		}
		if ch.FinishReason != nil {
			finish = *ch.FinishReason
		}
	}
	if text != "Let me look." || name != "look" || args != `{"q":1}` || finish != "tool_calls" || !strings.HasSuffix(rec.Body.String(), "data: [DONE]\n\n") {
		t.Fatalf("stream: text %q name %q args %q finish %q\n%s", text, name, args, finish, rec.Body.String())
	}
}

func TestFromAnthropic(t *testing.T) {
	out, err := FromAnthropic(bytes.NewBufferString(`{"id":"m","content":[{"type":"text","text":"Hi"},{"type":"tool_use","id":"t","name":"f","input":{"a":2}}],
		"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":4}}`), "anthropic/x")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	s := string(b)
	for _, want := range []string{`"content":"Hi"`, `"arguments":"{\"a\":2}"`, `"finish_reason":"stop"`, `"total_tokens":7`, `"model":"anthropic/x"`} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s in %s", want, s)
		}
	}
}

func TestCheck(t *testing.T) {
	for _, c := range []struct {
		c  Conn
		ok bool
	}{
		{Conn{ID: "openai", Kind: OpenAI, Key: "k"}, true},
		{Conn{ID: "openai", Kind: OpenAI}, false},
		{Conn{ID: "home", Kind: Ollama, URL: "http://192.168.1.20:11434"}, true},
		{Conn{ID: "home", Kind: Ollama}, false},
		{Conn{ID: "Home!", Kind: Custom, URL: "http://x"}, false},
		{Conn{ID: "x", Kind: "gemini"}, false},
		{Conn{ID: "x", Kind: Custom, URL: "ftp://x"}, false},
	} {
		if err := c.c.Check(); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c.c, err)
		}
	}
}
