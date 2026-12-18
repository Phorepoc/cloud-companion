// SPDX-License-Identifier: AGPL-3.0-only
package host

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// fakePortainer is Portainer's sign-in and password change, with one admin account.
type fakePortainer struct {
	mu       sync.Mutex
	password string
	changes  int
}

func (f *fakePortainer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.Method == "POST" && r.URL.Path == "/api/auth":
		var b struct{ Username, Password string }
		json.NewDecoder(r.Body).Decode(&b)
		if b.Username != "admin" || b.Password != f.password {
			http.Error(w, `{"message":"Invalid credentials"}`, http.StatusUnprocessableEntity)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"jwt": "jwt-" + f.password})
	case r.Header.Get("Authorization") != "Bearer jwt-"+f.password:
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	case r.Method == "GET" && r.URL.Path == "/api/users":
		json.NewEncoder(w).Encode([]map[string]any{{"Id": 3, "Username": "someone"}, {"Id": 1, "Username": "admin"}})
	case r.Method == "PUT" && r.URL.Path == "/api/users/1/passwd":
		var b struct{ Password, NewPassword string }
		json.NewDecoder(r.Body).Decode(&b)
		if b.Password != f.password {
			http.Error(w, "wrong password", http.StatusForbidden)
			return
		}
		f.password, f.changes = b.NewPassword, f.changes+1
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func TestPortainerPasswordCanChange(t *testing.T) {
	d := &fakeDocker{}
	m, srv := newTestManager(t, d)
	p := &fakePortainer{password: "first-password-12"}
	ps := httptest.NewTLSServer(p)
	defer ps.Close()
	m.Portainer = ps.URL

	set := func(pw string) map[string]any {
		b, _ := json.Marshal(map[string]any{"settings": map[string]string{"password": pw}})
		code, j := call(t, srv, "POST", "/v1/features/portainer", string(b))
		if code != http.StatusAccepted {
			return map[string]any{"state": "refused", "code": code, "reply": j}
		}
		return waitJob(t, srv, j["id"])
	}
	if st := set("first-password-12"); st["state"] != "done" {
		t.Fatalf("install: %v", st)
	}
	if st := set("short"); st["state"] != "refused" {
		t.Errorf("a password Portainer would refuse was taken: %v", st)
	}
	// a new password reaches Portainer, signed in with the one before
	if st := set("second-password-12"); st["state"] != "done" || p.password != "second-password-12" || p.changes != 1 {
		t.Fatalf("change: %v; portainer has %q after %d changes", st, p.password, p.changes)
	}
	if m.state.Features["portainer"]["password"] != "second-password-12" {
		t.Error("the new password wasn't saved")
	}
	// the other settings saved with the secret left empty keep it
	if st := set(""); st["state"] != "done" || m.state.Features["portainer"]["password"] != "second-password-12" {
		t.Errorf("an empty password field replaced the saved one: %v", st)
	}
	// changed in Portainer itself: the change is refused and the saved password stays
	p.mu.Lock()
	p.password = "set-in-portainer-12"
	p.mu.Unlock()
	if st := set("third-password-12"); st["state"] != "failed" || m.state.Features["portainer"]["password"] != "second-password-12" {
		t.Errorf("a change Portainer refused was kept: %v", st)
	}
}
