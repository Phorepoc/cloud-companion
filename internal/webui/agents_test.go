// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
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
	owner, phone *fakeDevice // one that can manage, and one that can't
	srv          *httptest.Server
	mu           sync.Mutex
	kinds        []string
	log          *bytes.Buffer
	e            *agents.Engine
	a            *auth
	api          *agentsAPI
	ask          func(w http.ResponseWriter, body string) bool // the service, where a test wants its own answers
}

func newAgentsRig(t *testing.T) *agentsRig {
	st := store.OpenTest(t)
	r := &agentsRig{t: t, st: st, log: &bytes.Buffer{}}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if strings.HasSuffix(q.URL.Path, "/models") {
			io.WriteString(w, `{"data":[{"id":"small"}]}`)
			return
		}
		b, _ := io.ReadAll(q.Body)
		if strings.Contains(string(b), "break") {
			w.WriteHeader(500)
			io.WriteString(w, `{"error":{"message":"secret-of-the-service"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if r.ask != nil && r.ask(w, string(b)) {
			return
		}
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"an answer"},"finish_reason":"stop"}]}`+"\n\n")
	}))
	t.Cleanup(up.Close)
	a := newAuth(st)
	ai := newAIAPI(a, st, nil)
	ai.env = func(k string) string { return map[string]string{"PHECLOUD_AI_OLLAMA_URL": up.URL}[k] }
	e := agents.New(st, ai.gw, func(kind string, _ map[string]any, _ func(access.List) bool) {
		r.mu.Lock()
		r.kinds = append(r.kinds, kind)
		r.mu.Unlock()
	}, slog.New(slog.NewTextHandler(r.log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(e.Close)
	r.e, r.a = e, a
	mux := newRouter(a)
	r.api = &agentsAPI{a: a, st: st, e: e, gw: ai.gw}
	r.api.routes(mux)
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

// A device that may use AI models sees the agents, writes to them and makes groups; one that can manage alone adds, changes and deletes
// them. One with neither gets nothing. A request
// with a v1 header, of a revoked device, with another key or without a signature gets and changes nothing.
func TestWhoMayDoWhatWithAgents(t *testing.T) {
	r := newAgentsRig(t)
	r.st.AddSIPUser("n9")
	a := r.ok("POST", "/phe/agents", map[string]any{"name": "Ada", "model": "local/small", "logins": []string{"n9"}})
	phone := func(method, path string, body any) map[string]any {
		t.Helper()
		code, j := r.phone.call(t, method, path, body)
		if code != 200 {
			t.Fatalf("%s %s: %d %v", method, path, code, j)
		}
		return j
	}
	seen := phone("GET", "/phe/agents", nil)
	if l := seen["agents"].([]any); len(l) != 1 || strings.Contains(fmt.Sprint(seen), "n9") {
		t.Fatalf("%v", seen)
	}
	c := fmt.Sprintf("/phe/agents/chats/%v", phone("POST", "/phe/agents/chats", map[string]any{"agent": a["id"]})["id"])
	phone("POST", c+"/send", map[string]any{"text": "Hello"})
	r.settled(c)
	if ms := phone("GET", c, nil)["messages"].([]any); len(ms) != 2 || ms[0].(map[string]any)["via"] != "Phone" {
		t.Fatalf("%v", ms)
	}
	phone("POST", c+"/send", map[string]any{"text": "break"})
	ms := r.settled(c)
	phone("POST", c+"/retry", map[string]any{"message": ms[3].(map[string]any)["id"]})
	r.settled(c)
	phone("POST", c+"/clear", map[string]any{})
	g := fmt.Sprintf("/phe/agents/chats/%v", phone("POST", "/phe/agents/chats", map[string]any{"members": []any{a["id"]}})["id"])
	phone("PUT", g, map[string]any{"title": "Plans"})
	phone("DELETE", g, nil)

	manage := [][2]string{{"POST", "/phe/agents"}, {"DELETE", fmt.Sprintf("/phe/agents/%v", a["id"])}, {"GET", "/phe/agents/models"}, {"PUT", "/phe/agents/workspace"}}
	all := append([][2]string{{"GET", "/phe/agents"}, {"GET", "/phe/agents/workspace"}, {"GET", "/phe/agents/chats"}, {"GET", "/phe/agents/workspace/chats"}, {"POST", "/phe/agents/workspace/add"}, {"POST", "/phe/agents/workspace/remove"}, {"POST", "/phe/agents/workspace/ask"}, {"GET", "/phe/agents/chats?q=Hello"}, {"POST", "/phe/agents/chats"}, {"GET", c}, {"PUT", c},
		{"DELETE", c}, {"POST", c + "/send"}, {"POST", c + "/stop"}, {"POST", c + "/retry"}, {"POST", c + "/clear"}, {"POST", c + "/read"}}, manage...)
	body := map[string]any{"id": a["id"], "text": "x", "name": "x", "model": "local/small", "agent": a["id"], "logins": []string{}}
	refused := func(who string, code int, j map[string]any, q [2]string) {
		t.Helper()
		if code != 403 || len(j) != 1 && (j["code"] != access.Code || len(j) != 2) {
			t.Errorf("%s %s, %s: %d %v", q[0], q[1], who, code, j)
		}
	}
	for _, q := range manage {
		code, j := r.phone.call(t, q[0], q[1], body)
		refused("not to manage", code, j, q)
	}
	off := access.Ordinary()
	delete(off.Kinds, access.AI)
	oid, okey, _ := r.st.NewDevice("Without", off)
	for _, q := range all {
		code, j := (&fakeDevice{oid, okey, r.srv}).call(t, q[0], q[1], body)
		refused("AI models off", code, j, q)
	}
	off.Manage = true // chooses what an agent is, and doesn't read what is said to it
	mid, mkey, _ := r.st.NewDevice("Manages", off)
	for _, q := range all[2 : len(all)-len(manage)] {
		code, j := (&fakeDevice{mid, mkey, r.srv}).call(t, q[0], q[1], body)
		refused("AI models off, manages", code, j, q)
	}
	if code, j := (&fakeDevice{mid, mkey, r.srv}).call(t, "GET", "/phe/agents", nil); code != 200 || !strings.Contains(fmt.Sprint(j), "n9") {
		t.Errorf("a device that manages: %d %v", code, j)
	}
	r.ok("PUT", "/phe/agents/workspace", map[string]any{"on": true})
	for _, on := range []bool{false, true} { // it switches the workspace, and sees nothing of it
		if code, j := (&fakeDevice{mid, mkey, r.srv}).call(t, "PUT", "/phe/agents/workspace", map[string]any{"on": on}); code != 200 || j["on"] != on || !strings.Contains(fmt.Sprint(j["missing"]), "AI models") {
			t.Errorf("a device that manages: %d %v", code, j)
		}
	}
	if code, j := (&fakeDevice{mid, mkey, r.srv}).call(t, "GET", "/phe/agents/workspace", nil); code != 200 || j["on"] != true || j["chat"] != nil {
		t.Errorf("a device that manages: %d %v", code, j)
	}
	// with a header of its own instead of the device's
	with := func(q [2]string, auth string) (int, map[string]any) {
		raw, _ := json.Marshal(body)
		req, _ := http.NewRequest(q[0], r.srv.URL+q[1], bytes.NewReader(raw))
		if auth != "" {
			req.Header.Set("X-Phe-Auth", auth)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var j map[string]any
		json.NewDecoder(res.Body).Decode(&j)
		return res.StatusCode, j
	}
	v1 := func(d *fakeDevice, q [2]string) string {
		path, _, _ := strings.Cut(q[1], "?")
		head := fmt.Sprintf("%s.%d", d.id, time.Now().Unix())
		m := hmac.New(sha256.New, d.key)
		m.Write([]byte(head + "." + q[0] + " " + path))
		return head + "." + hex.EncodeToString(m.Sum(nil))
	}
	req, _ := http.NewRequest("GET", r.srv.URL+"/phe/agents", nil)
	req.Header.Set("X-Phe-Auth", v1(r.owner, all[0]))
	if _, v2, ok := newAuth(r.st).signed(req); !ok || v2 {
		t.Fatal("the v1 header of this test is not a good one")
	}
	for _, q := range all {
		code, j := with(q, v1(r.owner, q))
		refused("a v1 header", code, j, q)
		code, j = with(q, "")
		refused("no signature", code, j, q)
		code, j = (&fakeDevice{r.owner.id, bytes.Repeat([]byte{7}, 32), r.srv}).call(t, q[0], q[1], body)
		refused("another key", code, j, q)
	}
	if err := r.st.Revoke(r.phone.id); err != nil {
		t.Fatal(err)
	}
	for _, q := range all {
		code, j := r.phone.call(t, q[0], q[1], body)
		refused("a revoked device", code, j, q)
	}
	if ms := r.settled(c); len(ms) != 4 {
		t.Fatalf("%v", ms)
	}
	if l := r.ok("GET", "/phe/agents", nil)["agents"].([]any); len(l) != 1 || l[0].(map[string]any)["name"] != "Ada" || fmt.Sprint(l[0].(map[string]any)["logins"]) != "[n9]" {
		t.Fatalf("%v", l)
	}
}
