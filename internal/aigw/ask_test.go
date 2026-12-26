// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package aigw

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// says is a service that answers every question with f.
func says(t *testing.T, kind Kind, f func(w http.ResponseWriter, r *http.Request, body map[string]any)) *Gateway {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var in map[string]any
		json.Unmarshal(b, &in)
		f(w, r, in)
	}))
	t.Cleanup(s.Close)
	return gw(Conn{ID: "x", Kind: kind, Name: "Home lab", URL: s.URL + "/v1", Key: "k", Enabled: true})
}

func ask(g *Gateway, ctx context.Context, q Question) (string, bool, error) {
	q.Model = "x/m"
	q.Messages = []Msg{{"system", "Be brief"}, {"user", "Hi"}}
	var b strings.Builder
	cut, err := g.Ask(ctx, q, func(s string) { b.WriteString(s) })
	return b.String(), cut, err
}

func stream(w http.ResponseWriter, lines ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, l := range lines {
		io.WriteString(w, l+"\n")
		w.(http.Flusher).Flush()
	}
}

func TestAskReadsAStream(t *testing.T) {
	var got map[string]any
	g := says(t, Custom, func(w http.ResponseWriter, r *http.Request, b map[string]any) {
		got = b
		stream(w, ": a comment", "", `data: {"choices":[{"delta":{"role":"assistant","content":null}}]}`, "", `data: {"choices":[{"delta":{"reasoning":"hm"}}]}`,
			`data: {"choices":[{"delta":{"content":"Hel"}}]}`, `data:{"choices":[{"delta":{"content":"lo","tool_calls":[{"function":{"name":"rm"}}]}}]}`,
			`data: {"choices":[{"delta":{},"finish_reason":"length"}]}`, `data: {"choices":[],"usage":{}}`, "data: [DONE]")
	})
	text, cut, err := ask(g, t.Context(), Question{})
	if text != "Hello" || !cut || err != nil {
		t.Fatal(text, cut, err)
	}
	if got["model"] != "m" || got["stream"] != true || got["tools"] != nil || got["max_tokens"] != float64(DefaultMaxTokens) {
		t.Fatalf("%v", got)
	}
}

func TestAskAServerThatDoesNotStream(t *testing.T) {
	g := says(t, Custom, func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		io.WriteString(w, `{"choices":[{"message":{"content":"Hello"}}]}`)
	})
	if text, _, err := ask(g, t.Context(), Question{}); text != "Hello" || err != nil {
		t.Fatal(text, err)
	}
}

func TestAskAnthropic(t *testing.T) {
	whole := []string{`event: message_start`, `data: {"message":{"id":"1"}}`, ``, `event: content_block_delta`, `data: {"delta":{"type":"text_delta","text":"Hello"}}`, ``}
	end := []string{`event: message_delta`, `data: {"delta":{"stop_reason":"end_turn"}}`, ``, `event: message_stop`, `data: {}`, ``}
	lines := append(whole, end...)
	g := says(t, Anthropic, func(w http.ResponseWriter, r *http.Request, b map[string]any) {
		if b["system"] != "Be brief" || r.Header.Get("x-api-key") != "k" {
			t.Errorf("%v", b)
		}
		stream(w, lines...)
	})
	if text, _, err := ask(g, t.Context(), Question{}); text != "Hello" || err != nil {
		t.Fatal(text, err)
	}
	lines = whole // the connection goes in the middle
	text, _, err := ask(g, t.Context(), Question{})
	var ae *AskError
	if text != "Hello" || !errors.As(err, &ae) || ae.Reason != Broken {
		t.Fatal(text, err)
	}
}

func TestAskSaysWhyThereIsNoAnswer(t *testing.T) {
	var f func(w http.ResponseWriter, r *http.Request)
	g := says(t, Custom, func(w http.ResponseWriter, r *http.Request, _ map[string]any) { f(w, r) })
	for _, c := range []struct {
		f      func(w http.ResponseWriter, r *http.Request)
		reason string
		code   int
		detail string
	}{
		{func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":{"message":"bad key"}}`)
		}, Refused, 401, "bad key"},
		{func(w http.ResponseWriter, _ *http.Request) {
			stream(w, `data: {"choices":[{"delta":{"content":"Hel"}}]}`)
		}, Broken, 0, ""},
		{func(w http.ResponseWriter, _ *http.Request) { stream(w, `data: {"error":{"message":"out of memory"}}`) }, Refused, 0, "out of memory"},
		{func(w http.ResponseWriter, r *http.Request) { stream(w, ""); <-r.Context().Done() }, TooQuiet, 0, ""},
	} {
		f = c.f
		_, _, err := ask(g, t.Context(), Question{Quiet: 300 * time.Millisecond})
		var ae *AskError
		if !errors.As(err, &ae) || ae.Reason != c.reason || ae.Code != c.code || ae.Detail != c.detail || ae.Service != "Home lab" {
			t.Errorf("want %s: %v", c.reason, err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, _, err := ask(g, ctx, Question{Quiet: time.Minute}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	var ae *AskError
	if _, err := gw().Ask(t.Context(), Question{Model: "x/m"}, nil); !errors.As(err, &ae) || ae.Reason != NotConnected {
		t.Fatal(err)
	}
	off := gw(Conn{ID: "x", Kind: Custom, Name: "Home lab", URL: "http://127.0.0.1:1", Enabled: true})
	if _, _, err := ask(off, t.Context(), Question{}); !errors.As(err, &ae) || ae.Reason != NotReachable {
		t.Fatal(err)
	}
}

func TestOpenAIGetsNoMaxTokens(t *testing.T) {
	g := says(t, OpenAI, func(w http.ResponseWriter, _ *http.Request, b map[string]any) {
		if b["max_tokens"] != nil {
			w.WriteHeader(400)
			return
		}
		stream(w, `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`)
	})
	if text, _, err := ask(g, t.Context(), Question{}); text != "ok" || err != nil {
		t.Fatal(text, err)
	}
}

func TestWhereAModelRuns(t *testing.T) {
	g := gw(
		Conn{ID: "local", Kind: Ollama, Name: "This server", URL: "http://ollama:11434", Enabled: true},
		Conn{ID: "self", Kind: Custom, Name: "Llama", URL: "http://127.0.0.1:8080/v1", Enabled: true},
		Conn{ID: "lab", Kind: Ollama, Name: "Lab", URL: "http://192.168.1.20:11434", Enabled: true},
		Conn{ID: "nous", Kind: Nous, Name: "Nous Portal", Key: "k", Enabled: true},
		Conn{ID: "off", Kind: Nous, Name: "Nous Portal", Key: "k"},
	)
	for model, want := range map[string]string{"local/qwen3:1.7b": "On this server", "self/x": "On this server", "lab/x": "192.168.1.20", "local/gpt-oss:120b-cloud": "ollama.com",
		"nous/Hermes-4-70B": "inference-api.nousresearch.com", "off/x": "", "": ""} {
		if got := g.Place(model).String(); got != want {
			t.Errorf("%s runs %q, want %q", model, got, want)
		}
	}
}

func TestRoom(t *testing.T) {
	list := `{"data":[{"id":"a","context_length":131072,"top_provider":{"context_length":65536}},{"id":"b","meta":{"n_ctx":8000}},{"id":"c","max_model_len":null},{"id":"d"}]}`
	g := says(t, Custom, func(w http.ResponseWriter, _ *http.Request, _ map[string]any) { io.WriteString(w, list) })
	for m, want := range map[string]int{"x/a": 65536, "x/b": 8000, "x/c": 8192, "x/d": 8192} {
		if n, known := g.Room(t.Context(), m); n != want || known != (m < "x/c") {
			t.Errorf("%s: %d %v", m, n, known)
		}
	}
	far := gw(Conn{ID: "x", Kind: Custom, URL: "https://ai.example.com/v1", Name: "Far", Enabled: true})
	far.HC = &http.Client{Transport: noNet{}}
	if n, _ := far.Room(t.Context(), "x/m"); n != 32000 {
		t.Error(n)
	}
}

type noNet struct{}

func (noNet) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("no network in tests")
}
