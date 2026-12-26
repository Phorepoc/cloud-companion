// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package aigw

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultMaxTokens is what an Anthropic request gets when the caller set no limit (the Messages API requires one).
const DefaultMaxTokens = 4096

// oaMessage is an OpenAI chat message as callers send it.
type oaMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	ToolCalls  []oaToolCall    `json:"tool_calls"`
	ToolCallID string          `json:"tool_call_id"`
	// Think is only set by this package (tools.go): the thinking blocks of a turn, which go back unchanged in front of it
	Think []json.RawMessage `json:"phe_thinking"`
}

type oaToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type block = map[string]any

// ToAnthropic turns an OpenAI chat completions request into a Messages API one for model.
func ToAnthropic(model string, req map[string]json.RawMessage) (map[string]any, error) {
	var msgs []oaMessage
	if err := json.Unmarshal(req["messages"], &msgs); err != nil || len(msgs) == 0 {
		return nil, fmt.Errorf("messages are missing")
	}
	var system []string
	type turn struct {
		role   string
		blocks []block
	}
	var turns []turn
	add := func(role string, bs ...block) {
		if len(bs) == 0 {
			return
		}
		if n := len(turns); n > 0 && turns[n-1].role == role { // the Messages API takes turns: same-role neighbours are one
			turns[n-1].blocks = append(turns[n-1].blocks, bs...)
			return
		}
		turns = append(turns, turn{role, bs})
	}
	for _, m := range msgs {
		switch m.Role {
		case "system", "developer":
			if t := textOf(m.Content); t != "" {
				system = append(system, t)
			}
		case "user":
			add("user", contentBlocks(m.Content)...)
		case "assistant":
			var bs []block
			for _, t := range m.Think {
				var b block
				if json.Unmarshal(t, &b) == nil {
					bs = append(bs, b)
				}
			}
			bs = append(bs, contentBlocks(m.Content)...)
			for _, tc := range m.ToolCalls {
				var input any = map[string]any{}
				if strings.TrimSpace(tc.Function.Arguments) != "" {
					if json.Unmarshal([]byte(tc.Function.Arguments), &input) != nil {
						input = map[string]any{}
					}
				}
				bs = append(bs, block{"type": "tool_use", "id": tc.ID, "name": tc.Function.Name, "input": input})
			}
			add("assistant", bs...)
		case "tool":
			add("user", block{"type": "tool_result", "tool_use_id": m.ToolCallID, "content": textOf(m.Content)})
		}
	}
	out := map[string]any{"model": model, "max_tokens": DefaultMaxTokens}
	var mt int
	if json.Unmarshal(req["max_completion_tokens"], &mt) == nil && mt > 0 {
		out["max_tokens"] = mt
	} else if json.Unmarshal(req["max_tokens"], &mt) == nil && mt > 0 {
		out["max_tokens"] = mt
	}
	if len(system) > 0 {
		out["system"] = strings.Join(system, "\n\n")
	}
	var ms []map[string]any
	for _, t := range turns {
		ms = append(ms, map[string]any{"role": t.role, "content": t.blocks})
	}
	out["messages"] = ms
	for _, k := range []string{"temperature", "top_p"} {
		if v, ok := req[k]; ok && string(v) != "null" {
			out[k] = v
		}
	}
	var stream bool
	json.Unmarshal(req["stream"], &stream)
	out["stream"] = stream
	if raw, ok := req["stop"]; ok {
		var one string
		var many []string
		if json.Unmarshal(raw, &one) == nil && one != "" {
			out["stop_sequences"] = []string{one}
		} else if json.Unmarshal(raw, &many) == nil && len(many) > 0 {
			out["stop_sequences"] = many
		}
	}
	if raw, ok := req["tools"]; ok {
		var tools []struct {
			Function struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				Parameters  json.RawMessage `json:"parameters"`
			} `json:"function"`
		}
		if json.Unmarshal(raw, &tools) == nil && len(tools) > 0 {
			var ts []block
			for _, t := range tools {
				schema := t.Function.Parameters
				if len(schema) == 0 || string(schema) == "null" {
					schema = json.RawMessage(`{"type":"object","properties":{}}`)
				}
				b := block{"name": t.Function.Name, "input_schema": schema}
				if t.Function.Description != "" {
					b["description"] = t.Function.Description
				}
				ts = append(ts, b)
			}
			out["tools"] = ts
		}
	}
	if raw, ok := req["tool_choice"]; ok {
		var s string
		var named struct {
			Function struct{ Name string } `json:"function"`
		}
		switch {
		case json.Unmarshal(raw, &s) == nil:
			switch s {
			case "auto":
				out["tool_choice"] = block{"type": "auto"}
			case "required":
				out["tool_choice"] = block{"type": "any"}
			case "none":
				out["tool_choice"] = block{"type": "none"}
			}
		case json.Unmarshal(raw, &named) == nil && named.Function.Name != "":
			out["tool_choice"] = block{"type": "tool", "name": named.Function.Name}
		}
	}
	return out, nil
}

// textOf is a message's text: a string, or its text parts joined.
func textOf(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct{ Type, Text string }
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var b strings.Builder
	for _, p := range parts {
		if p.Type == "text" {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

// contentBlocks is a user or assistant message's content as Messages API blocks: text, and pictures (data: URLs as base64,
// others by address).
func contentBlocks(raw json.RawMessage) []block {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if s == "" {
			return nil
		}
		return []block{{"type": "text", "text": s}}
	}
	var parts []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		ImageURL struct {
			URL string `json:"url"`
		} `json:"image_url"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return nil
	}
	var out []block
	for _, p := range parts {
		switch p.Type {
		case "text":
			if p.Text != "" {
				out = append(out, block{"type": "text", "text": p.Text})
			}
		case "image_url":
			u := p.ImageURL.URL
			if rest, ok := strings.CutPrefix(u, "data:"); ok {
				media, data, found := strings.Cut(rest, ";base64,")
				if found {
					out = append(out, block{"type": "image", "source": block{"type": "base64", "media_type": media, "data": data}})
				}
			} else if u != "" {
				out = append(out, block{"type": "image", "source": block{"type": "url", "url": u}})
			}
		}
	}
	return out
}

func finishReason(stop string) string {
	switch stop {
	case "max_tokens":
		return "length"
	case "tool_use":
		return "tool_calls"
	case "":
		return ""
	}
	return "stop" // end_turn, stop_sequence, pause_turn, refusal
}

func (g *Gateway) anthropic(w http.ResponseWriter, r *http.Request, c Conn, model string, req map[string]json.RawMessage) {
	body, err := ToAnthropic(model, req)
	if err != nil {
		Fail(w, 400, "invalid_request_error", err.Error())
		return
	}
	b, _ := json.Marshal(body)
	up, err := http.NewRequestWithContext(r.Context(), http.MethodPost, c.chatURL(), bytes.NewReader(b))
	if err != nil {
		Fail(w, 500, "api_error", err.Error())
		return
	}
	c.headers(up.Header)
	res, err := g.client().Do(up)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		Fail(w, 502, "api_error", c.Name+" is not reachable: "+shortErr(err))
		return
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		eb, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		code := res.StatusCode
		if code == 401 || code == 403 {
			code = 502
		}
		Fail(w, code, "api_error", c.Name+" "+upstreamError(res.StatusCode, eb).Error())
		return
	}
	gwModel := c.ID + "/" + model
	if s, _ := body["stream"].(bool); s {
		StreamFromAnthropic(w, res.Body, gwModel)
		return
	}
	out, err := FromAnthropic(res.Body, gwModel)
	if err != nil {
		Fail(w, 502, "api_error", c.Name+"'s answer was not understood")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	json.NewEncoder(w).Encode(out)
}

// FromAnthropic turns a Messages API answer into an OpenAI chat completion.
func FromAnthropic(r io.Reader, model string) (map[string]any, error) {
	var in struct {
		ID      string `json:"id"`
		Content []struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
		Usage      struct {
			In  int `json:"input_tokens"`
			Out int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(io.LimitReader(r, 16<<20)).Decode(&in); err != nil {
		return nil, err
	}
	var text strings.Builder
	var calls []map[string]any
	for _, b := range in.Content {
		switch b.Type {
		case "text":
			text.WriteString(b.Text)
		case "tool_use":
			args := string(b.Input)
			if args == "" || args == "null" {
				args = "{}"
			}
			calls = append(calls, map[string]any{"id": b.ID, "type": "function", "function": map[string]any{"name": b.Name, "arguments": args}})
		}
	}
	msg := map[string]any{"role": "assistant", "content": text.String()}
	if len(calls) > 0 {
		msg["tool_calls"] = calls
	}
	return map[string]any{
		"id": in.ID, "object": "chat.completion", "created": time.Now().Unix(), "model": model,
		"choices": []map[string]any{{"index": 0, "message": msg, "finish_reason": finishReason(in.StopReason)}},
		"usage":   map[string]any{"prompt_tokens": in.Usage.In, "completion_tokens": in.Usage.Out, "total_tokens": in.Usage.In + in.Usage.Out},
	}, nil
}

// StreamFromAnthropic turns a Messages API event stream into OpenAI chat completion chunks on w, ending with [DONE].
func StreamFromAnthropic(w http.ResponseWriter, r io.Reader, model string) {
	streamFromAnthropic(w, r, model, nil)
}

// streamFromAnthropic also gives think the thinking blocks of the answer, complete, when it is not nil.
func streamFromAnthropic(w http.ResponseWriter, r io.Reader, model string, think func(json.RawMessage)) {
	var thought block // the thinking block that is being read
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	f, _ := w.(http.Flusher)
	id := "chatcmpl"
	created := time.Now().Unix()
	tools := map[int]int{} // Anthropic's block index -> the tool call's index
	send := func(delta map[string]any, finish string) bool {
		ch := map[string]any{"index": 0, "delta": delta, "finish_reason": nil}
		if finish != "" {
			ch["finish_reason"] = finish
		}
		b, _ := json.Marshal(map[string]any{"id": id, "object": "chat.completion.chunk", "created": created, "model": model,
			"choices": []map[string]any{ch}})
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return false
		}
		if f != nil {
			f.Flush()
		}
		return true
	}
	done := func() {
		fmt.Fprint(w, "data: [DONE]\n\n")
		if f != nil {
			f.Flush()
		}
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	var event string
	var data strings.Builder
	dispatch := func() bool { // false: stop reading
		defer func() { event = ""; data.Reset() }()
		if data.Len() == 0 {
			return true
		}
		var e struct {
			Type    string `json:"type"`
			Index   int    `json:"index"`
			Message struct {
				ID string `json:"id"`
			} `json:"message"`
			Block struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
				Data string `json:"data"`
			} `json:"content_block"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				PartialJSON string `json:"partial_json"`
				Thinking    string `json:"thinking"`
				Signature   string `json:"signature"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(data.String()), &e) != nil {
			return true
		}
		typ := event
		if typ == "" {
			typ = e.Type
		}
		switch typ {
		case "message_start":
			if e.Message.ID != "" {
				id = e.Message.ID
			}
			return send(map[string]any{"role": "assistant", "content": ""}, "")
		case "content_block_start":
			switch thought = nil; e.Block.Type {
			case "thinking":
				thought = block{"type": "thinking", "thinking": "", "signature": ""}
			case "redacted_thinking":
				thought = block{"type": "redacted_thinking", "data": e.Block.Data}
			}
			if e.Block.Type == "tool_use" {
				n := len(tools)
				tools[e.Index] = n
				return send(map[string]any{"tool_calls": []map[string]any{{"index": n, "id": e.Block.ID, "type": "function",
					"function": map[string]any{"name": e.Block.Name, "arguments": ""}}}}, "")
			}
		case "content_block_stop":
			if thought != nil && think != nil {
				b, _ := json.Marshal(thought)
				think(b)
			}
			thought = nil
		case "content_block_delta":
			switch e.Delta.Type {
			case "thinking_delta", "signature_delta":
				if thought != nil {
					thought["thinking"] = fmt.Sprint(thought["thinking"]) + e.Delta.Thinking
					thought["signature"] = fmt.Sprint(thought["signature"]) + e.Delta.Signature
				}
			case "text_delta":
				if e.Delta.Text != "" {
					return send(map[string]any{"content": e.Delta.Text}, "")
				}
			case "input_json_delta":
				if n, ok := tools[e.Index]; ok && e.Delta.PartialJSON != "" {
					return send(map[string]any{"tool_calls": []map[string]any{{"index": n, "function": map[string]any{"arguments": e.Delta.PartialJSON}}}}, "")
				}
			}
		case "message_delta":
			if fr := finishReason(e.Delta.StopReason); fr != "" {
				return send(map[string]any{}, fr)
			}
		case "message_stop":
			done()
			return false
		case "error":
			msg := e.Error.Message
			if msg == "" {
				msg = "the service reported an error"
			}
			b, _ := json.Marshal(map[string]any{"error": map[string]any{"message": msg, "type": "api_error"}})
			fmt.Fprintf(w, "data: %s\n\n", b)
			done()
			return false
		}
		return true
	}
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if !dispatch() {
				return
			}
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if dispatch() {
		done() // the stream ended without message_stop
	}
}
