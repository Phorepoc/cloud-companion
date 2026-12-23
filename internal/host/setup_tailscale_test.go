// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package host

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// tailscaleBoard is a board whose Docker also has Tailscale's container (fakeTailscale), and restic a backup with the state in it.
type tailscaleBoard struct {
	*boardDocker
	ts     *fakeTailscale
	m      *Manager
	backup string // state.json in the backup
}

func (d *tailscaleBoard) Run(ctx context.Context, dir string, args []string, out io.Writer) error {
	if len(args) > 1 && args[0] == "exec" && args[1] == tailscaleContainer {
		return d.ts.Run(ctx, dir, args, out)
	}
	return d.boardDocker.Run(ctx, dir, args, out)
}

func (d *tailscaleBoard) RunEnv(ctx context.Context, dir string, env, args []string, out io.Writer) error {
	switch {
	case slices.Contains(args, tailscaleContainer):
		return d.ts.RunEnv(ctx, dir, env, args, out)
	case slices.Contains(args, "dump"):
		io.WriteString(out, "[]")
	case slices.Contains(args, "restore"):
		return os.WriteFile(filepath.Join(d.m.StateDir, stageDir, "state.json"), []byte(d.backup), 0o600)
	}
	return nil
}

func newTailscaleBoard(t *testing.T) (*Setup, *tailscaleBoard, *clock, *httptest.Server) {
	t.Helper()
	s, d, ck, srv := newSetup(t, "PINE-APPLE-42")
	f := newFakeTailscale()
	poll := tailscalePoll
	tailscalePoll = time.Millisecond
	t.Cleanup(func() { close(f.upsWaitOn); tailscalePoll = poll })
	b := &tailscaleBoard{boardDocker: d, ts: f, m: s.M}
	s.M.Run = b
	d.root, _ = testRoot(t)
	s.Owned = func() bool { _, err := os.Stat(s.M.OwnedFile()); return err == nil }
	return s, b, ck, srv
}

const setupTailscaleBody = `{"passphrase":"correct horse battery","features":["tailscale"]}`

// setUp runs the setup in a browser until Cloud Companion is healthy.
func setUp(t *testing.T, s *Setup, d *tailscaleBoard, srv *httptest.Server, path, body string) *http.Client {
	t.Helper()
	c := newClient()
	if post(t, c, srv, "/api/unlock", `{"secret":"PINE-APPLE-42"}`) != 200 {
		t.Fatal("the code did not unlock")
	}
	if code := post(t, c, srv, path, body); code != 202 {
		t.Fatalf("%s: %d", path, code)
	}
	<-s.job.Done()
	if st := s.job.Status(); st.State != "done" {
		t.Fatalf("%s: %+v", path, st)
	}
	d.set("healthy")
	s.Tick(context.Background())
	if s.Phase() != PhaseDone {
		t.Fatalf("phase %s", s.Phase())
	}
	says(t, s, path == "/api/restore") // a backup has its owner in it
	return c
}

// says is Cloud Companion telling the manager whether it has an owner, as it does every few seconds until it has.
func says(t *testing.T, s *Setup, owned bool) {
	t.Helper()
	w, method := httptest.NewRecorder(), "DELETE"
	if owned {
		method = "POST"
	}
	s.M.Handler().ServeHTTP(w, httptest.NewRequest(method, "/v1/owned", nil))
	if w.Code != 204 || s.Owned() != owned {
		t.Fatalf("%s /v1/owned: %d", method, w.Code)
	}
}

// reboot is the board after a power cut: a new manager with what is on the card. Cloud Companion hasn't said anything yet.
func reboot(t *testing.T, s *Setup) (*Setup, *httptest.Server) {
	t.Helper()
	m := &Manager{Cat: s.M.Cat, Board: s.M.Board, ComposeDir: s.M.ComposeDir, StateDir: s.M.StateDir, Run: s.M.Run, SSHUser: s.M.SSHUser, Host: s.M.Host}
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	n := &Setup{M: m, CodeFile: s.CodeFile, Uptime: s.Uptime, Now: s.Now, Window: s.Window, Unhealthy: s.Unhealthy, HandOver: s.HandOver, Owned: s.Owned}
	n.Start()
	srv := httptest.NewServer(n.Handler())
	t.Cleanup(srv.Close)
	return n, srv
}

func step(t *testing.T, c *http.Client, srv *httptest.Server) map[string]any {
	t.Helper()
	ts, _ := getState(t, c, srv)["tailscale"].(map[string]any)
	return ts
}

// Who doesn't choose Tailscale gets the setup without it: no step, no note, nothing kept.
func TestSetupWithoutTailscale(t *testing.T) {
	s, d, _, srv := newTailscaleBoard(t)
	c := newClient()
	post(t, c, srv, "/api/unlock", `{"secret":"PINE-APPLE-42"}`)
	st := getState(t, c, srv)
	if o, _ := st["tailscaleOffer"].(map[string]any); o["fits"] != true {
		t.Errorf("not offered: %v", st["tailscaleOffer"])
	}
	for _, f := range st["features"].([]any) {
		if f.(map[string]any)["id"] == TailscaleFeature {
			t.Error("Tailscale is in the list of features too")
		}
	}
	c = setUp(t, s, d, srv, "/api/setup", `{"passphrase":"correct horse battery","features":[]}`)
	st = getState(t, c, srv)
	if !s.M.On(TLSFeature) || s.M.On(TailscaleFeature) || st["tailscale"] != nil || st["resume"] != nil || st["open"] == nil {
		t.Errorf("done: %v", st)
	}
	if post(t, c, srv, "/api/tailscale/connect", `{}`) != 403 {
		t.Error("calls for Tailscale without Tailscale")
	}
}

// A board that restarts before its owner has opened Cloud Companion comes back to "Ready", for who knows the recovery passphrase.
func TestSetupResumesWithoutOwner(t *testing.T) {
	for _, body := range []string{`{"passphrase":"correct horse battery","features":[]}`, setupTailscaleBody} {
		s, d, ck, srv := newTailscaleBoard(t)
		first := setUp(t, s, d, srv, "/api/setup", body)
		open := getState(t, first, srv)["open"]

		s, srv = reboot(t, s)
		web := httptest.NewServer(s.withRedirect(s.Handler())) // port 80
		defer web.Close()
		c := newClient()
		s.Tick(context.Background())
		if s.Phase() != PhaseOff {
			t.Fatalf("before Cloud Companion has said anything: %s", s.Phase())
		}
		says(t, s, false)
		st := getState(t, c, web) // at the next look, not at the next tick
		if st["phase"] != PhaseDone || st["resume"] != true || st["unlocked"] != false || st["open"] != nil {
			t.Fatalf("after a restart: %v", st)
		}
		if st = getState(t, first, web); st["resume"] != true || st["open"] != nil {
			t.Errorf("the browser from before the restart, without the passphrase: %v", st)
		}
		for _, wrong := range []string{"PINE-APPLE-42", "", "correct horse batter"} {
			if code := post(t, c, web, "/api/unlock", `{"secret":"`+wrong+`"}`); code != 403 {
				t.Errorf("%q: %d", wrong, code)
			}
		}
		if post(t, c, web, "/api/setup", body) != 403 || post(t, c, web, "/api/restore", `{}`) != 403 {
			t.Error("the board can be set up again")
		}
		if post(t, c, web, "/api/unlock", `{"secret":"correct horse battery"}`) != 200 {
			t.Fatal("the passphrase is refused")
		}
		if st = getState(t, c, web); st["resume"] != nil || st["open"] != open || st["fallback"] == nil || st["fingerprint"] == nil {
			t.Errorf("not Ready: %v", st)
		}
		if st = getState(t, first, web); st["open"] != nil {
			t.Error("the code went to a browser that didn't give the passphrase")
		}
		ck.add(time.Hour) // it stays until there is an owner
		s.Tick(context.Background())
		if s.Phase() != PhaseDone {
			t.Errorf("gone without an owner: %s", s.Phase())
		}
		for range 10 {
			post(t, first, web, "/api/unlock", `{"secret":"guess"}`)
		}
		if code := post(t, first, web, "/api/unlock", `{"secret":"correct horse battery"}`); code != 429 {
			t.Errorf("after ten wrong passphrases: %d", code)
		}

		says(t, s, true) // the owner has opened it
		ck.add(11 * time.Minute)
		if st = getState(t, first, web); st["resume"] != nil {
			t.Errorf("asks for the passphrase on a board with an owner: %v", st)
		}
		if post(t, newClient(), web, "/api/unlock", `{"secret":"correct horse battery"}`) == 200 {
			t.Error("the passphrase opens the page of a board with an owner")
		}
		s.Tick(context.Background())
		if s.Phase() != PhaseOff {
			t.Errorf("with an owner: %s", s.Phase())
		}
	}
}

// A board with an owner never shows its setup again, whatever is missing on the card.
func TestSetupStaysAwayWithOwner(t *testing.T) {
	for _, body := range []string{`{"passphrase":"correct horse battery","features":[]}`, setupTailscaleBody} {
		s, d, ck, srv := newTailscaleBoard(t)
		setUp(t, s, d, srv, "/api/setup", body)
		says(t, s, true)
		check := func(when string) {
			t.Helper()
			for range 3 {
				s.Tick(context.Background())
				ck.add(20 * time.Minute)
				if s.resume(); s.Phase() != PhaseOff {
					t.Errorf("%s: %s", when, s.Phase())
				}
			}
		}
		s, _ = reboot(t, s)
		check("after a restart")
		says(t, s, true)
		check("Cloud Companion runs")
		if _, err := os.Stat(s.tailscaleFile()); err == nil {
			t.Error("the note about Tailscale stays")
		}
		// set up by a version that didn't keep whether there is an owner, or the file is lost: Cloud Companion says it
		os.Remove(s.M.OwnedFile())
		s, _ = reboot(t, s)
		check("without the file, before Cloud Companion runs")
		says(t, s, true)
		check("without the file")
	}
}

// Set up before this version, without an owner: Cloud Companion says so, and the page is back.
func TestOlderSetupWithoutOwner(t *testing.T) {
	s, _, _, _ := newTailscaleBoard(t)
	os.WriteFile(filepath.Join(s.M.StateDir, "state.json"), []byte(`{"features":{"core":{"first-owner":"abcdefghijklmnop"},"tls":{}}}`), 0o600)
	s.savePassphrase("correct horse battery")
	s, srv := reboot(t, s)
	says(t, s, false)
	s.Tick(context.Background())
	c := newClient()
	post(t, c, srv, "/api/unlock", `{"secret":"correct horse battery"}`)
	if st := getState(t, c, srv); st["open"] != "https://127.0.0.1/#/pair?code=abcdefghijklmnop" {
		t.Errorf("after the update: %v", st)
	}
}

// The whole connection in the setup page, by the browser that ran the setup only, with the board's own certificate on all along.
func TestSetupWithTailscale(t *testing.T) {
	s, d, ck, srv := newTailscaleBoard(t)
	bystander := newClient()
	post(t, bystander, srv, "/api/unlock", `{"secret":"PINE-APPLE-42"}`)
	if post(t, bystander, srv, "/api/tailscale/connect", `{}`) != 403 {
		t.Error("connecting before the setup")
	}
	c := setUp(t, s, d, srv, "/api/setup", setupTailscaleBody)
	home := getState(t, c, srv)["open"].(string)
	atHome := func(when string) { // the board's own certificate, and the way in with it, in every state
		t.Helper()
		if st := getState(t, c, srv); !s.M.On(TLSFeature) || st["open"] != home || st["fingerprint"] == nil || !strings.HasPrefix(home, "https://127.0.0.1/#/pair?code=") {
			t.Errorf("%s, the address at home: %v", when, st["open"])
		}
	}
	atHome("before connecting")
	ts := step(t, c, srv)
	w, _ := ts["words"].(map[string]any)
	if ts["state"] != "signed-out" || ts["later"] != false || ts["open"] != nil || w["title"] != "Connect to Tailscale" || w["connect"] != "Connect" {
		t.Fatalf("first: %v", ts)
	}
	for _, x := range []*http.Client{bystander, newClient()} { // the setup code alone, or nothing
		st := getState(t, x, srv)
		if st["tailscale"] != nil || st["open"] != nil || st["resume"] != true {
			t.Errorf("another browser sees %v", st)
		}
		for _, call := range []string{"connect", "cancel", "later"} {
			if code := post(t, x, srv, "/api/tailscale/"+call, `{}`); code != 403 {
				t.Errorf("another browser may %s: %d", call, code)
			}
		}
	}
	if d.ts.called("up")+d.ts.called("logout") != 0 {
		t.Error("another browser reached Tailscale")
	}

	if post(t, c, srv, "/api/tailscale/connect", `{"name":"home"}`) != 200 {
		t.Fatal("connect")
	}
	ts = step(t, c, srv)
	if ts["state"] != "waiting" || ts["authUrl"] != "https://login.tailscale.com/a/link1" || ts["qr"] == nil {
		t.Fatalf("the link: %v", ts)
	}
	atHome("waiting")
	// it takes its time, with the page open: the page stays, although the hand-over is long over
	s.Owned = func() bool { return true }
	for range 5 {
		ck.add(9 * time.Minute)
		step(t, c, srv)
		s.Tick(context.Background())
	}
	if s.Phase() != PhaseDone {
		t.Fatalf("gone during the sign-in: %s", s.Phase())
	}
	s.Owned = func() bool { return false }

	d.ts.set(func() { d.ts.approval = true; d.ts.letIn() })
	if ts = step(t, c, srv); ts["state"] != "approval" {
		t.Fatalf("approval: %v", ts)
	}
	d.ts.set(func() { d.ts.approval = false; d.ts.letIn() })
	if ts = step(t, c, srv); ts["https"] != "magicdns-off" || ts["open"] != nil {
		t.Fatalf("MagicDNS: %v", ts)
	}
	d.ts.set(func() { d.ts.magic, d.ts.https, d.ts.certErr = true, true, "rateLimited" })
	setupUntil(t, c, srv, "failed")
	atHome("without a certificate")
	d.ts.set(func() { d.ts.certErr = "" })
	s.M.tsmu.Lock()
	s.M.tsCert.at = time.Now().Add(-tailscaleCertRetry)
	s.M.tsmu.Unlock()
	ts = setupUntil(t, c, srv, "ready")
	if want := "https://home.tail1234.ts.net/#/pair?code=" + s.M.Value("core", "first-owner"); ts["open"] != want || ts["account"] != "owner@example.com" {
		t.Errorf("connected: %v", ts)
	}
	atHome("connected")
	if st := getState(t, bystander, srv); st["tailscale"] != nil || st["open"] != nil {
		t.Errorf("another browser sees %v", st)
	}

	// Tailscale down, signed out by its own side, or its container gone: the address at home stays
	past := time.Now().Add(-time.Hour)
	d.ts.set(func() { d.ts.online = false })
	atHome("offline")
	d.ts.set(func() { d.ts.expiry, d.ts.state = &past, "NeedsLogin" })
	atHome("expired")
	d.ts.set(func() { d.ts.down = true })
	atHome("no container")

	// the owner is there: the page goes, and the note about the step with it
	s.Owned = func() bool { return true }
	post(t, c, srv, "/api/tailscale/later", `{"later":true}`)
	ck.add(11 * time.Minute)
	s.Tick(context.Background())
	if _, err := os.Stat(s.tailscaleFile()); s.Phase() != PhaseOff || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("afterwards: %s, %v", s.Phase(), err)
	}
}

func setupUntil(t *testing.T, c *http.Client, srv *httptest.Server, https string) (ts map[string]any) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if ts = step(t, c, srv); ts["https"] == https {
			return ts
		}
	}
	t.Fatalf("never %s: %v", https, ts)
	return nil
}

// Skipped, and taken up again.
func TestSetupTailscaleLater(t *testing.T) {
	s, d, ck, srv := newTailscaleBoard(t)
	c := setUp(t, s, d, srv, "/api/setup", setupTailscaleBody)
	if post(t, c, srv, "/api/tailscale/later", `{"later":true}`) != 200 {
		t.Fatal("skip")
	}
	if st := getState(t, c, srv); st["open"] == nil || st["tailscale"].(map[string]any)["later"] != true {
		t.Errorf("skipped: %v", st)
	}
	post(t, c, srv, "/api/tailscale/later", `{"later":false}`)
	if step(t, c, srv)["later"] != false {
		t.Error("it can't be taken up again")
	}
	post(t, c, srv, "/api/tailscale/later", `{"later":true}`)
	says(t, s, true)
	for range 3 { // looking at the page doesn't keep it when nobody is connecting
		step(t, c, srv)
		ck.add(6 * time.Minute)
		s.Tick(context.Background())
	}
	if s.Phase() != PhaseOff || !s.M.On(TailscaleFeature) {
		t.Errorf("the owner went on without it: %s", s.Phase())
	}
}

// The board goes off at any point: it comes back at the same place, for the browser that knows the recovery passphrase.
func TestSetupTailscaleAfterPowerCut(t *testing.T) {
	s, d, _, srv := newTailscaleBoard(t)
	c := setUp(t, s, d, srv, "/api/setup", setupTailscaleBody)
	post(t, c, srv, "/api/tailscale/connect", `{"name":"home"}`)

	s, srv = reboot(t, s) // while waiting for the sign-in
	says(t, s, false)
	s.Tick(context.Background())
	if s.Phase() != PhaseDone {
		t.Fatalf("after a restart: %s", s.Phase())
	}
	if st := getState(t, c, srv); st["resume"] != true || st["open"] != nil || st["tailscale"] != nil {
		t.Errorf("without the passphrase: %v", st)
	}
	if post(t, c, srv, "/api/unlock", `{"secret":"PINE-APPLE-42"}`) != 403 {
		t.Error("the setup code still opens the page after the setup")
	}
	if post(t, c, srv, "/api/unlock", `{"secret":"correct horse battery"}`) != 200 {
		t.Fatal("the recovery passphrase doesn't")
	}
	if ts := step(t, c, srv); ts["state"] != "waiting" || ts["authUrl"] != "https://login.tailscale.com/a/link1" {
		t.Fatalf("the sign-in is lost: %v", ts)
	}
	d.ts.set(func() { d.ts.magic, d.ts.https = true, true; d.ts.letIn() })
	setupUntil(t, c, srv, "ready")

	s, srv = reboot(t, s) // connected, and nobody has opened Cloud Companion yet
	says(t, s, false)
	s.Tick(context.Background())
	post(t, c, srv, "/api/unlock", `{"secret":"correct horse battery"}`)
	if ts := setupUntil(t, c, srv, "ready"); ts["open"] == nil || getState(t, c, srv)["open"] == nil {
		t.Errorf("the owner's link is lost: %v", ts)
	}
	for range 10 {
		post(t, newClient(), srv, "/api/unlock", `{"secret":"guess"}`)
	}
	if code := post(t, c, srv, "/api/unlock", `{"secret":"correct horse battery"}`); code != 429 {
		t.Errorf("guessing the passphrase isn't slowed down: %d", code)
	}

	// Cloud Companion fails meanwhile: the recovery page, then the setup goes on
	d.set("unhealthy")
	at := s.now()
	s.Tick(context.Background())
	s.Now = func() time.Time { return at.Add(6 * time.Minute) }
	s.Tick(context.Background())
	if s.Phase() != PhaseRecovery {
		t.Fatalf("no recovery: %s", s.Phase())
	}
	d.set("healthy")
	s.Tick(context.Background())
	if s.Phase() != PhaseDone {
		t.Errorf("after the recovery: %s", s.Phase())
	}
	says(t, s, true) // the owner came in at home
	s.Now = func() time.Time { return at.Add(30 * time.Minute) }
	s.Tick(context.Background())
	if n, _ := reboot(t, s); s.Phase() != PhaseOff || n.Phase() != PhaseOff {
		t.Errorf("with an owner: %s, then %s", s.Phase(), n.Phase())
	}

	// off during the download: nothing is set up yet, and the setup starts over as without Tailscale
	s, _, _, _ = newTailscaleBoard(t)
	s.saveTailscale(&tailscaleStep{})
	if s, _ = reboot(t, s); s.Phase() != PhaseSetup {
		t.Errorf("a setup that was cut off: %s", s.Phase())
	}
	// and a note that the power cut damaged is still a note
	os.WriteFile(filepath.Join(s.M.StateDir, "state.json"), []byte(`{"features":{"core":{}}}`), 0o600)
	os.WriteFile(s.tailscaleFile(), []byte(`{"la`), 0o600)
	s, _ = reboot(t, s)
	says(t, s, false)
	if s.Tick(context.Background()); s.Phase() != PhaseDone || s.ts == nil {
		t.Errorf("a damaged note: %s", s.Phase())
	}
}

// A backup never has the Tailscale identity: the step comes when it was chosen, and when the backup had Tailscale on.
func TestRestoreWithTailscale(t *testing.T) {
	const dest = `{"dest":{"kind":"rest","url":"http://rest:8000/cloud","password":"a long backup password"}`
	const plain, had = `{"features":{"core":{},"tls":{}}}`, `{"features":{"core":{},"tls":{},"tailscale":{}}}`
	for _, x := range []struct {
		name, backup, body string
		step               bool
	}{
		{"not chosen", plain, dest + `}`, false},
		{"chosen", plain, dest + `,"tailscale":true}`, true},
		{"in the backup", had, dest + `}`, true},
	} {
		s, d, _, srv := newTailscaleBoard(t)
		d.backup = x.backup
		c := setUp(t, s, d, srv, "/api/restore", x.body)
		ts := step(t, c, srv)
		if (ts != nil) != x.step || s.M.On(TailscaleFeature) != x.step || x.step && ts["state"] != "signed-out" {
			t.Errorf("%s: %v", x.name, ts)
		}
		if st := getState(t, c, srv); st["open"] != "https://127.0.0.1/" {
			t.Errorf("%s: %v", x.name, st["open"])
		}
		// the owner is in the backup: after a restart there is nothing left to set up here
		n, _ := reboot(t, s)
		says(t, n, true)
		if n.Tick(context.Background()); n.Phase() != PhaseOff || n.ts != nil {
			t.Errorf("%s: after a restart %s", x.name, n.Phase())
		}
		if !x.step {
			continue
		}
		s.saveTailscale(&tailscaleStep{})
		d.ts.set(func() { d.ts.magic, d.ts.https = true, true })
		post(t, c, srv, "/api/tailscale/connect", `{"authKey":"tskey-auth-good","name":"home"}`)
		if ts = setupUntil(t, c, srv, "ready"); ts["open"] != "https://home.tail1234.ts.net/" { // the owner is in the backup: no code
			t.Errorf("%s: %v", x.name, ts["open"])
		}
	}

	// Tailscale can't be downloaded: the backup is back all the same
	s, d, _, srv := newTailscaleBoard(t)
	d.backup = plain
	d.fail = func(args []string) bool { return slices.Contains(args, "docker-compose.tailscale.yml") }
	c := setUp(t, s, d, srv, "/api/restore", dest+`,"tailscale":true}`)
	if ts := step(t, c, srv); s.M.On(TailscaleFeature) || ts["state"] != "off" || !strings.Contains(strings.Join(s.job.Status().Log, "\n"), "tailscale couldn't be installed") {
		t.Errorf("no download: %v", ts)
	}
}

// The words that both pages show: every state has some, and says what the address at home is worth.
func TestTailscaleWords(t *testing.T) {
	for _, state := range []string{"busy", "starting", "failing", "signed-out", "waiting", "link-expired", "approval", "expired", "stopped", "offline"} {
		st := TailscaleStatus{State: state, Message: "It keeps stopping", Name: "home"}
		if w := st.words(); w == nil || w.Title == "" || w.Kind == "" || w.Text == "" && state != "signed-out" {
			t.Errorf("%s: %+v", state, w)
		}
	}
	for _, https := range []string{"", "magicdns-off", "https-off", "getting", "failed", "ready"} {
		if w := (&TailscaleStatus{State: "connected", HTTPS: https, Message: "no"}).words(); w == nil || w.Title == "" || w.Text == "" {
			t.Errorf("connected, %q: %+v", https, w)
		}
	}
	m, _, do := newTailscale(t)
	if _, j := do("GET", "/v1/tailscale", ""); j["home"] != tailscaleHomePlain {
		t.Errorf("without the board's certificate: %v", j["home"])
	}
	j, err := m.Enable(TLSFeature, nil)
	if err != nil {
		t.Fatal(err)
	}
	<-j.Done()
	if _, j := do("GET", "/v1/tailscale", ""); j["home"] != tailscaleHome {
		t.Errorf("with the board's certificate: %v", j["home"])
	}
}
