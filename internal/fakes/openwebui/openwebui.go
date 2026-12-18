// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package openwebui is a stand-in for Open WebUI (v0.14) for the browser suites and phone apps' tests: its health answer, and
// its OpenAI-compatible model list and streamed chat with an API key, as the real one gives them. One model, one key. It
// listens on 3000, the port a board publishes Open WebUI on (inside its container Open WebUI listens on 8080).
//
// It also stands in for the services Cloud Companion's AI gateway connects to (internal/aigw): an OpenAI-compatible server under /v1
// (the same key and model) and an Ollama under /ollama (no key, the model OllamaModel).
package openwebui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"

	"github.com/phorepoc/cloud-companion/internal/fakes"
)

// Key is the API key it takes; Model its one model.
const (
	Key   = "sk-fake-open-webui-key"
	Model = "qwen3:1.7b"
	// OllamaModel is the one model of the Ollama under /ollama.
	OllamaModel = "llama3.2:1b"
)

func init() {
	fakes.Register(fakes.Fake{Name: "open-webui", Run: func(ctx context.Context) error { return run(ctx, fakes.Addr("3000")) }})
}

func run(ctx context.Context, addr string) error {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	s := &http.Server{Handler: New()}
	go func() { <-ctx.Done(); s.Close() }()
	if err := s.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// New is the fake's handler.
func New() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":true}`))
	})
	authed := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+Key {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				w.Write([]byte(`{"detail":"Not authenticated"}`))
				return
			}
			h(w, r)
		}
	}
	models := func(id string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": id, "name": id, "object": "model", "owned_by": "ollama"}}})
		}
	}
	mux.HandleFunc("GET /api/models", authed(models(Model)))
	mux.HandleFunc("GET /v1/models", authed(models(Model)))
	mux.HandleFunc("GET /ollama/v1/models", models(OllamaModel))
	mux.HandleFunc("POST /ollama/v1/chat/completions", chat(OllamaModel))
	mux.HandleFunc("POST /v1/chat/completions", authed(chat(Model)))
	mux.HandleFunc("POST /api/chat/completions", authed(chat(Model)))
	return mux
}

// chat streams "You asked: <the last message>" word by word for the model, as OpenAI's chat completions do.
func chat(model string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model    string `json:"model"`
			Messages []struct{ Role, Content string }
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Model != model || len(in.Messages) == 0 {
			http.Error(w, `{"detail":"Model not found"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		f, _ := w.(http.Flusher)
		words := strings.Fields("You asked: " + in.Messages[len(in.Messages)-1].Content)
		for _, word := range words {
			b, _ := json.Marshal(map[string]any{"model": model, "choices": []map[string]any{{"index": 0, "delta": map[string]string{"content": word + " "}}}})
			fmt.Fprintf(w, "data: %s\n\n", b)
			if f != nil {
				f.Flush()
			}
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}
}
