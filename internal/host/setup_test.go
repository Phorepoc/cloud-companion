// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package host

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// boardDocker is a fake Docker whose phe-cloud health the test sets.
type boardDocker struct {
	fakeDocker
	hmu    sync.Mutex
	health string
	root   []byte // Caddy's root certificate (PEM); nil: not made yet
}

// testRoot is a self-signed certificate (PEM) and its SHA-256 fingerprint.
func testRoot(t *testing.T) ([]byte, string) {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Caddy Local Authority"}, NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(der)
	fp := strings.ToUpper(hex.EncodeToString(sum[:]))
	var parts []string
	for i := 0; i < len(fp); i += 2 {
		parts = append(parts, fp[i:i+2])
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), strings.Join(parts, ":")
}

func (d *boardDocker) Run(ctx context.Context, dir string, args []string, out io.Writer) error {
	if args[0] == "inspect" {
		d.hmu.Lock()
		defer d.hmu.Unlock()
		io.WriteString(out, d.health+"\n")
		return nil
	}
	if args[0] == "exec" && slices.Contains(args, caddyRoot) {
		if d.root == nil {
			return errors.New("no such file")
		}
		out.Write(d.root)
		return nil
	}
	if args[0] == "logs" {
		io.WriteString(out, "panic: the database is locked\n")
		return nil
	}
	return d.fakeDocker.Run(ctx, dir, args, out)
}

func (d *boardDocker) set(h string) { d.hmu.Lock(); d.health = h; d.hmu.Unlock() }

type clock struct{ t time.Time }

func (c *clock) now() time.Time        { return c.t }
func (c *clock) add(d time.Duration)   { c.t = c.t.Add(d) }
func newClient() *http.Client          { j, _ := cookiejar.New(nil); return &http.Client{Jar: j} }
func (c *clock) uptime() time.Duration { return c.t.Sub(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) }

func newSetup(t *testing.T, code string) (*Setup, *boardDocker, *clock, *httptest.Server) {
	t.Helper()
	d := &boardDocker{health: "missing"}
	dir := t.TempDir()
	m := &Manager{Cat: realCatalogue(t), Board: Board{Model: "Raspberry Pi 5", Arch: "arm64", Memory: 8 << 30}, ComposeDir: dir, StateDir: dir, Run: d,
		SSHUser: "cloud", Host: func(ctx context.Context, name string, args ...string) ([]byte, error) { return nil, nil }}
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	ck := &clock{time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)} // a minute after boot
	s := &Setup{M: m, Uptime: ck.uptime, Now: ck.now, Window: 30 * time.Minute, Unhealthy: 5 * time.Minute, HandOver: 10 * time.Minute}
	if code != "" {
		s.CodeFile = filepath.Join(dir, "cloud-setup.txt")
		os.WriteFile(s.CodeFile, []byte("# from Raspberry Pi Imager\ncode="+code+"\n"), 0o644)
	}
	s.Start()
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return s, d, ck, srv
}

func post(t *testing.T, c *http.Client, srv *httptest.Server, path, body string) int {
	t.Helper()
	res, err := c.Post(srv.URL+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func getState(t *testing.T, c *http.Client, srv *httptest.Server) map[string]any {
	t.Helper()
	res, err := c.Get(srv.URL + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSetupFlow(t *testing.T) {
	s, d, ck, srv := newSetup(t, "PINE-APPLE-42")
	owner, stranger, bystander := newClient(), newClient(), newClient()

	st := getState(t, owner, srv)
	if st["phase"] != PhaseSetup || st["unlocked"] != false || st["needsCode"] != true || st["features"] != nil {
		t.Fatalf("first look: %v", st)
	}
	if post(t, stranger, srv, "/api/setup", `{"passphrase":"long enough please"}`) != 403 {
		t.Error("setup without the code")
	}
	if post(t, stranger, srv, "/api/unlock", `{"secret":"WRONG"}`) != 403 {
		t.Error("a wrong code unlocked")
	}
	if post(t, owner, srv, "/api/unlock", `{"secret":"PINE-APPLE-42"}`) != 200 {
		t.Fatal("the right code did not unlock")
	}
	if post(t, bystander, srv, "/api/unlock", `{"secret":"PINE-APPLE-42"}`) != 200 { // someone else with the card's code
		t.Fatal("the right code did not unlock")
	}
	st = getState(t, owner, srv)
	if st["unlocked"] != true || len(st["features"].([]any)) == 0 {
		t.Fatalf("unlocked: %v", st)
	}
	for _, f := range st["features"].([]any) {
		if id := f.(map[string]any)["id"]; id == "core" || id == "tls" {
			t.Errorf("%s is offered in setup", id)
		}
	}
	if post(t, owner, srv, "/api/setup", `{"passphrase":"correct horse battery","features":[],"ssh":{"password":"short"}}`) != 400 {
		t.Error("a short SSH password was taken")
	}
	if post(t, owner, srv, "/api/setup", `{"passphrase":"short","features":[]}`) != 400 {
		t.Error("a short passphrase was taken")
	}
	if post(t, owner, srv, "/api/setup", `{"passphrase":"correct horse battery","features":["signal"],"timeZone":"Not/AZone"}`) != 400 {
		t.Error("a bad time zone was taken")
	}
	if getState(t, owner, srv)["ssh"] != true {
		t.Error("the SSH switch isn't offered on a board that manages SSH")
	}
	if post(t, owner, srv, "/api/setup", `{"passphrase":"correct horse battery","features":["signal"],"timeZone":"Europe/Athens","ssh":{"password":"look inside"}}`) != 202 {
		t.Fatal("setup refused")
	}
	<-s.job.Done()
	if !s.M.SetUp() {
		t.Fatal("not set up")
	}
	if !s.M.SSH().On {
		t.Error("SSH chosen in setup is off")
	}
	if !s.M.On(TLSFeature) || !s.M.On("signal") {
		t.Fatal("HTTPS is not on from setup")
	}
	root, fp := testRoot(t)
	d.root = root
	// done only when Cloud Companion is healthy
	s.Tick(context.Background())
	if s.Phase() != PhaseSetup {
		t.Fatalf("done before Cloud Companion is healthy: %s", s.Phase())
	}
	d.set("healthy")
	s.Tick(context.Background())
	st = getState(t, owner, srv)
	host := strings.TrimPrefix(srv.URL, "http://")
	host = host[:strings.LastIndex(host, ":")]
	code := s.M.Value("core", "first-owner")
	if st["phase"] != PhaseDone || code == "" || st["open"] != "https://"+host+"/#/pair?code="+code || st["fallback"] != "http://"+host+":8080/#/pair?code="+code {
		t.Fatalf("hand-over: %v", st)
	}
	if st["fingerprint"] != fp {
		t.Errorf("fingerprint %v, want %s", st["fingerprint"], fp)
	}
	res, err := stranger.Get(srv.URL + "/api/ca.crt")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !bytes.Equal(b, root) || res.Header.Get("Content-Type") != "application/x-x509-ca-cert" {
		t.Errorf("ca.crt: %d %s %q", res.StatusCode, res.Header.Get("Content-Type"), b)
	}
	if getState(t, stranger, srv)["open"] != nil {
		t.Error("the owner's link was shown to someone without the code")
	}
	if getState(t, bystander, srv)["open"] != nil {
		t.Error("the owner's link was shown to a browser that did not run setup")
	}
	if post(t, stranger, srv, "/api/unlock", `{"secret":"PINE-APPLE-42"}`) != 403 || getState(t, stranger, srv)["open"] != nil {
		t.Error("the page unlocked for someone new once setup was done")
	}
	owned := false
	s.Owned = func() bool { return owned }
	ck.add(11 * time.Minute)
	s.Tick(context.Background())
	if s.Phase() != PhaseDone || getState(t, owner, srv)["open"] == nil {
		t.Fatalf("the link went before anyone paired: %s", s.Phase())
	}
	owned = true
	s.Tick(context.Background())
	if s.Phase() != PhaseOff {
		t.Fatalf("the page stayed: %s", s.Phase())
	}
	// the port stays (HTTPS is on) and sends browsers on to https
	redir := httptest.NewServer(s.withRedirect(s.Handler()))
	defer redir.Close()
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err = noFollow.Get(redir.URL + "/some/page?x=1")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") != "https://"+host+"/some/page?x=1" {
		t.Errorf("port 80 after setup: %d %s", res.StatusCode, res.Header.Get("Location"))
	}

	// recovery: unhealthy for more than 5 minutes
	d.set("unhealthy")
	s.Tick(context.Background())
	ck.add(4 * time.Minute)
	s.Tick(context.Background())
	if s.Phase() != PhaseOff {
		t.Fatal("recovery too early")
	}
	ck.add(2 * time.Minute)
	s.Tick(context.Background())
	if s.Phase() != PhaseRecovery {
		t.Fatalf("no recovery: %s", s.Phase())
	}
	if getState(t, owner, srv)["unlocked"] != false {
		t.Error("the setup's unlock still counts in recovery")
	}
	if post(t, owner, srv, "/api/unlock", `{"secret":"PINE-APPLE-42"}`) != 403 {
		t.Error("the setup code unlocked recovery")
	}
	if post(t, owner, srv, "/api/unlock", `{"secret":"correct horse battery"}`) != 200 {
		t.Fatal("the passphrase did not unlock recovery")
	}
	res, _ = owner.Get(srv.URL + "/api/logs")
	b, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(b), "database is locked") {
		t.Errorf("logs: %s", b)
	}
	if post(t, owner, srv, "/api/retry", "") != 202 {
		t.Fatal("retry refused")
	}
	<-s.job.Done()
	d.set("healthy")
	s.Tick(context.Background())
	if s.Phase() != PhaseOff {
		t.Fatalf("still in recovery: %s", s.Phase())
	}
	if post(t, owner, srv, "/api/retry", "") != 403 {
		t.Error("recovery calls work when there is no recovery")
	}
}

func TestSetupWindowAndLockout(t *testing.T) {
	_, _, ck, srv := newSetup(t, "")
	c := newClient()
	if st := getState(t, c, srv); st["windowOpen"] != true || st["needsCode"] != false {
		t.Fatalf("window: %v", st)
	}
	ck.add(31 * time.Minute)
	if post(t, c, srv, "/api/unlock", `{}`) != 403 {
		t.Error("unlocked after the window closed")
	}
	ck.add(-31 * time.Minute)
	if post(t, c, srv, "/api/unlock", `{}`) != 200 {
		t.Fatal("the open window did not unlock")
	}

	_, _, _, srv2 := newSetup(t, "PINE-APPLE-42")
	for i := 0; i < 10; i++ {
		post(t, c, srv2, "/api/unlock", `{"secret":"guess"}`)
	}
	if code := post(t, c, srv2, "/api/unlock", `{"secret":"PINE-APPLE-42"}`); code != 429 {
		t.Errorf("after 10 wrong codes: %d", code)
	}
}

func TestSetupStartsOffWhenSetUp(t *testing.T) {
	s, _, _, _ := newSetup(t, "")
	os.WriteFile(filepath.Join(s.M.StateDir, "state.json"), []byte(`{"features":{"core":{}}}`), 0o600)
	s.Start()
	if s.Phase() != PhaseOff {
		t.Errorf("a set up board starts in %s", s.Phase())
	}
}

// stuckRunner never finishes a command until it is let go: a restore that is still running
type stuckRunner struct{ release chan struct{} }

func (r stuckRunner) Run(ctx context.Context, dir string, args []string, out io.Writer) error {
	<-r.release
	return errors.New("stopped")
}

func (r stuckRunner) RunEnv(ctx context.Context, dir string, env, args []string, out io.Writer) error {
	return r.Run(ctx, dir, args, out)
}

// a restore and a setup from two browsers (or two taps on Restore): only the first starts
func TestRestoreAndSetupDoNotBothStart(t *testing.T) {
	s, _, _, srv := newSetup(t, "PINE-APPLE-42")
	a, b := newClient(), newClient()
	for _, c := range []*http.Client{a, b} {
		if post(t, c, srv, "/api/unlock", `{"secret":"PINE-APPLE-42"}`) != 200 {
			t.Fatal("unlock")
		}
	}
	stuck := stuckRunner{make(chan struct{})}
	s.M.Run = stuck
	defer func() { close(stuck.release); time.Sleep(200 * time.Millisecond) }() // let the restore end before the folder goes
	dest := `{"dest":{"kind":"rest","url":"http://rest:8000/cloud","password":"a long backup password"}}`
	if code := post(t, a, srv, "/api/restore", dest); code != 202 {
		t.Fatalf("restore: %d", code)
	}
	if code := post(t, b, srv, "/api/restore", dest); code != 409 {
		t.Errorf("a second restore: %d", code)
	}
	if code := post(t, b, srv, "/api/setup", `{"passphrase":"correct horse battery","features":[]}`); code != 409 {
		t.Errorf("a setup during the restore: %d", code)
	}
}

// someone on the network guessing wrong codes locks out their own address, not the owner's browser
func TestLockoutIsPerAddress(t *testing.T) {
	s, _, _, _ := newSetup(t, "PINE-APPLE-42")
	h := s.Handler()
	try := func(from, secret string) int {
		r := httptest.NewRequest("POST", "/api/unlock", strings.NewReader(`{"secret":"`+secret+`"}`))
		r.RemoteAddr = from + ":40000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for i := 0; i < 10; i++ {
		try("192.168.1.66", "guess")
	}
	if code := try("192.168.1.66", "PINE-APPLE-42"); code != 429 {
		t.Errorf("the guesser after 10 wrong codes: %d", code)
	}
	if code := try("192.168.1.20", "PINE-APPLE-42"); code != 200 {
		t.Errorf("the owner, from another address: %d", code)
	}
	for i := 0; i < 100; i++ { // guesses spread over many addresses: everyone waits
		try(fmt.Sprintf("10.0.%d.%d", i/200, i%200+1), "guess")
	}
	if code := try("192.168.1.21", "PINE-APPLE-42"); code != 429 {
		t.Errorf("after 100 wrong codes from many addresses: %d", code)
	}
}

// sign-ins to the setup page older than their 2 hours are dropped when the next one is made
func TestOldSetupTokensAreDropped(t *testing.T) {
	s, _, ck, srv := newSetup(t, "PINE-APPLE-42")
	post(t, newClient(), srv, "/api/unlock", `{"secret":"PINE-APPLE-42"}`)
	ck.add(3 * time.Hour)
	post(t, newClient(), srv, "/api/unlock", `{"secret":"PINE-APPLE-42"}`)
	s.mu.Lock()
	n := len(s.tokens)
	s.mu.Unlock()
	if n != 1 {
		t.Errorf("tokens kept: %d", n)
	}
}

// the page loads its stylesheet from the manager itself (the board may have no internet), and the page's policy allows it
func TestSetupPageServesItsStyles(t *testing.T) {
	s, _, _, _ := newSetup(t, "PINE-APPLE-42")
	h := s.Handler()
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	page := get("/")
	if !strings.Contains(page.Body.String(), `href="/setup.css"`) {
		t.Fatal("the page does not link /setup.css")
	}
	if csp := page.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "style-src 'self'") || !strings.Contains(csp, "font-src data:") {
		t.Fatalf("the page's policy blocks its styles or fonts: %q", csp)
	}
	css := get("/setup.css")
	if css.Code != 200 || !strings.HasPrefix(css.Header().Get("Content-Type"), "text/css") || css.Body.Len() == 0 {
		t.Fatalf("/setup.css: %d %q, %d bytes", css.Code, css.Header().Get("Content-Type"), css.Body.Len())
	}
}

// Without HTTPS (switched off later) the link is the web app's own port, and the certificate is not offered.
func TestOwnerLinkWithoutHTTPS(t *testing.T) {
	s, _, _, srv := newSetup(t, "")
	r := httptest.NewRequest("GET", "http://cloud-companion.local/api/state", nil)
	if got := s.ownerLink(r, true, false); got != "http://cloud-companion.local:8080/" {
		t.Errorf("restored: %s", got)
	}
	r = httptest.NewRequest("GET", "http://[fe80::1]/api/state", nil)
	if got := s.ownerLink(r, true, true); got != "https://[fe80::1]/" {
		t.Errorf("IPv6: %s", got)
	}
	if got := s.ownerLink(r, false, false); !strings.Contains(got, ":8080/#/pair?code=") || strings.Contains(got, "next=") {
		t.Errorf("first owner: %s", got)
	}
	s.M.state.Features[TailscaleFeature] = map[string]string{}
	if got := s.ownerLink(r, false, false); !strings.HasSuffix(got, "&next=tailscale") {
		t.Errorf("Tailscale chosen: connecting it is not the next step: %s", got)
	}
	res, err := http.Get(srv.URL + "/api/ca.crt")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Errorf("ca.crt without HTTPS: %d", res.StatusCode)
	}
}
