// SPDX-License-Identifier: AGPL-3.0-only
package host

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// fakeOpenWebUI is Open WebUI's sign-in and its admin's user update, with one admin account (answers as v0.14.2 gives them).
type fakeOpenWebUI struct {
	mu              sync.Mutex
	email, password string
	changes         int
}

func (f *fakeOpenWebUI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.Method == "POST" && r.URL.Path == "/api/v1/auths/signin":
		var b struct{ Email, Password string }
		json.NewDecoder(r.Body).Decode(&b)
		if b.Email != f.email || b.Password != f.password {
			http.Error(w, `{"detail":"The email or password provided is incorrect."}`, http.StatusBadRequest)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"token": "t-" + f.password, "token_type": "Bearer", "id": "u1", "role": "admin"})
	case r.Header.Get("Authorization") != "Bearer t-"+f.password:
		http.Error(w, `{"detail":"Not authenticated"}`, http.StatusUnauthorized)
	case r.Method == "POST" && r.URL.Path == "/api/v1/users/u1/update":
		var b struct{ Email, Password string }
		json.NewDecoder(r.Body).Decode(&b)
		f.email, f.password, f.changes = b.Email, b.Password, f.changes+1
		json.NewEncoder(w).Encode(map[string]string{"id": "u1", "email": b.Email})
	default:
		http.NotFound(w, r)
	}
}

func TestOpenWebUIAdminCanChange(t *testing.T) {
	d := &fakeDocker{}
	m, srv := newTestManager(t, d)
	o := &fakeOpenWebUI{email: "me@example.com", password: "first-password-12"}
	ws := httptest.NewServer(o)
	defer ws.Close()
	m.OpenWebUI = ws.URL

	set := func(email, pw string) map[string]any {
		b, _ := json.Marshal(map[string]any{"settings": map[string]string{"email": email, "password": pw}})
		code, j := call(t, srv, "POST", "/v1/features/open-webui", string(b))
		if code != http.StatusAccepted {
			return map[string]any{"state": "refused", "code": code, "reply": j}
		}
		return waitJob(t, srv, j["id"])
	}
	if st := set("me@example.com", "first-password-12"); st["state"] != "done" || o.changes != 0 {
		t.Fatalf("install: %v (%d changes)", st, o.changes)
	}
	if st := set("me@example.com", "short"); st["state"] != "refused" {
		t.Errorf("a password under 12 characters was taken: %v", st)
	}
	// a new password, then a new email, reach Open WebUI, signed in with the ones before
	if st := set("me@example.com", "second-password-12"); st["state"] != "done" || o.password != "second-password-12" || o.changes != 1 {
		t.Fatalf("password: %v; open webui has %q after %d changes", st, o.password, o.changes)
	}
	if st := set("new@example.org", ""); st["state"] != "done" || o.email != "new@example.org" || o.password != "second-password-12" {
		t.Fatalf("email with the password kept: %v; open webui has %q %q", st, o.email, o.password)
	}
	if f := m.state.Features["open-webui"]; f["email"] != "new@example.org" || f["password"] != "second-password-12" {
		t.Errorf("saved: %v", f)
	}
	// changed in Open WebUI itself: refused, and the saved ones stay
	o.mu.Lock()
	o.password = "set-in-open-webui-12"
	o.mu.Unlock()
	if st := set("new@example.org", "third-password-12"); st["state"] != "failed" || m.state.Features["open-webui"]["password"] != "second-password-12" {
		t.Errorf("a change Open WebUI refused was kept: %v", st)
	}
}
