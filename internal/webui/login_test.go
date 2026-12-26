// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/connectors"
	"github.com/phorepoc/cloud-companion/internal/store"
)

type loginRig struct {
	st     *store.Store
	a      *auth
	mux    *router
	srv    *httptest.Server
	laptop *fakeDevice
	clock  time.Time
}

func newLoginRig(t *testing.T) *loginRig {
	t.Setenv("PHECLOUD_REMOTE_ACCESS", "")
	t.Setenv("PHECLOUD_PUBLIC_URL", "")
	g := &loginRig{st: store.OpenTest(t), clock: time.Unix(1_800_000_000, 0)}
	g.a = newAuth(g.st)
	g.a.lg.now = func() time.Time { return g.clock }
	g.mux = newRouter(g.a)
	g.a.routes(g.mux)
	g.a.loginRoutes(g.mux)
	g.srv = httptest.NewServer(g.mux)
	t.Cleanup(g.srv.Close)
	id, key, _ := g.st.NewDevice("owner's laptop", access.Everything())
	g.laptop = &fakeDevice{id, key, g.srv}
	return g
}

// post sends an unsigned JSON request (a browser that is not signed in).
func (g *loginRig) post(t *testing.T, path string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	res, err := http.Post(g.srv.URL+path, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// the code an authenticator app shows for the secret, at the rig's clock plus d steps
func (g *loginRig) code(secret string, d int64) string {
	s, _ := b32.DecodeString(secret)
	return hotp(s, g.clock.Unix()/30+d)
}

func (g *loginRig) setPassword(t *testing.T) {
	t.Helper()
	if c, j := g.laptop.call(t, "POST", "/auth/password", map[string]any{"username": "Kim", "password": "a long password"}); c != 200 || j["username"] != "kim" {
		t.Fatalf("set the password: %d %v", c, j)
	}
}

func TestPasswordLogin(t *testing.T) {
	g := newLoginRig(t)
	if c, j := g.post(t, "/auth/login", map[string]any{"username": "kim", "password": "a long password"}); c != 401 {
		t.Fatalf("no password yet: %d %v", c, j)
	}
	if c, _ := g.post(t, "/auth/password", map[string]any{"username": "kim", "password": "a long password"}); c != 403 {
		t.Fatal("an unsigned browser set the password")
	}
	g.setPassword(t)
	_, wrongPw := g.post(t, "/auth/login", map[string]any{"username": "kim", "password": "not the password"})
	c, wrongName := g.post(t, "/auth/login", map[string]any{"username": "lee", "password": "a long password"})
	if c != 401 || wrongPw["error"] != wrongName["error"] {
		t.Fatalf("a wrong name must look like a wrong password: %v / %v", wrongPw, wrongName)
	}
	c, j := g.post(t, "/auth/login", map[string]any{"username": " KIM ", "password": "a long password", "name": "Phone"})
	if c != 200 || j["dev"] == nil || j["key"] == nil || j["second"] != nil {
		t.Fatalf("the sign-in: %d %v", c, j)
	}
	if _, l, err := g.st.Key(j["dev"].(string)); err != nil || !l.Same(access.Everything()) || g.st.DeviceName(j["dev"].(string)) != "Phone" {
		t.Fatal("the sign-in must end with a device that can manage, as a passkey's does")
	}
	res, _ := http.Get(g.srv.URL + "/auth/status")
	var st map[string]any
	json.NewDecoder(res.Body).Decode(&st)
	res.Body.Close()
	if st["password"] != true || st["required"] != false {
		t.Fatalf("status: %v", st)
	}
}

// Wrong passwords for a name make that name wait, longer each time; an unknown name is treated the same.
func TestLoginBackoff(t *testing.T) {
	g := newLoginRig(t)
	g.setPassword(t)
	for _, name := range []string{"kim", "nobody"} {
		for i := 0; i < freeFailures; i++ {
			if c, _ := g.post(t, "/auth/login", map[string]any{"username": name, "password": "wrong password"}); c != 401 {
				t.Fatalf("%s try %d: %d", name, i, c)
			}
		}
		g.a.mu.Lock()
		g.a.fail = map[string][]time.Time{} // the per-address limit is another test's; here the name's own wait
		g.a.mu.Unlock()
		if c, j := g.post(t, "/auth/login", map[string]any{"username": name, "password": "a long password"}); c != 429 || !strings.Contains(j["error"].(string), "Wait") {
			t.Fatalf("%s must wait, even with the right password: %d %v", name, c, j)
		}
	}
	g.clock = g.clock.Add(2 * time.Second)
	if c, _ := g.post(t, "/auth/login", map[string]any{"username": "kim", "password": "wrong password"}); c != 401 {
		t.Fatal("after the wait a try is allowed")
	}
	if c, _ := g.post(t, "/auth/login", map[string]any{"username": "kim", "password": "a long password"}); c != 429 {
		t.Fatal("the wait grows")
	}
	g.clock = g.clock.Add(3 * time.Second)
	if c, j := g.post(t, "/auth/login", map[string]any{"username": "kim", "password": "a long password"}); c != 200 {
		t.Fatalf("after the longer wait: %d %v", c, j)
	}
	if g.a.lg.wait("kim") != 0 {
		t.Fatal("a success clears the name's failures")
	}
	// the address limit: 8 failures a minute from one address, whatever the name
	for i := 0; i < 8; i++ {
		g.post(t, "/auth/login", map[string]any{"username": "x" + string(rune('a'+i)), "password": "wrong password"})
	}
	if c, _ := g.post(t, "/auth/login", map[string]any{"username": "kim", "password": "a long password"}); c != 429 {
		t.Fatal("the address limit")
	}
}

func TestTOTP(t *testing.T) {
	g := newLoginRig(t)
	v, _ := connectors.OpenVault(t.TempDir())
	g.a.lg.seal = v
	if c, _ := g.laptop.call(t, "POST", "/auth/totp/begin", map[string]any{}); c != 409 {
		t.Fatal("an authenticator before a password")
	}
	g.setPassword(t)
	c, j := g.laptop.call(t, "POST", "/auth/totp/begin", map[string]any{})
	secret, _ := j["secret"].(string)
	if c != 200 || len(secret) != 32 || !strings.HasPrefix(j["qr"].(string), "data:image/png;base64,") || !strings.Contains(j["uri"].(string), "secret="+secret) {
		t.Fatalf("begin: %d %v", c, j)
	}
	if c, _ := g.laptop.call(t, "POST", "/auth/totp/confirm", map[string]any{"code": "000000"}); c != 400 {
		t.Fatal("a wrong first code")
	}
	if c, j := g.laptop.call(t, "POST", "/auth/totp/confirm", map[string]any{"code": g.code(secret, 0)}); c != 200 {
		t.Fatalf("confirm: %d %v", c, j)
	}
	raw, _ := b32.DecodeString(secret)
	if stored := g.st.OwnerTOTP(); len(stored) == 0 || bytes.Contains(stored, raw) || stored[0] != 's' {
		t.Fatal("the secret must be stored sealed")
	}
	_, s := g.laptop.call(t, "GET", "/auth/settings", nil)
	if s["totp"] != true || s["username"] != "kim" || strings.Contains(func() string { b, _ := json.Marshal(s); return string(b) }(), secret) {
		t.Fatalf("settings: %v", s)
	}

	c, j = g.post(t, "/auth/login", map[string]any{"username": "kim", "password": "a long password"})
	tk, _ := j["ticket"].(string)
	if c != 200 || j["second"] != true || j["totp"] != true || j["dev"] != nil || tk == "" {
		t.Fatalf("the password alone must not sign in once an authenticator is set: %d %v", c, j)
	}
	if c, _ := g.post(t, "/auth/login/totp", map[string]any{"ticket": tk, "code": g.code(secret, 0)}); c != 401 {
		t.Fatal("a code already used (at the confirmation) must not work again")
	}
	if c, _ := g.post(t, "/auth/login/totp", map[string]any{"ticket": "nope", "code": g.code(secret, 1)}); c != 400 {
		t.Fatal("no ticket")
	}
	c, j = g.post(t, "/auth/login/totp", map[string]any{"ticket": tk, "code": g.code(secret, 1), "name": "Tablet"})
	if c != 200 || j["dev"] == nil {
		t.Fatalf("the second step: %d %v", c, j)
	}
	if c, _ := g.post(t, "/auth/login/totp", map[string]any{"ticket": tk, "code": g.code(secret, 1)}); c != 400 {
		t.Fatal("a ticket is good for one sign-in")
	}
	// the new device passed a second step just now: it may change the password without the old one
	dev := &fakeDevice{j["dev"].(string), hexKey(t, j["key"].(string)), g.srv}
	if c, j := dev.call(t, "POST", "/auth/password", map[string]any{"username": "kim", "password": "a newer password"}); c != 200 {
		t.Fatalf("a fresh second step: %d %v", c, j)
	}
	g.clock = g.clock.Add(freshFor + time.Minute)
	if c, _ := dev.call(t, "POST", "/auth/password", map[string]any{"username": "kim", "password": "a third password"}); c != 403 {
		t.Fatal("not fresh any more: the current password or a code is needed")
	}
	if c, _ := g.laptop.call(t, "POST", "/auth/password", map[string]any{"username": "kim", "password": "a third password", "current": "a long password"}); c != 403 {
		t.Fatal("an old password")
	}
	if c, _ := g.laptop.call(t, "POST", "/auth/password", map[string]any{"username": "kim", "password": "a third password", "code": g.code(secret, 0)}); c != 200 {
		t.Fatal("a code proves it")
	}
	// remove it: refused while remote with no passkey, allowed at home
	t.Setenv("PHECLOUD_REMOTE_ACCESS", "on")
	if c, _ := g.laptop.call(t, "POST", "/auth/totp/remove", map[string]any{"current": "a third password"}); c != 409 {
		t.Fatal("the last second step removed while reachable from outside")
	}
	t.Setenv("PHECLOUD_REMOTE_ACCESS", "")
	if c, _ := g.laptop.call(t, "POST", "/auth/totp/remove", map[string]any{"current": "wrong one"}); c != 403 {
		t.Fatal("removed without proof")
	}
	if c, _ := g.laptop.call(t, "POST", "/auth/totp/remove", map[string]any{"current": "a third password"}); c != 200 || g.st.OwnerLogin().HasTOTP {
		t.Fatal("remove")
	}
}

// Reachable from outside: the password alone is never enough.
func TestSecondStepRequiredWhenRemote(t *testing.T) {
	g := newLoginRig(t)
	g.setPassword(t)
	login := func(remoteAddr string) (int, map[string]any) {
		r := httptest.NewRequest("POST", "http://cloud.example.org/auth/login", strings.NewReader(`{"username":"kim","password":"a long password"}`))
		r.RemoteAddr = remoteAddr
		w := httptest.NewRecorder()
		g.mux.ServeHTTP(w, r)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	if c, j := login("192.168.1.20:5000"); c != 200 || j["dev"] == nil {
		t.Fatalf("at home, no second step set: %d %v", c, j)
	}
	if c, j := login("203.0.113.9:5000"); c != 403 || j["dev"] != nil {
		t.Fatalf("from a public address with no second step: %d %v", c, j)
	}
	g.st.SetSetting("remote_access", "on")
	if c, _ := login("192.168.1.20:5000"); c != 403 {
		t.Fatal("remote access switched on: required from home too")
	}
	g.st.SetSetting("remote_access", "")
	t.Setenv("PHECLOUD_PUBLIC_URL", "https://cloud.example.org")
	if c, _ := login("192.168.1.20:5000"); c != 403 {
		t.Fatal("a public address for the server")
	}
	t.Setenv("PHECLOUD_PUBLIC_URL", "https://cloud.home.arpa")
	if c, _ := login("192.168.1.20:5000"); c != 200 {
		t.Fatal("a home-only name is not remote")
	}
	// with an authenticator: a ticket instead
	g.a.lg.mu.Lock()
	g.a.lg.enrol[g.laptop.id] = enrolment{secret: []byte("12345678901234567890"), exp: g.clock.Add(time.Minute)}
	g.a.lg.mu.Unlock()
	if c, _ := g.laptop.call(t, "POST", "/auth/totp/confirm", map[string]any{"code": hotp([]byte("12345678901234567890"), g.clock.Unix()/30)}); c != 200 {
		t.Fatal("confirm")
	}
	if c, j := login("203.0.113.9:5000"); c != 200 || j["second"] != true || j["totp"] != true {
		t.Fatalf("remote with an authenticator: %d %v", c, j)
	}
}

func TestLocalName(t *testing.T) {
	for h, want := range map[string]bool{"127.0.0.1": true, "::1": true, "10.1.2.3": true, "fd00::1": true, "100.100.1.1": false, "203.0.113.9": false,
		"localhost": true, "cloud-companion.local": true, "box": true, "cloud.example.org": false, "[2001:db8::1]": false} {
		if localName(h) != want {
			t.Errorf("%s: want %v", h, want)
		}
	}
}

// RFC 6238's SHA-1 test vectors (8 digits there; the last 6 here).
func TestHOTPVectors(t *testing.T) {
	sec := []byte("12345678901234567890")
	for ts, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		if got := hotp(sec, ts/30); got != want {
			t.Errorf("%d: %s want %s", ts, got, want)
		}
	}
}

func hexKey(t *testing.T, s string) []byte {
	t.Helper()
	k, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return k
}
