// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package aigw

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Msg is one message of a conversation as a model gets it. Role is system, user or assistant.
type Msg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Question is what the server itself asks a model (docs/agents.md). Without Tools, a call for one in the answer is passed over: a
// model asked this way can only write. With them, Run is called for each, and the model goes on with what it returns (tools.go).
type Question struct {
	Model     string // the gateway's id
	Messages  []Msg
	MaxTokens int           // of the answer; 0: DefaultMaxTokens
	Quiet     time.Duration // how long nothing may come before the service is given up; 0: as long as ctx allows
	Tools     []Tool
	Run       func(ctx context.Context, c Call) string
}

// Reasons a question got no whole answer.
const (
	NotConnected = "not-connected" // no such service, or it is switched off
	NotReachable = "not-reachable"
	Refused      = "refused" // the service answered with an error: Code, and its own words in Detail
	Broken       = "broken"  // the answer ended in the middle
	TooQuiet     = "quiet"
)

// AskError is why there is no answer, or only a part of one.
type AskError struct {
	Reason  string
	Service string // the connection's name
	Code    int    // the HTTP status it answered with; 0: it said so in the middle of an answer
	Detail  string
}

func (e *AskError) Error() string {
	return strings.TrimSpace(fmt.Sprintf("%s: %s %d %s", e.Service, e.Reason, e.Code, e.Detail))
}

// Ask puts a question to a model and gives onText its answer piece by piece. cut says that the answer ended at its longest length.
func (g *Gateway) Ask(ctx context.Context, q Question, onText func(string)) (cut bool, err error) {
	if len(q.Tools) > 0 && q.Run != nil {
		return g.work(ctx, q, onText)
	}
	r, err := g.once(ctx, q, q.Messages, onText)
	return r.cut, err
}

// reply is what one request brought.
type reply struct {
	cut   bool
	calls []Call
	think []json.RawMessage // an Anthropic service's own notes, which it wants back with the results of its calls
}

// once puts one request to a model. messages are Msg, or a turn with tool calls and their results (tools.go).
func (g *Gateway) once(ctx context.Context, q Question, messages any, onText func(string)) (r reply, err error) {
	id, upstream, _ := Split(q.Model)
	c := g.conn(id)
	if c == nil {
		return r, &AskError{Reason: NotConnected, Service: id}
	}
	if q.MaxTokens <= 0 {
		q.MaxTokens = DefaultMaxTokens
	}
	req := map[string]any{"model": upstream, "messages": messages, "stream": true}
	if len(q.Tools) > 0 {
		req["tools"] = toolSpecs(q.Tools)
	}
	if c.Kind != OpenAI { // its newer models refuse max_tokens, and count their thinking in what they take instead
		req["max_tokens"] = q.MaxTokens
	}
	body, _ := json.Marshal(req)
	if c.Kind == Anthropic {
		var raw map[string]json.RawMessage
		json.Unmarshal(body, &raw)
		m, err := ToAnthropic(upstream, raw)
		if err != nil {
			return r, err
		}
		body, _ = json.Marshal(m)
	}

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	quiet := &AskError{Reason: TooQuiet, Service: c.Name}
	still := func() {}
	if q.Quiet > 0 {
		t := time.AfterFunc(q.Quiet, func() { cancel(quiet) })
		defer t.Stop()
		still = func() { t.Reset(q.Quiet) }
	}
	why := func(e *AskError) error {
		if context.Cause(ctx) == error(quiet) {
			return quiet
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return e
	}
	up, err := http.NewRequestWithContext(ctx, http.MethodPost, c.chatURL(), bytes.NewReader(body))
	if err != nil {
		return r, &AskError{Reason: NotReachable, Service: c.Name}
	}
	c.headers(up.Header)
	up.Header.Set("Accept", "text/event-stream, application/json")
	res, err := g.client().Do(up)
	if err != nil {
		return r, why(&AskError{Reason: NotReachable, Service: c.Name, Detail: shortErr(err)})
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		return r, why(&AskError{Reason: Refused, Service: c.Name, Code: res.StatusCode, Detail: errorText(b)})
	}
	in := io.TeeReader(res.Body, ping(still))
	a := &answer{onText: onText}
	switch {
	case c.Kind == Anthropic:
		streamFromAnthropic(a, in, q.Model, func(b json.RawMessage) { r.think = append(r.think, b) })
	case strings.Contains(res.Header.Get("Content-Type"), "application/json"): // a server that does not stream
		b, _ := io.ReadAll(io.LimitReader(in, 16<<20))
		a.take(b)
		a.done = a.done || a.got
	default:
		io.Copy(a, in)
		a.Write([]byte("\n")) // a last line without its end
	}
	switch {
	case a.failed != "":
		return r, why(&AskError{Reason: Refused, Service: c.Name, Detail: a.failed})
	case a.finish != "" || a.done && c.Kind != Anthropic: // Anthropic always says how an answer ended
		r.cut, r.calls = a.finish == "length", a.calls
		return r, nil
	}
	return r, why(&AskError{Reason: Broken, Service: c.Name})
}

type ping func()

func (p ping) Write(b []byte) (int, error) { p(); return len(b), nil }

// answer reads OpenAI's chunks as they come.
type answer struct {
	onText func(string)
	h      http.Header
	line   []byte
	got    bool // some of an answer was there
	done   bool
	finish string
	failed string
	calls  []Call
}

func (a *answer) Header() http.Header {
	if a.h == nil {
		a.h = http.Header{}
	}
	return a.h
}
func (a *answer) WriteHeader(int) {}

const maxLine = 8 << 20

func (a *answer) Write(b []byte) (int, error) {
	n := len(b)
	for {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			if a.line = append(a.line, b...); len(a.line) > maxLine {
				return 0, errors.New("a line without an end")
			}
			return n, nil
		}
		line := bytes.TrimSpace(append(a.line, b[:i]...))
		a.line, b = nil, b[i+1:]
		if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			if data = bytes.TrimSpace(data); string(data) == "[DONE]" {
				a.done = true
			} else {
				a.take(data)
			}
		}
	}
}

// take reads one chunk, or a whole answer.
func (a *answer) take(b []byte) {
	type part struct {
		Content *string    `json:"content"`
		Calls   []callPart `json:"tool_calls"`
	}
	var in struct {
		Choices []struct {
			Delta   part   `json:"delta"`
			Message part   `json:"message"`
			Finish  string `json:"finish_reason"`
		} `json:"choices"`
	}
	json.Unmarshal(b, &in)
	if len(in.Choices) == 0 {
		if m := errorText(b); m != "" {
			a.failed = m
		}
		return
	}
	a.got = true
	c := in.Choices[0]
	for _, p := range []part{c.Delta, c.Message} {
		if p.Content != nil && *p.Content != "" {
			a.onText(*p.Content)
		}
		a.call(p.Calls)
	}
	if c.Finish != "" {
		a.finish = c.Finish
	}
}

// ---- where a model runs, and how much it holds

// Place is where a model runs, for a person.
type Place struct {
	Service string // the connection's name
	Host    string // the service's host; empty: this server
	Known   bool   // there is such a connection, and it is on
}

func (p Place) String() string {
	if p.Known && p.Host == "" {
		return "On this server"
	}
	return p.Host
}

// here are the hosts that are this computer: itself, and the Ollama of docker-compose.yml.
var here = map[string]bool{"localhost": true, "ollama": true, "host.docker.internal": true}

// Place says where a model runs. An Ollama server passes its cloud models on to ollama.com, so those do not run where it is.
func (g *Gateway) Place(model string) Place {
	id, name, _ := Split(model)
	c := g.conn(id)
	if c == nil {
		return Place{}
	}
	p := Place{Service: c.Name, Known: true}
	if c.Kind == Ollama && (strings.HasSuffix(name, "-cloud") || strings.HasSuffix(name, ":cloud")) {
		p.Host = "ollama.com"
		return p
	}
	u, err := url.Parse(c.Base())
	if err != nil {
		return p
	}
	if h := u.Hostname(); !here[h] && !net.ParseIP(h).IsLoopback() {
		p.Host = h
	}
	return p
}

// Room is how many tokens a model holds: what its service says (known), else a careful guess.
func (g *Gateway) Room(ctx context.Context, model string) (n int, known bool) {
	id, _, _ := Split(model)
	c := g.conn(id)
	if c == nil {
		return 4096, false
	}
	for _, m := range g.listed(ctx, *c).models {
		if m.ID == model && m.Room > 0 {
			return m.Room, true
		}
	}
	switch p := g.Place(model); {
	case c.Kind == Ollama && p.Host != "ollama.com":
		return 4096, false // what it gives a model that its owner set nothing for
	case p.Host == "" || own(p.Host):
		return 8192, false
	}
	return 32_000, false
}

// own: a host in the owner's own network.
func own(host string) bool {
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsPrivate() || ip.IsLinkLocalUnicast()
	}
	return !strings.Contains(host, ".") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".lan") || strings.HasSuffix(host, ".home.arpa")
}

// roomKeys are the names services have for it, in their lists of models.
var roomKeys = []string{"loaded_context_length", "context_length", "max_model_len", "max_input_tokens", "context_window", "max_context_length", "n_ctx"}

func room(model json.RawMessage) int {
	var m map[string]json.RawMessage
	json.Unmarshal(model, &m)
	var top, meta map[string]json.RawMessage
	json.Unmarshal(m["top_provider"], &top) // OpenRouter: the provider it uses may hold less than the model could
	json.Unmarshal(m["meta"], &meta)        // llama.cpp
	for _, o := range []map[string]json.RawMessage{top, m, meta} {
		for _, k := range roomKeys {
			var n float64
			if json.Unmarshal(o[k], &n) == nil && n >= 1 {
				return int(n)
			}
		}
	}
	return 0
}
