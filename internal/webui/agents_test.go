// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/agents"
	"github.com/phorepoc/cloud-companion/internal/store"
)

type agentsRig struct {
	t            *testing.T
	st           *store.Store
	owner, phone *fakeDevice
	srv          *httptest.Server
	mu           sync.Mutex
	kinds        []string
	log          *bytes.Buffer
}

func newAgentsRig(t *testing.T) *agentsRig {
	st := store.OpenTest(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			io.WriteString(w, `{"data":[{"id":"small"}]}`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "break") {
			w.WriteHeader(500)
			io.WriteString(w, `{"error":{"message":"secret-of-the-service"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"an answer"},"finish_reason":"stop"}]}`+"\n\n")
	}))
	t.Cleanup(up.Close)
	r := &agentsRig{t: t, st: st, log: &bytes.Buffer{}}
	a := newAuth(st)
	ai := newAIAPI(a, st, nil)
	ai.env = func(k string) string { return map[string]string{"PHECLOUD_AI_OLLAMA_URL": up.URL}[k] }
	e := agents.New(st, ai.gw, func(kind string, _ map[string]any) {
		r.mu.Lock()
		r.kinds = append(r.kinds, kind)
		r.mu.Unlock()
	}, slog.New(slog.NewTextHandler(r.log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(e.Close)
	mux := newRouter(a)
	(&agentsAPI{a: a, st: st, e: e, gw: ai.gw}).routes(mux)
	r.srv = httptest.NewServer(mux)
	t.Cleanup(r.srv.Close)
	oid, okey, _ := st.NewDevice("Laptop", access.Everything())
	pid, pkey, _ := st.NewDevice("Phone", access.Ordinary())
	r.owner, r.phone = &fakeDevice{oid, okey, r.srv}, &fakeDevice{pid, pkey, r.srv}
	return r
}

func (r *agentsRig) ok(method, path string, body any) map[string]any {
	r.t.Helper()
	code, j := r.owner.call(r.t, method, path, body)
	if code != 200 {
		r.t.Fatalf("%s %s: %d %v", method, path, code, j)
	}
	return j
}

// settled waits until nothing goes on in a conversation.
func (r *agentsRig) settled(chat string) []any {
	r.t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		j := r.ok("GET", chat, nil)
		if j["chat"].(map[string]any)["state"] == nil {
			return j["messages"].([]any)
		}
	}
	r.t.Fatal("it never ended")
	return nil
}

func TestAgentsAPI(t *testing.T) {
	r := newAgentsRig(t)
	if j := r.ok("GET", "/phe/agents", nil); len(j["agents"].([]any)) != 0 || len(j["logins"].([]any)) != 0 {
		t.Fatalf("%v", j)
	}
	if j := r.ok("GET", "/phe/agents/models", nil); fmt.Sprint(j["models"]) != "[map[id:local/small name:small service:This server where:On this server]]" {
		t.Fatalf("%v", j)
	}
	if code, j := r.owner.call(t, "POST", "/phe/agents", map[string]any{"model": "local/small"}); code != 400 || j["error"] != "Give the agent a name." {
		t.Fatalf("%d %v", code, j)
	}
	var pic bytes.Buffer
	png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 8, 8)))
	a := r.ok("POST", "/phe/agents", map[string]any{"name": "Ada", "purpose": "Helps", "model": "local/small", "picture": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pic.Bytes())})
	if a["compact"] != true || a["where"] != "On this server" || a["address"] != "agent.ada" || !strings.HasPrefix(a["picture"].(string), "data:image/png;base64,") || len(a["logins"].([]any)) != 0 {
		t.Fatalf("%v", a)
	}
	// what is left out stays
	if a = r.ok("POST", "/phe/agents", map[string]any{"id": a["id"], "compact": false}); a["name"] != "Ada" || a["purpose"] != "Helps" || a["picture"] == nil || a["compact"] != false {
		t.Fatalf("%v", a)
	}
	for _, p := range []string{"data:image/svg+xml;base64,PHN2Zy8+", "x", "https://example.com/a.png"} {
		if code, _ := r.owner.call(t, "POST", "/phe/agents", map[string]any{"id": a["id"], "picture": p}); code != 400 {
			t.Errorf("the picture %q was taken", p)
		}
	}
	id := r.ok("POST", "/phe/agents/chats", map[string]any{"agent": a["id"]})["id"]
	c := fmt.Sprintf("/phe/agents/chats/%v", id)
	r.ok("POST", c+"/send", map[string]any{"text": "Hi, my secret-words"})
	ms := r.settled(c)
	if len(ms) != 2 || ms[1].(map[string]any)["body"] != "an answer" || ms[0].(map[string]any)["via"] != "Laptop" {
		t.Fatalf("%v", ms)
	}
	if j := r.ok("GET", "/phe/agents/chats?q=SECRET-w", nil); len(j["found"].(map[string]any)) != 1 || len(j["chats"].([]any)) != 1 {
		t.Fatalf("%v", j)
	}
	r.ok("POST", c+"/read", map[string]any{})
	r.ok("POST", c+"/send", map[string]any{"text": "break"})
	ms = r.settled(c)
	bad := ms[3].(map[string]any)
	if bad["state"] != "failed" {
		t.Fatalf("%v", bad)
	}
	r.ok("POST", c+"/retry", map[string]any{"message": bad["id"]})
	r.settled(c)
	r.ok("POST", c+"/clear", map[string]any{})
	r.ok("POST", c+"/archive", map[string]any{"on": true})
	if ch := r.ok("GET", c, nil)["chat"].(map[string]any); ch["archived"] != true || len(ch["points"].([]any)) != 1 {
		t.Fatalf("%v", ch)
	}
	for path, want := range map[string]int{c + "/goon": 400, c + "/compact": 400, c + "/dance": 404, "/phe/agents/chats/999/send": 404, "/phe/agents/chats/x/send": 404} {
		if code, _ := r.owner.call(t, "POST", path, map[string]any{"text": "x"}); code != want {
			t.Errorf("%s: %d, want %d", path, code, want)
		}
	}
	g := r.ok("POST", "/phe/agents/chats", map[string]any{"title": "Plans", "members": []any{a["id"]}})["id"]
	r.ok("PUT", fmt.Sprintf("/phe/agents/chats/%v", g), map[string]any{"title": "Trips"})
	if ch := r.ok("GET", fmt.Sprintf("/phe/agents/chats/%v", g), nil)["chat"].(map[string]any); ch["name"] != "Trips" {
		t.Fatalf("%v", ch)
	}
	r.ok("DELETE", c, nil)
	r.ok("DELETE", fmt.Sprintf("/phe/agents/%v", a["id"]), nil)
	if code, _ := r.owner.call(t, "GET", c, nil); code != 404 {
		t.Fatal(code)
	}
	for _, s := range []string{"secret-words", "an answer", "secret-of-the-service"} {
		if strings.Contains(r.log.String(), s) {
			t.Errorf("%q is in the log", s)
		}
	}
}

// Another paired device, and nobody at all, get nothing of the agents, and change nothing.
func TestAgentsAreTheOwnersAlone(t *testing.T) {
	r := newAgentsRig(t)
	a := r.ok("POST", "/phe/agents", map[string]any{"name": "Ada", "model": "local/small"})
	c := fmt.Sprintf("/phe/agents/chats/%v", r.ok("POST", "/phe/agents/chats", map[string]any{"agent": a["id"]})["id"])
	r.ok("POST", c+"/send", map[string]any{"text": "private"})
	r.settled(c)
	for _, q := range [][2]string{{"GET", "/phe/agents"}, {"POST", "/phe/agents"}, {"DELETE", fmt.Sprintf("/phe/agents/%v", a["id"])}, {"GET", "/phe/agents/models"}, {"GET", "/phe/agents/chats"},
		{"GET", "/phe/agents/chats?q=private"}, {"POST", "/phe/agents/chats"}, {"GET", c}, {"PUT", c}, {"DELETE", c}, {"POST", c + "/send"}, {"POST", c + "/stop"}, {"POST", c + "/clear"}, {"POST", c + "/read"}} {
		code, j := r.phone.call(t, q[0], q[1], map[string]any{"text": "x", "name": "x", "model": "local/small", "agent": a["id"]})
		if code != 403 || j["code"] != access.Code || len(j) != 2 {
			t.Errorf("%s %s: a device that is not the owner's got %d %v", q[0], q[1], code, j)
		}
		req, _ := http.NewRequest(q[0], r.srv.URL+q[1], strings.NewReader("{}"))
		if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 403 {
			t.Errorf("%s %s without a signature: %v %v", q[0], q[1], res, err)
		}
	}
	if ms := r.settled(c); len(ms) != 2 {
		t.Fatalf("%v", ms)
	}
}
