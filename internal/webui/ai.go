// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

// AI (docs/ai.md): Cloud Companion's AI gateway (internal/aigw), one OpenAI-compatible API in front of the AI services the owner
// connected (Ollama servers, this board's own among them; OpenAI, Anthropic, Nous Portal, OpenRouter, any OpenAI-compatible
// server). The services' keys are sealed in the database and never leave the server.
//
//	GET  /phe/ai/v1/models, POST /phe/ai/v1/chat/completions   a paired device (signed) or a gateway API key (Bearer)
//	GET  /phe/ai                                                (signed device) where the AI is: {configured, gateway, …}
//	GET  /phe/ai/connections, POST /phe/ai/connections, DELETE /phe/ai/connections/{id}, POST /phe/ai/connections/{id}/test
//	GET  /phe/ai/keys, POST /phe/ai/keys, DELETE /phe/ai/keys/{id}       (owner) API keys for other clients
//
// The environment adds what the board's features set up: PHECLOUD_AI_OLLAMA_URL, this board's Ollama (the AI models feature), as the
// connection "local"; PHECLOUD_AI_GATEWAY_KEY, a key the board's Open WebUI uses to reach the gateway. A server that runs its own
// Open WebUI or Ollama elsewhere may still name it with PHECLOUD_AI_URL, PHECLOUD_AI_KIND and PHECLOUD_AI_PUBLIC_URL (or
// PHECLOUD_AI_PUBLIC_PORT): /phe/ai tells phones about it as before.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/phorepoc/cloud-companion/internal/aigw"
	"github.com/phorepoc/cloud-companion/internal/connectors"
	"github.com/phorepoc/cloud-companion/internal/store"
)

const (
	aiConnsSetting  = "ai.connections"
	aiKeySetting    = "ai.key." // + connection id: its sealed API key (hex)
	aiAPIKeySetting = "ai.apikeys"
	aiMaxBody       = 16 << 20 // a chat with pictures
)

type aiAPI struct {
	a   *auth
	st  *store.Store
	v   *connectors.Vault // seals the services' keys; nil: only keyless services (Ollama) can be connected
	env func(string) string
	hc  *http.Client
	gw  *aigw.Gateway
	mu  sync.Mutex // the connections and API keys settings, read and written whole
}

func newAIAPI(a *auth, st *store.Store, v *connectors.Vault) *aiAPI {
	ai := &aiAPI{a: a, st: st, v: v, env: os.Getenv, hc: &http.Client{Timeout: 3 * time.Second}}
	ai.gw = &aigw.Gateway{Conns: ai.conns, HC: &http.Client{}}
	return ai
}

// health is what each kind answers without an account.
var aiHealth = map[string]string{"open-webui": "/health", "ollama": "/api/version"}

func (ai *aiAPI) kind() string {
	k := strings.ToLower(strings.TrimSpace(ai.env("PHECLOUD_AI_KIND")))
	if k == "" {
		return "open-webui"
	}
	return k
}

// public is the address a phone uses for a server named by the environment, as open() does for Portainer: on a board, this
// server's name on the feature's port.
func (ai *aiAPI) public(r *http.Request) string {
	if u := ai.env("PHECLOUD_AI_PUBLIC_URL"); u != "" {
		return strings.TrimRight(u, "/")
	}
	if p := ai.env("PHECLOUD_AI_PUBLIC_PORT"); p != "" {
		h := infoOf(r).Host
		if hh, _, err := net.SplitHostPort(h); err == nil {
			h = hh
		}
		if strings.Contains(h, ":") {
			h = "[" + h + "]"
		}
		return "http://" + h + ":" + p // Open WebUI on a board has no certificate of its own
	}
	return strings.TrimRight(ai.env("PHECLOUD_AI_URL"), "/")
}

func (ai *aiAPI) reachable(ctx context.Context) bool {
	u := strings.TrimRight(ai.env("PHECLOUD_AI_URL"), "/")
	if u == "" {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u+aiHealth[ai.kind()], nil)
	if err != nil {
		return false
	}
	res, err := ai.hc.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode/100 == 2
}

// saved are the connections the owner made, keys unsealed.
func (ai *aiAPI) saved() []aigw.Conn {
	var cs []aigw.Conn
	json.Unmarshal([]byte(ai.st.Setting(aiConnsSetting)), &cs)
	for i := range cs {
		cs[i].Fixed = false
		if ai.v == nil {
			continue
		}
		if b, err := hex.DecodeString(ai.st.Setting(aiKeySetting + cs[i].ID)); err == nil && len(b) > 0 {
			if k, err := ai.v.Open(b); err == nil {
				cs[i].Key = string(k)
			}
		}
	}
	return cs
}

// conns are every connection: the environment's first, then the owner's.
func (ai *aiAPI) conns() []aigw.Conn {
	var cs []aigw.Conn
	if u := strings.TrimSpace(ai.env("PHECLOUD_AI_OLLAMA_URL")); u != "" {
		cs = append(cs, aigw.Conn{ID: "local", Kind: aigw.Ollama, Name: "This server", URL: u, Enabled: true, Fixed: true})
	}
	for _, c := range ai.saved() {
		if !slices.ContainsFunc(cs, func(x aigw.Conn) bool { return x.ID == c.ID }) {
			cs = append(cs, c)
		}
	}
	return cs
}

func (ai *aiAPI) store(cs []aigw.Conn) error {
	b, _ := json.Marshal(cs)
	return ai.st.SetSetting(aiConnsSetting, string(b))
}

type aiAPIKey struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Hash    string `json:"hash,omitempty"`
	Last4   string `json:"last4"`
	Created int64  `json:"created"`
}

func (ai *aiAPI) apiKeys() []aiAPIKey {
	var ks []aiAPIKey
	json.Unmarshal([]byte(ai.st.Setting(aiAPIKeySetting)), &ks)
	return ks
}

func hashKey(k string) string {
	h := sha256.Sum256([]byte(k))
	return hex.EncodeToString(h[:])
}

// caller checks a gateway request: a paired device's signature, or an API key (the owner's, or the board Open WebUI's).
func (ai *aiAPI) caller(r *http.Request) bool {
	if k, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && k != "" {
		h := hashKey(k)
		if g := ai.env("PHECLOUD_AI_GATEWAY_KEY"); g != "" && subtle.ConstantTimeCompare([]byte(h), []byte(hashKey(g))) == 1 {
			return true
		}
		for _, x := range ai.apiKeys() {
			if subtle.ConstantTimeCompare([]byte(h), []byte(x.Hash)) == 1 {
				return true
			}
		}
		return false
	}
	_, _, ok := ai.a.signedDevice(r)
	return ok
}

// gatewayInfo is what /phe/ai says of the gateway: where it is, and which services it reaches (names only).
func (ai *aiAPI) gatewayInfo(r *http.Request) map[string]any {
	var ps []map[string]string
	for _, c := range ai.conns() {
		if c.Enabled && c.Check() == nil {
			ps = append(ps, map[string]string{"id": c.ID, "kind": string(c.Kind), "name": c.Name})
		}
	}
	if len(ps) == 0 {
		return nil
	}
	in := infoOf(r)
	scheme := in.Scheme
	if scheme == "" {
		scheme = "http"
	}
	return map[string]any{"path": "/phe/ai/v1", "url": scheme + "://" + in.Host + "/phe/ai/v1", "providers": ps}
}

func newID(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// connView is a connection as the page sees it: never its key.
func connView(c aigw.Conn) map[string]any {
	p, _ := aigw.PresetOf(c.Kind)
	return map[string]any{"id": c.ID, "kind": c.Kind, "name": c.Name, "url": c.URL, "defaultUrl": p.URL, "enabled": c.Enabled,
		"hasKey": c.Key != "", "fixed": c.Fixed}
}

func (ai *aiAPI) routes(mux *http.ServeMux) {
	owner := func(w http.ResponseWriter, r *http.Request) bool {
		if !ai.a.adminDevice(r) {
			bad(w, 403, "sign in as the owner")
			return false
		}
		return true
	}
	mux.HandleFunc("GET /phe/ai", func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := ai.a.signedDevice(r); !ok {
			bad(w, 403, "this device is not signed in")
			return
		}
		out := map[string]any{"configured": false}
		k := ai.kind()
		if _, known := aiHealth[k]; known && (ai.env("PHECLOUD_AI_URL") != "" || ai.env("PHECLOUD_AI_PUBLIC_URL") != "") {
			out = map[string]any{"configured": true, "kind": k, "url": ai.public(r), "reachable": ai.reachable(r.Context())}
		}
		if g := ai.gatewayInfo(r); g != nil {
			out["configured"] = true
			out["gateway"] = g
		}
		reply(w, 200, out)
	})

	// the gateway
	mux.HandleFunc("GET /phe/ai/v1/models", func(w http.ResponseWriter, r *http.Request) {
		if !ai.caller(r) {
			aigw.Fail(w, 401, "authentication_error", "sign in with a paired device or a Cloud Companion API key")
			return
		}
		ms, _ := ai.gw.Models(r.Context())
		if ms == nil {
			ms = []aigw.Model{}
		}
		reply(w, 200, map[string]any{"object": "list", "data": ms})
	})
	mux.HandleFunc("POST /phe/ai/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if !ai.caller(r) {
			aigw.Fail(w, 401, "authentication_error", "sign in with a paired device or a Cloud Companion API key")
			return
		}
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, aiMaxBody))
		if err != nil {
			aigw.Fail(w, 413, "invalid_request_error", "the request is too large")
			return
		}
		ai.gw.Chat(w, r, b)
	})

	// the owner's connections
	mux.HandleFunc("GET /phe/ai/connections", func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		_, st := ai.gw.Models(r.Context())
		vs := []map[string]any{}
		for _, c := range ai.conns() {
			v := connView(c)
			for _, s := range st {
				if s.ID == c.ID {
					v["models"], v["error"] = s.Models, s.Error
				}
			}
			vs = append(vs, v)
		}
		reply(w, 200, map[string]any{"connections": vs, "presets": aigw.Presets, "canKeepKeys": ai.v != nil,
			"keys": len(ai.apiKeys()), "openWebUI": ai.env("PHECLOUD_AI_GATEWAY_KEY") != ""})
	})
	mux.HandleFunc("POST /phe/ai/connections", func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		var in struct {
			ID      string    `json:"id"` // empty: a new one
			Kind    aigw.Kind `json:"kind"`
			Name    string    `json:"name"`
			URL     string    `json:"url"`
			Key     string    `json:"key"` // empty: keep the saved one
			Enabled bool      `json:"enabled"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		ai.mu.Lock()
		defer ai.mu.Unlock()
		cs := ai.saved()
		all := ai.conns()
		at := slices.IndexFunc(cs, func(x aigw.Conn) bool { return x.ID == in.ID })
		kind := in.Kind
		if in.ID != "" {
			if at < 0 {
				bad(w, 404, "no such connection (the server's own cannot be changed here)")
				return
			}
			kind = cs[at].Kind // an existing connection keeps its kind: its models' ids stay
		}
		p, ok := aigw.PresetOf(kind)
		if !ok {
			bad(w, 400, "unknown kind of service")
			return
		}
		c := aigw.Conn{ID: in.ID, Kind: kind, Name: strings.TrimSpace(in.Name), URL: strings.TrimRight(strings.TrimSpace(in.URL), "/"), Enabled: in.Enabled}
		if c.ID == "" {
			base := string(kind) // a model's id starts with its connection's: openai/…, nous/…, ollama-2/…
			c.ID = base
			for n := 2; slices.ContainsFunc(all, func(x aigw.Conn) bool { return x.ID == c.ID }); n++ {
				c.ID = fmt.Sprintf("%s-%d", base, n)
			}
		}
		if c.Name == "" {
			c.Name = p.Name
		}
		if c.URL == p.URL {
			c.URL = ""
		}
		c.Key = strings.TrimSpace(in.Key)
		if !p.KeyAllowed {
			c.Key = ""
		} else if c.Key == "" && at >= 0 {
			c.Key = cs[at].Key
		}
		if c.Key != "" && ai.v == nil {
			bad(w, 400, "this server cannot keep API keys (no vault configured)")
			return
		}
		if err := c.Check(); err != nil {
			bad(w, 400, err.Error())
			return
		}
		if c.Enabled { // tried before it is kept: a wrong address or key fails here, not in every chat
			ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
			defer cancel()
			if _, err := ai.gw.List(ctx, c); err != nil {
				bad(w, 400, c.Name+" "+err.Error())
				return
			}
		}
		if c.Key != "" {
			if err := ai.st.SetSetting(aiKeySetting+c.ID, hex.EncodeToString(ai.v.Seal([]byte(c.Key)))); err != nil {
				bad(w, 500, "could not keep the key")
				return
			}
		} else {
			ai.st.SetSetting(aiKeySetting+c.ID, "")
		}
		if at >= 0 {
			cs[at] = c
		} else {
			cs = append(cs, c)
		}
		if err := ai.store(cs); err != nil {
			bad(w, 500, "could not keep the connection")
			return
		}
		reply(w, 200, connView(c))
	})
	mux.HandleFunc("DELETE /phe/ai/connections/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		ai.mu.Lock()
		defer ai.mu.Unlock()
		id := r.PathValue("id")
		cs := ai.saved()
		at := slices.IndexFunc(cs, func(x aigw.Conn) bool { return x.ID == id })
		if at < 0 {
			bad(w, 404, "no such connection")
			return
		}
		ai.st.SetSetting(aiKeySetting+id, "")
		if err := ai.store(slices.Delete(cs, at, at+1)); err != nil {
			bad(w, 500, "could not remove the connection")
			return
		}
		reply(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /phe/ai/connections/{id}/test", func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		id := r.PathValue("id")
		all := ai.conns()
		i := slices.IndexFunc(all, func(x aigw.Conn) bool { return x.ID == id })
		if i < 0 {
			bad(w, 404, "no such connection")
			return
		}
		ms, err := ai.gw.List(r.Context(), all[i])
		if err != nil {
			reply(w, 200, map[string]any{"ok": false, "error": all[i].Name + " " + err.Error()})
			return
		}
		reply(w, 200, map[string]any{"ok": true, "models": len(ms)})
	})

	// API keys for other clients (a desktop app, a script); phones paired with the server need none
	mux.HandleFunc("GET /phe/ai/keys", func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		out := []aiAPIKey{}
		for _, k := range ai.apiKeys() {
			k.Hash = ""
			out = append(out, k)
		}
		reply(w, 200, map[string]any{"keys": out})
	})
	mux.HandleFunc("POST /phe/ai/keys", func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		var in struct {
			Name string `json:"name"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		name := strings.TrimSpace(in.Name)
		if name == "" || len(name) > 60 {
			bad(w, 400, "give the key a name (up to 60 characters)")
			return
		}
		ai.mu.Lock()
		defer ai.mu.Unlock()
		secret := "sk-phe-" + newID(24)
		k := aiAPIKey{ID: newID(6), Name: name, Hash: hashKey(secret), Last4: secret[len(secret)-4:], Created: time.Now().Unix()}
		b, _ := json.Marshal(append(ai.apiKeys(), k))
		if err := ai.st.SetSetting(aiAPIKeySetting, string(b)); err != nil {
			bad(w, 500, "could not keep the key")
			return
		}
		reply(w, 200, map[string]any{"id": k.ID, "name": k.Name, "key": secret}) // shown once: only its hash is kept
	})
	mux.HandleFunc("DELETE /phe/ai/keys/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		ai.mu.Lock()
		defer ai.mu.Unlock()
		ks := ai.apiKeys()
		at := slices.IndexFunc(ks, func(k aiAPIKey) bool { return k.ID == r.PathValue("id") })
		if at < 0 {
			bad(w, 404, "no such key")
			return
		}
		b, _ := json.Marshal(slices.Delete(ks, at, at+1))
		ai.st.SetSetting(aiAPIKeySetting, string(b))
		reply(w, 200, map[string]any{"ok": true})
	})
}
