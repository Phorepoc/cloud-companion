// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package aigw is Cloud Companion's AI gateway (docs/ai.md): one OpenAI-compatible API (/v1/models, /v1/chat/completions) in
// front of every AI service the owner connected: Ollama servers (this board's own, when the AI models feature is on, and others),
// OpenAI, Nous Portal, Anthropic, OpenRouter and any OpenAI-compatible server. A model's id is its connection's id, a slash and
// the service's own id ("nous/Hermes-4-70B", "local/qwen3:1.7b"), so one list holds them all and a request finds its service.
// The services' keys stay on the server: phones and other clients only ever see the gateway.
//
// OpenAI-style services get the request as it came, with the model renamed, and their answer (streamed or not) is passed back as it
// is. Anthropic is translated to and from its Messages API: its OpenAI-compatible endpoint is documented as a testing aid, "not
// considered a long-term or production-ready solution", so the gateway speaks Messages, which keeps tools, images and streaming
// working as Anthropic supports them.
package aigw

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Kind is the kind of service a connection is.
type Kind string

const (
	Ollama     Kind = "ollama"
	OpenAI     Kind = "openai"
	Nous       Kind = "nous"
	Anthropic  Kind = "anthropic"
	OpenRouter Kind = "openrouter"
	Custom     Kind = "custom" // any server with OpenAI's chat completions (llama.cpp, vLLM, LM Studio, LiteLLM, Open WebUI…)
)

// Preset is what is known about a kind: its name, default address, and whether it takes a key or an address.
type Preset struct {
	Kind        Kind   `json:"kind"`
	Name        string `json:"name"`
	URL         string `json:"url,omitempty"` // the service's own address; empty: the owner gives one
	KeyRequired bool   `json:"keyRequired"`
	KeyAllowed  bool   `json:"keyAllowed"`
	NeedsURL    bool   `json:"needsUrl"`
	Hint        string `json:"hint"`
}

// Presets are the kinds the owner can connect, in the order they are offered.
var Presets = []Preset{
	{Kind: OpenAI, Name: "OpenAI", URL: "https://api.openai.com/v1", KeyRequired: true, KeyAllowed: true, Hint: "An API key from platform.openai.com"},
	{Kind: Anthropic, Name: "Anthropic", URL: "https://api.anthropic.com/v1", KeyRequired: true, KeyAllowed: true, Hint: "An API key from console.anthropic.com"},
	{Kind: Nous, Name: "Nous Portal", URL: "https://inference-api.nousresearch.com/v1", KeyRequired: true, KeyAllowed: true, Hint: "Nous Research's Hermes models; an API key from portal.nousresearch.com"},
	{Kind: OpenRouter, Name: "OpenRouter", URL: "https://openrouter.ai/api/v1", KeyRequired: true, KeyAllowed: true, Hint: "Many providers' models with one key from openrouter.ai"},
	{Kind: Ollama, Name: "Ollama", NeedsURL: true, Hint: "An Ollama server's address, such as http://192.168.1.20:11434; no key"},
	{Kind: Custom, Name: "OpenAI-compatible server", NeedsURL: true, KeyAllowed: true, Hint: "The address up to /v1, such as http://192.168.1.20:8080/v1; a key only if it asks for one"},
}

// PresetOf is the preset of a kind; ok is false for an unknown kind.
func PresetOf(k Kind) (Preset, bool) {
	for _, p := range Presets {
		if p.Kind == k {
			return p, true
		}
	}
	return Preset{}, false
}

// Conn is one connected service. ID is the prefix of its models' ids.
type Conn struct {
	ID      string `json:"id"`
	Kind    Kind   `json:"kind"`
	Name    string `json:"name"`
	URL     string `json:"url,omitempty"` // empty: the preset's
	Key     string `json:"-"`
	Enabled bool   `json:"enabled"`
	Fixed   bool   `json:"fixed,omitempty"` // set by the server's configuration (this board's Ollama): not edited on the page
}

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// Check says what is wrong with a connection, if anything.
func (c Conn) Check() error {
	p, ok := PresetOf(c.Kind)
	if !ok {
		return fmt.Errorf("unknown kind of service %q", c.Kind)
	}
	if !idRe.MatchString(c.ID) {
		return fmt.Errorf("the id %q must be lower-case letters, digits and dashes", c.ID)
	}
	if p.NeedsURL || c.URL != "" {
		u, err := url.Parse(c.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("%s needs an address starting with http:// or https://", p.Name)
		}
	}
	if p.KeyRequired && c.Key == "" {
		return fmt.Errorf("%s needs an API key", p.Name)
	}
	return nil
}

// Base is the address requests go to, without a trailing slash.
func (c Conn) Base() string {
	u := c.URL
	if u == "" {
		p, _ := PresetOf(c.Kind)
		u = p.URL
	}
	return strings.TrimRight(u, "/")
}

// AnthropicVersion is the Messages API version the gateway speaks.
const AnthropicVersion = "2023-06-01"

func (c Conn) headers(h http.Header) {
	h.Set("Content-Type", "application/json")
	h.Set("User-Agent", "CloudCompanion")
	switch c.Kind {
	case Anthropic:
		h.Set("x-api-key", c.Key)
		h.Set("anthropic-version", AnthropicVersion)
	default:
		if c.Key != "" {
			h.Set("Authorization", "Bearer "+c.Key)
		}
	}
	if c.Kind == OpenRouter {
		h.Set("X-Title", "Cloud Companion") // OpenRouter's optional app name, in the owner's own activity there
	}
}

func (c Conn) modelsURL() string {
	if c.Kind == Ollama {
		return c.Base() + "/v1/models" // Ollama's OpenAI-compatible list
	}
	return c.Base() + "/models"
}

func (c Conn) chatURL() string {
	switch c.Kind {
	case Ollama:
		return c.Base() + "/v1/chat/completions"
	case Anthropic:
		return c.Base() + "/messages"
	}
	return c.Base() + "/chat/completions"
}

// Model is one entry of the gateway's list.
type Model struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	OwnedBy string `json:"owned_by"`
	Name    string `json:"name,omitempty"`
	Room    int    `json:"-"` // how many tokens it holds, where its service says so (Gateway.Room)
}

// Status is how a connection answered the last time its models were listed.
type Status struct {
	ID     string `json:"id"`
	Models int    `json:"models"`
	Error  string `json:"error,omitempty"`
}

// Gateway routes requests to the connections Conns gives (read on every request, so a change applies at once).
type Gateway struct {
	Conns func() []Conn
	HC    *http.Client // for the services; no timeout of its own (answers stream), ctx bounds each request
	TTL   time.Duration

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	key    string // the connection as it was listed (a change lists again)
	at     time.Time
	models []Model
	err    error
}

func (g *Gateway) client() *http.Client {
	if g.HC != nil {
		return g.HC
	}
	return http.DefaultClient
}

func (g *Gateway) conns() []Conn {
	var out []Conn
	for _, c := range g.Conns() {
		if c.Enabled && c.Check() == nil {
			out = append(out, c)
		}
	}
	return out
}

// conn is the enabled connection with an id, or nil.
func (g *Gateway) conn(id string) *Conn {
	for _, x := range g.conns() {
		if x.ID == id {
			return &x
		}
	}
	return nil
}

// Models lists every enabled connection's models, each listed at most once a TTL (a minute by default), with how each answered.
func (g *Gateway) Models(ctx context.Context) ([]Model, []Status) {
	cs := g.conns()
	res := make([]cached, len(cs))
	var wg sync.WaitGroup
	for i, c := range cs {
		wg.Add(1)
		go func() { defer wg.Done(); res[i] = g.listed(ctx, c) }()
	}
	wg.Wait()
	var all []Model
	var st []Status
	for i, c := range cs {
		s := Status{ID: c.ID, Models: len(res[i].models)}
		if res[i].err != nil {
			s.Error = res[i].err.Error()
		}
		st = append(st, s)
		all = append(all, res[i].models...)
	}
	return all, st
}

func (g *Gateway) listed(ctx context.Context, c Conn) cached {
	ttl := g.TTL
	if ttl == 0 {
		ttl = time.Minute
	}
	key := string(c.Kind) + "|" + c.Base() + "|" + c.Key
	g.mu.Lock()
	if x, ok := g.cache[c.ID]; ok && x.key == key && time.Since(x.at) < ttl {
		g.mu.Unlock()
		return x
	}
	g.mu.Unlock()
	ms, err := g.List(ctx, c)
	x := cached{key: key, at: time.Now(), models: ms, err: err}
	if err != nil {
		x.at = time.Now().Add(-ttl + 10*time.Second) // a service that failed is asked again soon
	}
	g.mu.Lock()
	if g.cache == nil {
		g.cache = map[string]cached{}
	}
	g.cache[c.ID] = x
	g.mu.Unlock()
	return x
}

// List asks one connection for its models, with the gateway's ids. It is also the connection test.
func (g *Gateway) List(ctx context.Context, c Conn) ([]Model, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.modelsURL(), nil)
	if err != nil {
		return nil, err
	}
	c.headers(req.Header)
	req.Header.Del("Content-Type")
	res, err := g.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("not reachable: %s", shortErr(err))
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode/100 != 2 {
		return nil, upstreamError(res.StatusCode, b)
	}
	var in struct {
		Data []json.RawMessage `json:"data"`
	}
	if json.Unmarshal(b, &in) != nil {
		return nil, errors.New("its model list was not understood")
	}
	var out []Model
	for _, raw := range in.Data {
		var m struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			DisplayName string `json:"display_name"`
		}
		if json.Unmarshal(raw, &m) != nil {
			return nil, errors.New("its model list was not understood")
		}
		if m.ID == "" {
			continue
		}
		name := m.DisplayName
		if name == "" {
			name = m.Name
		}
		out = append(out, Model{ID: c.ID + "/" + m.ID, Object: "model", OwnedBy: c.ID, Name: name, Room: room(raw)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func shortErr(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return err.Error()
}

// upstreamError is a service's failure in a sentence, with its own words when it gave some.
func upstreamError(code int, body []byte) error {
	what := fmt.Sprintf("answered %d", code)
	switch code {
	case 401, 403:
		what = "refused the API key"
	case 404:
		what = "has no such address or model"
	case 429:
		what = "has too many requests or no credit left"
	}
	if m := errorText(body); m != "" {
		return fmt.Errorf("%s: %s", what, m)
	}
	return errors.New(what)
}

func errorText(b []byte) string {
	var o map[string]json.RawMessage
	if json.Unmarshal(b, &o) != nil {
		return ""
	}
	for _, k := range []string{"error", "detail", "message"} {
		raw, ok := o[k]
		if !ok {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) == nil && s != "" {
			return clip(s)
		}
		var inner struct{ Message string }
		if json.Unmarshal(raw, &inner) == nil && inner.Message != "" {
			return clip(inner.Message)
		}
	}
	return ""
}

func clip(s string) string {
	if len(s) > 300 {
		return s[:300]
	}
	return s
}

// Split is a gateway model id's connection id and the service's own model id.
func Split(model string) (conn, upstream string, ok bool) {
	i := strings.IndexByte(model, '/')
	if i <= 0 || i == len(model)-1 {
		return "", "", false
	}
	return model[:i], model[i+1:], true
}

// Chat answers one OpenAI chat completions request (body, already read) on w: it finds the connection by the model's prefix and
// passes the request on, translated for Anthropic. Errors are OpenAI-shaped ({"error":{"message","type"}}).
func (g *Gateway) Chat(w http.ResponseWriter, r *http.Request, body []byte) {
	var req map[string]json.RawMessage
	if json.Unmarshal(body, &req) != nil {
		Fail(w, 400, "invalid_request_error", "the request is not JSON")
		return
	}
	var model string
	json.Unmarshal(req["model"], &model)
	id, upstream, ok := Split(model)
	if !ok {
		Fail(w, 400, "invalid_request_error", "the model must be one of /v1/models, such as \"local/qwen3:1.7b\"")
		return
	}
	c := g.conn(id)
	if c == nil {
		Fail(w, 404, "not_found_error", fmt.Sprintf("no connected service %q", id))
		return
	}
	if c.Kind == Anthropic {
		g.anthropic(w, r, *c, upstream, req)
		return
	}
	m, _ := json.Marshal(upstream)
	req["model"] = m
	out, _ := json.Marshal(req)
	up, err := http.NewRequestWithContext(r.Context(), http.MethodPost, c.chatURL(), bytes.NewReader(out))
	if err != nil {
		Fail(w, 500, "api_error", err.Error())
		return
	}
	c.headers(up.Header)
	if a := r.Header.Get("Accept"); a != "" {
		up.Header.Set("Accept", a)
	}
	res, err := g.client().Do(up)
	if err != nil {
		if r.Context().Err() != nil {
			return // the client went away
		}
		Fail(w, 502, "api_error", c.Name+" is not reachable: "+shortErr(err))
		return
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		code := res.StatusCode
		if code == 401 || code == 403 {
			code = 502 // the service refused the server's key: not the caller's fault, nor a sign-in for it to retry
		}
		Fail(w, code, "api_error", c.Name+" "+upstreamError(res.StatusCode, b).Error())
		return
	}
	for _, h := range []string{"Content-Type", "Cache-Control"} {
		if v := res.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(res.StatusCode)
	copyFlush(w, res.Body)
}

// copyFlush passes a (streamed) answer on as it comes.
func copyFlush(w http.ResponseWriter, r io.Reader) {
	f, _ := w.(http.Flusher)
	buf := make([]byte, 16<<10)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if f != nil {
				f.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

// Fail writes an OpenAI-shaped error.
func Fail(w http.ResponseWriter, code int, typ, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": msg, "type": typ}})
}
