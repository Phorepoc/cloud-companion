// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/connectors"
	"github.com/phorepoc/cloud-companion/internal/store"
)

func newAIRig(t *testing.T, env map[string]string) (*fakeDevice, *httptest.Server) {
	// a stand-in for Open WebUI and Ollama: only their health answers
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health", "/api/version":
			w.Write([]byte(`{"status":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(up.Close)
	st := store.OpenTest(t)
	v, err := connectors.OpenVault(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ai := newAIAPI(newAuth(st), st, v)
	ai.env = func(k string) string { return strings.ReplaceAll(env[k], "$UP", up.URL) }
	mux := newRouter(ai.a)
	ai.routes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	id, key, err := st.NewDevice("phone", access.Ordinary())
	if err != nil {
		t.Fatal(err)
	}
	return &fakeDevice{id, key, srv}, srv
}

func TestAINotSet(t *testing.T) {
	phone, srv := newAIRig(t, nil)
	if res, err := http.Get(srv.URL + "/phe/ai"); err != nil || res.StatusCode != 403 {
		t.Fatalf("a device that is not signed in: %v %v", res, err)
	}
	if code, j := phone.call(t, "GET", "/phe/ai", nil); code != 200 || j["configured"] != false {
		t.Fatalf("nothing set: %d %v", code, j)
	}
}

// The board's feature: the phone gets this server's name on port 3000, and Open WebUI answers inside.
func TestAIBoard(t *testing.T) {
	phone, srv := newAIRig(t, map[string]string{"PHECLOUD_AI_KIND": "open-webui", "PHECLOUD_AI_URL": "$UP", "PHECLOUD_AI_PUBLIC_PORT": "3000"})
	code, j := phone.call(t, "GET", "/phe/ai", nil)
	host := strings.Split(strings.TrimPrefix(srv.URL, "http://"), ":")[0]
	if code != 200 || j["configured"] != true || j["kind"] != "open-webui" || j["url"] != "http://"+host+":3000" || j["reachable"] != true {
		t.Fatalf("board: %d %v", code, j)
	}
}

// A server of your own: an Ollama elsewhere, named outright; one that does not answer is said so.
func TestAIOwnServer(t *testing.T) {
	phone, _ := newAIRig(t, map[string]string{"PHECLOUD_AI_KIND": "ollama", "PHECLOUD_AI_URL": "$UP/", "PHECLOUD_AI_PUBLIC_URL": "http://192.168.1.20:11434/"})
	if code, j := phone.call(t, "GET", "/phe/ai", nil); code != 200 || j["kind"] != "ollama" || j["url"] != "http://192.168.1.20:11434" || j["reachable"] != true {
		t.Fatalf("own ollama: %d %v", code, j)
	}
	phone, _ = newAIRig(t, map[string]string{"PHECLOUD_AI_URL": "http://127.0.0.1:1"})
	if code, j := phone.call(t, "GET", "/phe/ai", nil); code != 200 || j["configured"] != true || j["reachable"] != false || j["url"] != "http://127.0.0.1:1" {
		t.Fatalf("not answering: %d %v", code, j)
	}
	phone, _ = newAIRig(t, map[string]string{"PHECLOUD_AI_KIND": "something", "PHECLOUD_AI_URL": "$UP"})
	if _, j := phone.call(t, "GET", "/phe/ai", nil); j["configured"] != false {
		t.Fatalf("an unknown kind: %v", j)
	}
}

// gatewayRig is the AI API with a stand-in OpenAI-style service (one model, key "sk-up") and the board's Ollama (one model):
// an owner device, a phone, and the server.
func gatewayRig(t *testing.T) (owner, phone *fakeDevice, srv *httptest.Server, up *httptest.Server) {
	up = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/nous/") && r.Header.Get("Authorization") != "Bearer sk-up" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"message":"bad key"}}`))
			return
		}
		switch r.URL.Path {
		case "/nous/v1/models":
			w.Write([]byte(`{"data":[{"id":"Hermes-4-70B"}]}`))
		case "/ollama/v1/models":
			w.Write([]byte(`{"data":[{"id":"qwen3:1.7b"}]}`))
		case "/nous/v1/chat/completions", "/ollama/v1/chat/completions":
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			w.Header().Set("Content-Type", "text/event-stream")
			w.Write([]byte(`data: {"choices":[{"delta":{"content":"` + in["model"].(string) + `"}}]}` + "\n\ndata: [DONE]\n\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(up.Close)
	st := store.OpenTest(t)
	v, err := connectors.OpenVault(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ai := newAIAPI(newAuth(st), st, v)
	env := map[string]string{"PHECLOUD_AI_OLLAMA_URL": up.URL + "/ollama", "PHECLOUD_AI_GATEWAY_KEY": "sk-board-owui"}
	ai.env = func(k string) string { return env[k] }
	mux := newRouter(ai.a)
	ai.routes(mux)
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	oid, okey, _ := st.NewDevice("owner", access.Everything())
	pid, pkey, _ := st.NewDevice("phone", access.Ordinary())
	return &fakeDevice{oid, okey, srv}, &fakeDevice{pid, pkey, srv}, srv, up
}

func bearer(t *testing.T, srv *httptest.Server, method, path, key, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestAIGateway(t *testing.T) {
	owner, phone, srv, up := gatewayRig(t)

	// the board's Ollama is there from the start; the phone is told about the gateway
	if code, j := phone.call(t, "GET", "/phe/ai", nil); code != 200 || j["configured"] != true || j["gateway"] == nil {
		t.Fatalf("phe/ai: %d %v", code, j)
	}
	// the owner connects Nous Portal: a wrong key is refused before it is kept
	if code, j := owner.call(t, "POST", "/phe/ai/connections", map[string]any{"kind": "nous", "url": up.URL + "/nous/v1", "key": "sk-wrong", "enabled": true}); code != 400 ||
		!strings.Contains(j["error"].(string), "refused the API key") {
		t.Fatalf("wrong key: %d %v", code, j)
	}
	code, j := owner.call(t, "POST", "/phe/ai/connections", map[string]any{"kind": "nous", "url": up.URL + "/nous/v1", "key": "sk-up", "enabled": true})
	if code != 200 || j["id"] != "nous" || j["hasKey"] != true {
		t.Fatalf("nous: %d %v", code, j)
	}
	// editing without a key keeps the saved one; the key is never shown
	if code, j := owner.call(t, "POST", "/phe/ai/connections", map[string]any{"id": "nous", "name": "Hermes", "url": up.URL + "/nous/v1", "enabled": true}); code != 200 || j["name"] != "Hermes" || j["hasKey"] != true {
		t.Fatalf("edit: %d %v", code, j)
	}
	if code, j := owner.call(t, "GET", "/phe/ai/connections", nil); code != 200 || strings.Contains(fmt.Sprint(j), "sk-up") || len(j["connections"].([]any)) != 2 {
		t.Fatalf("list: %d %v", code, j)
	}
	// a phone (signed) lists every service's models and chats through the gateway
	_, j = phone.call(t, "GET", "/phe/ai/v1/models", nil)
	if fmt.Sprint(j["data"]) == "" || !strings.Contains(fmt.Sprint(j["data"]), "local/qwen3:1.7b") || !strings.Contains(fmt.Sprint(j["data"]), "nous/Hermes-4-70B") {
		t.Fatalf("models: %v", j)
	}
	// the board's Open WebUI with its key; nobody else
	code2, body := bearer(t, srv, "POST", "/phe/ai/v1/chat/completions", "sk-board-owui", `{"model":"nous/Hermes-4-70B","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code2 != 200 || !strings.Contains(body, `"content":"Hermes-4-70B"`) {
		t.Fatalf("chat: %d %s", code2, body)
	}
	if code2, _ := bearer(t, srv, "GET", "/phe/ai/v1/models", "", ""); code2 != 401 {
		t.Fatalf("no key: %d", code2)
	}
	if code2, _ := bearer(t, srv, "GET", "/phe/ai/v1/models", "sk-nope", ""); code2 != 401 {
		t.Fatalf("wrong key: %d", code2)
	}
	// a phone is not the owner
	if code, _ := phone.call(t, "GET", "/phe/ai/connections", nil); code != 403 {
		t.Fatalf("phone as owner: %d", code)
	}
	// the server's own Ollama cannot be removed here; Nous can
	if code, _ := owner.call(t, "DELETE", "/phe/ai/connections/local", nil); code != 404 {
		t.Fatalf("remove local: %d", code)
	}
	if code, _ := owner.call(t, "DELETE", "/phe/ai/connections/nous", nil); code != 200 {
		t.Fatalf("remove nous: %d", code)
	}
}

func TestAIGatewayKeys(t *testing.T) {
	owner, _, srv, _ := gatewayRig(t)
	code, j := owner.call(t, "POST", "/phe/ai/keys", map[string]any{"name": "Laptop"})
	key, _ := j["key"].(string)
	if code != 200 || !strings.HasPrefix(key, "sk-phe-") {
		t.Fatalf("new key: %d %v", code, j)
	}
	if c, _ := bearer(t, srv, "GET", "/phe/ai/v1/models", key, ""); c != 200 {
		t.Fatalf("with the key: %d", c)
	}
	_, j = owner.call(t, "GET", "/phe/ai/keys", nil)
	ks := j["keys"].([]any)
	if len(ks) != 1 || strings.Contains(fmt.Sprint(ks), key) || ks[0].(map[string]any)["last4"] != key[len(key)-4:] {
		t.Fatalf("keys: %v", ks)
	}
	if c, _ := owner.call(t, "DELETE", "/phe/ai/keys/"+ks[0].(map[string]any)["id"].(string), nil); c != 200 {
		t.Fatalf("revoke: %d", c)
	}
	if c, _ := bearer(t, srv, "GET", "/phe/ai/v1/models", key, ""); c != 401 {
		t.Fatalf("revoked key: %d", c)
	}
}
