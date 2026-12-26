// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package talk is an AI service whose answers the suite writes: OpenAI's model list and streamed chat under /v1 with an API key, and
// beside it the suite's own side of it:
//
//	POST /suite/next  {"text":"...","status":0,"hold":0}  the answer to one more question; they are given in this order
//	            or {"calls":[{"name":"...","args":{}}]}   it calls tools; what they return is in the question after it
//	POST /suite/go                                        lets the answer that holds go on
//	GET  /suite/asked                                     the questions so far, as they came, and how many are being answered
//
// hold is after how many characters an answer waits for /suite/go, so that a suite looks at an answer in the middle of it for as long
// as it needs, and never has to be quick. Without a prepared answer it says "You said: " and the last message.
package talk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"

	"github.com/phorepoc/cloud-companion/internal/fakes"
)

// Key is the API key it takes; Models are its models.
const Key = "sk-fake-talk-key"

var Models = []string{"small", "large"}

func init() {
	fakes.Register(fakes.Fake{Name: "talk", Run: func(ctx context.Context) error {
		l, err := net.Listen("tcp", fakes.Addr("3100"))
		if err != nil {
			return err
		}
		s := &http.Server{Handler: New()}
		go func() { <-ctx.Done(); s.Close() }()
		if err := s.Serve(l); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}})
}

type prepared struct {
	Text   string `json:"text"`
	Status int    `json:"status"` // an error with this HTTP status; Text is its message
	Hold   int    `json:"hold"`
	Calls  []struct {
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	} `json:"calls"`
}

type service struct {
	mu    sync.Mutex
	next  []prepared
	asked []json.RawMessage
	open  int
	goOn  chan struct{}
}

// New is the fake's handler.
func New() http.Handler {
	s := &service{goOn: make(chan struct{}, 16)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/models", authed(func(w http.ResponseWriter, r *http.Request) {
		var l []map[string]any
		for _, m := range Models {
			l = append(l, map[string]any{"id": m, "object": "model"})
		}
		write(w, map[string]any{"data": l})
	}))
	mux.HandleFunc("POST /v1/chat/completions", authed(s.chat))
	mux.HandleFunc("POST /suite/next", func(w http.ResponseWriter, r *http.Request) {
		var p prepared
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		s.next = append(s.next, p)
		s.mu.Unlock()
		write(w, map[string]any{})
	})
	mux.HandleFunc("POST /suite/go", func(w http.ResponseWriter, r *http.Request) {
		s.goOn <- struct{}{}
		write(w, map[string]any{})
	})
	mux.HandleFunc("GET /suite/asked", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		write(w, map[string]any{"asked": append([]json.RawMessage{}, s.asked...), "open": s.open})
	})
	return mux
}

func authed(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+Key {
			fail(w, http.StatusUnauthorized, "Incorrect API key provided")
			return
		}
		h(w, r)
	}
}

func write(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": message}})
}

func (s *service) chat(w http.ResponseWriter, r *http.Request) {
	var raw json.RawMessage
	var in struct {
		Messages []struct{ Role, Content string }
	}
	if json.NewDecoder(r.Body).Decode(&raw) != nil || json.Unmarshal(raw, &in) != nil || len(in.Messages) == 0 {
		fail(w, http.StatusBadRequest, "There are no messages")
		return
	}
	s.mu.Lock()
	p := prepared{Text: "You said: " + in.Messages[len(in.Messages)-1].Content}
	if len(s.next) > 0 {
		p, s.next = s.next[0], s.next[1:]
	}
	s.asked = append(s.asked, raw)
	s.open++
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.open--; s.mu.Unlock() }()
	if p.Status != 0 {
		fail(w, p.Status, p.Text)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	said := 0
	for _, word := range strings.SplitAfter(p.Text, " ") {
		if p.Hold > 0 && said >= p.Hold {
			p.Hold = 0
			select {
			case <-s.goOn:
			case <-r.Context().Done(): // whoever asked has gone: stopped
				return
			}
		}
		b, _ := json.Marshal(map[string]any{"choices": []map[string]any{{"index": 0, "delta": map[string]string{"content": word}}}})
		fmt.Fprintf(w, "data: %s\n\n", b)
		http.NewResponseController(w).Flush()
		said += len([]rune(word))
	}
	end := "stop"
	for i, c := range p.Calls {
		b, _ := json.Marshal(map[string]any{"choices": []map[string]any{{"index": 0, "delta": map[string]any{"tool_calls": []map[string]any{
			{"index": i, "id": fmt.Sprint("call_", i), "type": "function", "function": map[string]string{"name": c.Name, "arguments": string(c.Args)}}}}}}})
		fmt.Fprintf(w, "data: %s\n\n", b)
		end = "tool_calls"
	}
	fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":%q}]}\n\ndata: [DONE]\n\n", end)
}
