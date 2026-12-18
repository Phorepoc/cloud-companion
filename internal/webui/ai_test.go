// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
	ai := newAIAPI(newAuth(st))
	ai.env = func(k string) string { return strings.ReplaceAll(env[k], "$UP", up.URL) }
	mux := http.NewServeMux()
	ai.routes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	id, key, err := st.NewDevice("phone", false)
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
