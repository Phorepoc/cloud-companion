// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTailscale is Tailscale's daemon and command line in its container, answering as v1.104.7 does; any other docker command is
// fakeDocker's. A sign-in is finished by the test (signIn), as the owner would on Tailscale's page.
type fakeTailscale struct {
	fakeDocker
	tm        sync.Mutex
	down      bool // the container doesn't answer
	noNet     bool // Tailscale can't be reached
	state     string
	authURL   string
	links     int
	refused   string // what the server answered to the link
	approval  bool   // the tailnet approves machines by hand
	goodKey   string
	name      string
	magic     bool
	https     bool
	online    bool
	expiry    *time.Time
	serve     map[string]any
	certErr   string
	certs     int
	calls     []string
	envs      []string
	upsWaitOn chan struct{} // closed when a waiting `tailscale up` should end
}

func newFakeTailscale() *fakeTailscale {
	return &fakeTailscale{state: "NeedsLogin", goodKey: "tskey-auth-good", serve: map[string]any{}, upsWaitOn: make(chan struct{})}
}

func (f *fakeTailscale) signIn() {
	f.tm.Lock()
	defer f.tm.Unlock()
	f.letIn()
}

func (f *fakeTailscale) letIn() {
	f.authURL, f.refused, f.state, f.online, f.expiry = "", "", "Running", true, nil
	if f.approval {
		f.state, f.online = "NeedsMachineAuth", false
	}
}

func (f *fakeTailscale) set(change func()) {
	f.tm.Lock()
	defer f.tm.Unlock()
	change()
}

func (f *fakeTailscale) RunEnv(ctx context.Context, dir string, env, args []string, out io.Writer) error {
	f.tm.Lock()
	f.envs = append(f.envs, env...)
	f.tm.Unlock()
	i := slices.Index(args, "sh")
	return f.cli(args[i+4:], strings.TrimPrefix(env[0], "TS_KEY="), out) // sh -c SCRIPT sh ARGS
}

func (f *fakeTailscale) Run(ctx context.Context, dir string, args []string, out io.Writer) error {
	if len(args) > 2 && args[0] == "exec" && args[1] == tailscaleContainer {
		return f.cli(args[3:], "", out)
	}
	return f.fakeDocker.Run(ctx, dir, args, out)
}

func (f *fakeTailscale) cli(args []string, key string, out io.Writer) error {
	f.tm.Lock()
	defer f.tm.Unlock()
	line := strings.Join(args, " ")
	f.calls = append(f.calls, line)
	fail := func(s string) error { fmt.Fprintln(out, s); return errors.New("exit status 1") }
	if f.down {
		return fail("Error response from daemon: container is not running")
	}
	domain := f.name + ".tail1234.ts.net"
	switch {
	case args[0] == "status":
		s := map[string]any{"BackendState": f.state, "AuthURL": f.authURL, "Self": map[string]any{"DNSName": "", "Online": false}}
		if f.refused != "" {
			s["Health"] = []string{"You are logged out. The last login error was: " + f.refused}
		}
		if f.noNet {
			s["Health"] = []string{`You are logged out. The last login error was: fetch control key: Get "https://controlplane.tailscale.com/key?v=148": context canceled`}
		}
		if f.name != "" && f.state != "NeedsLogin" || f.expiry != nil {
			s["Self"] = map[string]any{"DNSName": domain + ".", "UserID": 7, "TailscaleIPs": []string{"100.64.0.1"}, "Online": f.online, "KeyExpiry": f.expiry}
			s["User"] = map[string]any{"7": map[string]string{"LoginName": "owner@example.com"}}
			s["CurrentTailnet"] = map[string]any{"Name": "example.com", "MagicDNSEnabled": f.magic}
			if f.https {
				s["CertDomains"] = []string{domain}
			}
		}
		return json.NewEncoder(out).Encode(s)
	case args[0] == "up":
		for _, a := range args {
			if n, ok := strings.CutPrefix(a, "--hostname="); ok {
				f.name = n
			}
		}
		if f.noNet {
			return fail("timeout waiting for Tailscale service to enter a Running state; check health with \"tailscale status\"")
		}
		if key != "" {
			if key != f.goodKey {
				return fail("backend error: invalid key: API key " + key + " not valid")
			}
			f.letIn()
			return nil
		}
		again := slices.Contains(args, "--force-reauth")
		if f.state == "Running" && !again {
			return nil
		}
		if f.authURL == "" && f.expiry == nil || again {
			f.links++
			f.authURL, f.refused = fmt.Sprintf("https://login.tailscale.com/a/link%d", f.links), ""
		}
		fmt.Fprintf(out, "\nTo authenticate, visit:\n\n\t%s\n\n", f.authURL)
		f.tm.Unlock()
		<-f.upsWaitOn // the owner hasn't signed in: it stays until its time is over
		f.tm.Lock()
		return fail("timeout waiting for Tailscale service to enter a Running state; check health with \"tailscale status\"")
	case args[0] == "set":
		f.name = strings.TrimPrefix(args[1], "--hostname=")
		return nil
	case args[0] == "logout":
		f.state, f.authURL, f.serve, f.expiry, f.online = "NeedsLogin", "", map[string]any{}, nil, false
		return nil
	case line == "serve status --json":
		return json.NewEncoder(out).Encode(f.serve)
	case line == "serve reset":
		f.serve = map[string]any{}
		return nil
	case strings.HasPrefix(line, "serve --bg --yes --tcp=7400 --proxy-protocol=2 "):
		f.port("7400", map[string]any{"TCPForward": strings.TrimPrefix(args[len(args)-1], "tcp://"), "ProxyProtocol": 2})
		return nil
	case strings.HasPrefix(line, "serve --bg --yes --https=443 "):
		if !f.https {
			return fail("error enabling https feature")
		}
		f.port("443", map[string]any{"HTTPS": true})
		f.serve["Web"] = map[string]any{domain + ":443": map[string]any{"Handlers": map[string]any{"/": map[string]any{"Proxy": args[len(args)-1]}}}}
		return nil
	case args[0] == "cert":
		f.certs++
		if f.certErr != "" {
			return fail("500 Internal Server Error: " + f.certErr)
		}
		return nil
	}
	return fail("unknown command: " + line)
}

func (f *fakeTailscale) port(n string, h map[string]any) {
	t, _ := f.serve["TCP"].(map[string]any)
	if t == nil {
		t = map[string]any{}
		f.serve["TCP"] = t
	}
	t[n] = h
}

func (f *fakeTailscale) called(prefix string) (n int) {
	f.tm.Lock()
	defer f.tm.Unlock()
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

// newTailscale is a manager with the feature on.
func newTailscale(t *testing.T) (*Manager, *fakeTailscale, func(method, path, body string) (int, map[string]any)) {
	t.Helper()
	f := newFakeTailscale()
	poll := tailscalePoll
	tailscalePoll = time.Millisecond
	t.Cleanup(func() { close(f.upsWaitOn); tailscalePoll = poll })
	m, srv := newTestManager(t, &f.fakeDocker)
	m.Run = f
	m.Host = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return []byte("My-Cloud\n"), nil
	}
	do := func(method, path, body string) (int, map[string]any) { return call(t, srv, method, path, body) }
	if _, j := do("GET", "/v1/tailscale", ""); j["state"] != "off" || j["on"] != false {
		t.Fatalf("before installing: %v", j)
	}
	code, j := do("POST", "/v1/features/tailscale", `{}`)
	if code != http.StatusAccepted {
		t.Fatalf("install: %d %v", code, j)
	}
	if st := waitJob(t, srv, j["id"]); st["state"] != "done" {
		t.Fatalf("install: %v", st)
	}
	return m, f, do
}

// until asks for the state until it is so: the certificate is fetched in the background.
func until(t *testing.T, do func(method, path, body string) (int, map[string]any), ok func(map[string]any) bool) map[string]any {
	t.Helper()
	var j map[string]any
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if _, j = do("GET", "/v1/tailscale", ""); ok(j) {
			return j
		}
	}
	t.Fatalf("never so: %v", j)
	return nil
}

func TestTailscaleSignIn(t *testing.T) {
	_, f, do := newTailscale(t)
	if _, j := do("GET", "/v1/tailscale", ""); j["state"] != "signed-out" || j["name"] != "my-cloud" {
		t.Fatalf("installed: %v", j)
	}
	f.set(func() { f.approval = true })
	code, j := do("POST", "/v1/tailscale/connect", `{}`)
	if code != 200 || j["state"] != "waiting" || j["authUrl"] != "https://login.tailscale.com/a/link1" || !strings.HasPrefix(j["qr"].(string), "data:image/png;base64,") {
		t.Fatalf("connect: %d %v", code, j)
	}
	f.tm.Lock()
	up := f.calls[slices.IndexFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, "up") })]
	f.tm.Unlock()
	for _, want := range []string{"--reset", "--accept-dns=false", "--accept-routes=false", "--ssh=false", "--hostname=my-cloud"} {
		if !strings.Contains(up, want) {
			t.Errorf("%q lacks %s", up, want)
		}
	}
	for _, no := range []string{"advertise", "exit-node", "login-server"} {
		if strings.Contains(up, no) {
			t.Errorf("%q has %s", up, no)
		}
	}

	// the link expires: said so, and a new one on request
	f.set(func() { f.refused = "auth path not found" })
	if _, j = do("GET", "/v1/tailscale", ""); j["state"] != "link-expired" || j["authUrl"] != nil {
		t.Fatalf("refused link: %v", j)
	}
	if _, j = do("POST", "/v1/tailscale/connect", `{}`); j["state"] != "waiting" || j["authUrl"] != "https://login.tailscale.com/a/link2" {
		t.Fatalf("new link: %v", j)
	}
	f.set(func() { f.noNet = true }) // a moment without the internet doesn't spoil the link
	if _, j = do("GET", "/v1/tailscale", ""); j["state"] != "waiting" {
		t.Fatalf("no internet while waiting: %v", j)
	}
	f.set(func() { f.noNet = false })

	f.signIn()
	if _, j = do("GET", "/v1/tailscale", ""); j["state"] != "approval" || f.called("serve") != 0 {
		t.Fatalf("needs approval: %v", j)
	}
	f.set(func() { f.approval = false; f.letIn() })
	if _, j = do("GET", "/v1/tailscale", ""); j["state"] != "connected" || j["https"] != "magicdns-off" || j["account"] != "owner@example.com" ||
		j["tailnet"] != "example.com" || j["name"] != "my-cloud" || j["url"] != nil {
		t.Fatalf("approved: %v", j)
	}
	if f.called("serve --bg --yes --tcp=7400") != 1 || f.called("serve --bg --yes --https") != 0 {
		t.Errorf("before HTTPS is on, only the phone port: %v", f.calls)
	}
	f.set(func() { f.magic = true })
	if _, j = do("GET", "/v1/tailscale", ""); j["https"] != "https-off" {
		t.Fatalf("MagicDNS on: %v", j)
	}
	f.set(func() { f.https = true })
	j = until(t, do, func(j map[string]any) bool { return j["https"] == "ready" })
	if j["url"] != "https://my-cloud.tail1234.ts.net" {
		t.Errorf("address: %v", j)
	}
	n := f.called("serve --bg")
	for range 3 {
		do("GET", "/v1/tailscale", "")
	}
	if f.called("serve --bg") != n || f.called("cert") != 1 {
		t.Errorf("set up again although nothing changed: %v", f.calls)
	}

	// Funnel, or anything else, switched on by hand goes off again
	f.set(func() { f.serve["AllowFunnel"] = map[string]any{"my-cloud.tail1234.ts.net:443": true} })
	do("GET", "/v1/tailscale", "")
	f.set(func() {
		if f.serve["AllowFunnel"] != nil || f.serve["Web"] == nil {
			t.Errorf("serve config: %v", f.serve)
		}
	})

	// another name: another address and certificate
	if code, j = do("PUT", "/v1/tailscale/name", `{"name":"no spaces"}`); code != 409 {
		t.Errorf("bad name: %d %v", code, j)
	}
	if code, j = do("PUT", "/v1/tailscale/name", `{"name":"Home"}`); code != 200 || j["name"] != "home" {
		t.Errorf("rename: %d %v", code, j)
	}
	j = until(t, do, func(j map[string]any) bool { return j["https"] == "ready" })
	if j["url"] != "https://home.tail1234.ts.net" {
		t.Errorf("renamed: %v", j)
	}

	if _, j = do("POST", "/v1/tailscale/disconnect", ""); j["state"] != "signed-out" || j["url"] != nil || j["account"] != nil {
		t.Errorf("disconnected: %v", j)
	}
}

func TestTailscaleAuthKey(t *testing.T) {
	m, f, do := newTailscale(t)
	for key, says := range map[string]string{"hunter2": "starts with tskey-", "tskey-a b": "starts with tskey-", "tskey-auth-wrong": "didn't accept that auth key"} {
		code, j := do("POST", "/v1/tailscale/connect", `{"authKey":"`+key+`"}`)
		if b, _ := json.Marshal(j); code != 409 || !strings.Contains(string(b), says) || strings.Contains(string(b), key) {
			t.Errorf("%s: %d %s", key, code, b)
		}
	}
	if out, err := m.tailscaleUp(context.Background(), []string{"up"}, "tskey-auth-wrong"); err == nil || strings.Contains(out, "wrong") {
		t.Errorf("the key is in the output: %q", out)
	}
	if code, j := do("POST", "/v1/tailscale/connect", `{"name":"board","authKey":" tskey-auth-good "}`); code != 200 || j["state"] != "connected" || j["name"] != "board" {
		t.Fatalf("good key: %d %v", code, j)
	}
	if !slices.Contains(f.envs, "TS_KEY=tskey-auth-good") || f.called("up") == 0 {
		t.Errorf("environment: %v", f.envs)
	}
	f.tm.Lock()
	defer f.tm.Unlock()
	if strings.Contains(strings.Join(f.calls, "\n"), "tskey-") {
		t.Errorf("the key is on a command line: %v", f.calls)
	}
}

func TestTailscaleTroubles(t *testing.T) {
	m, f, do := newTailscale(t)
	f.set(func() { f.noNet = true })
	if code, j := do("POST", "/v1/tailscale/connect", `{}`); code != 409 || !strings.Contains(fmt.Sprint(j["error"]), "internet connection") {
		t.Errorf("no internet: %d %v", code, j)
	}
	if _, j := do("GET", "/v1/tailscale", ""); j["state"] != "signed-out" || j["message"] == nil {
		t.Errorf("no internet: %v", j)
	}
	f.set(func() {
		f.noNet, f.magic, f.https, f.certErr = false, true, true, "429 urn:ietf:params:acme:error:rateLimited"
	})
	do("POST", "/v1/tailscale/connect", `{"authKey":"tskey-auth-good"}`)
	j := until(t, do, func(j map[string]any) bool { return j["https"] == "failed" })
	if !strings.Contains(fmt.Sprint(j["httpsError"]), "rateLimited") || j["url"] != nil || f.called("cert") != 1 {
		t.Errorf("certificate refused: %v", j)
	}
	f.set(func() { f.certErr = "" })
	m.tsmu.Lock()
	m.tsCert.at = time.Now().Add(-tailscaleCertRetry)
	m.tsmu.Unlock()
	until(t, do, func(j map[string]any) bool { return j["https"] == "ready" }) // asked again by itself

	soon, over := time.Now().Add(3*24*time.Hour), time.Now().Add(-time.Hour)
	f.set(func() { f.expiry = &soon })
	if _, j = do("GET", "/v1/tailscale", ""); j["state"] != "connected" || j["keyExpiring"] != true || j["keyExpiry"] == nil {
		t.Errorf("about to expire: %v", j)
	}
	f.set(func() { f.online = false })
	if _, j = do("GET", "/v1/tailscale", ""); j["state"] != "offline" {
		t.Errorf("offline: %v", j)
	}
	f.set(func() { f.expiry, f.state = &over, "NeedsLogin" })
	if _, j = do("GET", "/v1/tailscale", ""); j["state"] != "expired" || j["name"] != "my-cloud" {
		t.Errorf("expired: %v", j)
	}
	if note := m.tailscaleNote(context.Background()); !strings.Contains(note, "expired") {
		t.Errorf("Features says %q", note)
	}
	// signing in again needs a new key, which the daemon only makes when told to
	if _, j = do("POST", "/v1/tailscale/connect", `{}`); j["state"] != "waiting" || f.called("up") != 3 {
		t.Errorf("again: %v", j)
	}
	f.signIn()
	if _, j = do("GET", "/v1/tailscale", ""); j["state"] != "connected" || j["url"] != "https://my-cloud.tail1234.ts.net" {
		t.Errorf("signed in again: %v", j)
	}
	// again while it is connected: a link that is new
	if _, j = do("POST", "/v1/tailscale/connect", `{"renew":true}`); j["state"] != "waiting" || j["account"] != "owner@example.com" {
		t.Errorf("renew: %v", j)
	}
	f.set(func() { f.letIn(); f.state = "Stopped" })
	if _, j = do("GET", "/v1/tailscale", ""); j["state"] != "stopped" {
		t.Errorf("stopped by hand: %v", j)
	}
	f.set(func() { f.down = true })
	if _, j = do("GET", "/v1/tailscale", ""); j["state"] != "starting" || j["on"] != true {
		t.Errorf("no container: %v", j)
	}
	if code, j := do("POST", "/v1/tailscale/connect", `{}`); code != 409 {
		t.Errorf("connect without a container: %d %v", code, j)
	}
}

// While features change, the page is told so instead of waiting for minutes.
func TestTailscaleBusy(t *testing.T) {
	m, _, do := newTailscale(t)
	m.mu.Lock()
	j := m.newJob("enable", "signal")
	if _, st := do("GET", "/v1/tailscale", ""); st["state"] != "busy" {
		t.Errorf("busy: %v", st)
	}
	j.finish(nil)
	m.mu.Unlock()
	if _, st := do("GET", "/v1/tailscale", ""); st["state"] != "signed-out" {
		t.Errorf("afterwards: %v", st)
	}
}
