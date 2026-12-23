// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package host

// The Tailscale feature (docs/tailscale.md, docker-compose.tailscale.yml): Tailscale's daemon in phe-tailscale, driven here through
// its own command line. The owner connects it to their account in Settings, Tailscale, or in the board's setup: this file starts the sign-in, says how it is
// going, and keeps what the tailnet can reach as it should be: HTTPS on 443 in front of the web app (Tailscale Serve, with
// Tailscale's certificate) and the phone port 7400. Nothing else: no Funnel, no routes, no exit node, no SSH.
//
// It is a second way in, beside the address at home with the board's own certificate (tls.go), and changes nothing about that one:
// if Tailscale is down, signed out or set up wrong, the address at home is how the owner gets in.
//
// All that lasts is in Tailscale's own state, the volume phecloud-tailscale. The manager keeps no key and no copy.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"rsc.io/qr"
)

const (
	TailscaleFeature   = "tailscale"
	tailscaleContainer = "phe-tailscale"

	// what the tailnet reaches, by the containers' names on their network
	tailscaleWeb   = "http://phecloud:8080"
	tailscalePhone = "phecloud:7403" // PHECLOUD_PROXY_LISTEN

	tailscaleUnreachable = "Tailscale can't be reached. Check this server's internet connection"

	// tailscaleExpirySoon is how long before the sign-in ends the page says so
	tailscaleExpirySoon = 14 * 24 * time.Hour
	// tailscaleCertRetry is the wait after a certificate was refused: the authority limits how often a name may ask
	tailscaleCertRetry = 15 * time.Minute
)

// TailscaleStatus is how the connection to the tailnet is, for Settings, Tailscale.
type TailscaleStatus struct {
	On bool `json:"on"`
	// State: off (the feature is not installed), busy (the manager is changing features), starting, failing (its container), signed-out, waiting (for the sign-in at AuthURL),
	// link-expired, approval (an admin of the tailnet must approve the machine), expired (the sign-in has ended), stopped, offline,
	// connected
	State   string `json:"state"`
	Message string `json:"message,omitempty"` // what is wrong, in plain words

	AuthURL string `json:"authUrl,omitempty"` // Tailscale's own sign-in page for this machine
	QR      string `json:"qr,omitempty"`      // that link as a QR code (data: URI)

	Account string   `json:"account,omitempty"`
	Tailnet string   `json:"tailnet,omitempty"`
	Name    string   `json:"name,omitempty"`    // the machine's name; before the sign-in, the one suggested
	DNSName string   `json:"dnsName,omitempty"` // name.tailnet.ts.net
	IPs     []string `json:"ips,omitempty"`

	// HTTPS: magicdns-off, https-off (switched on by the owner in Tailscale's admin console), getting (the certificate), failed, ready
	HTTPS      string `json:"https,omitempty"`
	HTTPSError string `json:"httpsError,omitempty"`
	URL        string `json:"url,omitempty"` // the web app's address on the tailnet, once HTTPS is ready

	KeyExpiry   *time.Time `json:"keyExpiry,omitempty"` // when this machine has to sign in again; nil = never
	KeyExpiring bool       `json:"keyExpiring,omitempty"`

	Words *TailscaleWords `json:"words,omitempty"` // the state for a person (tailscale_words.go)
	Form  *TailscaleForm  `json:"form,omitempty"`
	Home  string          `json:"home,omitempty"` // the other way in: the address at home
}

// tailscaleJSON is the part of `tailscale status --json` used here (ipn/ipnstate.Status).
type tailscaleJSON struct {
	BackendState string
	AuthURL      string
	Health       []string
	CertDomains  []string
	Self         *struct {
		HostName     string
		DNSName      string
		UserID       int64
		TailscaleIPs []string
		Tags         []string
		Online       bool
		Expired      bool
		KeyExpiry    *time.Time
	}
	CurrentTailnet *struct {
		Name            string
		MagicDNSEnabled bool
	}
	User map[string]struct{ LoginName string }
}

// tailscaleCert is how getting the certificate for a name goes. It is only what the page shows: the certificate itself, and
// renewing it, are the daemon's.
type tailscaleCert struct {
	domain string
	state  string // getting, ready, failed
	err    string
	at     time.Time
}

// tailscale runs Tailscale's command line in its container.
func (m *Manager) tailscale(ctx context.Context, args ...string) (string, error) {
	var out bytes.Buffer
	err := m.Run.Run(ctx, m.ComposeDir, append([]string{"exec", tailscaleContainer, "tailscale"}, args...), &out)
	return out.String(), err
}

// lastLine is the end of a command's output, where it says what went wrong.
func lastLine(out string) string {
	ls := strings.Split(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(ls[len(ls)-1])
}

func (m *Manager) tailscaleStatus(ctx context.Context) (*tailscaleJSON, error) {
	out, err := m.tailscale(ctx, "status", "--json", "--peers=false")
	if err != nil {
		return nil, fmt.Errorf("tailscale status: %s", lastLine(out))
	}
	var s tailscaleJSON
	if err := json.Unmarshal(jsonPart([]byte(out)), &s); err != nil {
		return nil, fmt.Errorf("tailscale status: %w", err)
	}
	return &s, nil
}

// Tailscale is how the connection is now. On the way it puts right what the tailnet can reach (tailscaleServe), so a machine that
// was just signed in, approved or renamed, or a tailnet where HTTPS was just switched on, needs nothing more from the owner.
func (m *Manager) Tailscale(ctx context.Context) TailscaleStatus {
	st := m.tailscaleNow(ctx)
	st.Words, st.Form = st.words(), &tailscaleForm
	if st.State != "busy" {
		if st.Home = tailscaleHome; !m.On(TLSFeature) {
			st.Home = tailscaleHomePlain
		}
	}
	return st
}

func (m *Manager) tailscaleNow(ctx context.Context) TailscaleStatus {
	if m.Busy() { // a job holds m.mu for as long as it takes: say so instead of waiting with it
		if !m.mu.TryLock() {
			return TailscaleStatus{State: "busy"}
		}
		m.mu.Unlock()
	}
	if !m.On(TailscaleFeature) {
		return TailscaleStatus{State: "off"}
	}
	m.tsmu.Lock()
	defer m.tsmu.Unlock()
	s, err := m.tailscaleStatus(ctx)
	if err != nil { // the container is starting, stopped (a backup) or not well
		st := TailscaleStatus{On: true, State: "starting"}
		if cs, err := m.projectContainers(ctx); err == nil {
			if c := cs[TailscaleFeature]; c.Problem != "" {
				st.State, st.Message = "failing", c.Problem
			}
		}
		return st
	}
	st := tailscaleState(s, time.Now())
	if st.Name == "" {
		st.Name = m.tailscaleName(ctx)
	}
	if s.BackendState != "Running" || st.State == "waiting" || st.State == "link-expired" {
		return st
	}
	domain := s.certDomain()
	if err := m.tailscaleServe(ctx, domain); err != nil {
		st.Message = "The addresses on your tailnet couldn't be set up: " + err.Error()
		return st
	}
	if st.HTTPS == "" { // both are switched on in the tailnet: the certificate is all that is left
		c := m.tailscaleCert(domain)
		st.HTTPS, st.HTTPSError = c.state, c.err
		if c.state == "ready" {
			st.URL = "https://" + domain
		}
	}
	return st
}

// certDomain is the name Tailscale gives this machine a certificate for, "" while the tailnet has HTTPS certificates off.
func (s *tailscaleJSON) certDomain() string {
	if s.Self != nil {
		if n := strings.TrimSuffix(s.Self.DNSName, "."); slices.Contains(s.CertDomains, n) {
			return n
		}
	}
	return ""
}

// loginError is what the server Tailscale signs in to answered to the last try ("" when it said nothing against it), and whether
// that server couldn't be reached. The daemon tells both only among its health warnings; an answer comes as it is, a failed
// connection behind what was being done.
func (s *tailscaleJSON) loginError() (answer string, unreachable bool) {
	for _, h := range s.Health {
		if _, e, ok := strings.Cut(h, "last login error was: "); ok {
			for _, step := range []string{"fetch control key:", "register request:", "getNoiseClient:"} {
				if strings.HasPrefix(e, step) {
					return "", true
				}
			}
			return strings.TrimSpace(e), false
		}
	}
	return "", false
}

// tailscaleState turns the daemon's own state into the page's.
func tailscaleState(s *tailscaleJSON, now time.Time) TailscaleStatus {
	st := TailscaleStatus{On: true}
	expired := false
	if n := s.Self; n != nil && len(n.TailscaleIPs) > 0 { // it has been let in: who, where and until when
		st.IPs = n.TailscaleIPs
		st.DNSName = strings.TrimSuffix(n.DNSName, ".")
		st.Name, _, _ = strings.Cut(st.DNSName, ".")
		st.Account = s.User[fmt.Sprint(n.UserID)].LoginName
		if len(n.Tags) > 0 { // a tagged machine belongs to the tailnet, not to a person
			st.Account = strings.Join(n.Tags, ", ")
		}
		st.KeyExpiry = n.KeyExpiry
		if t := n.KeyExpiry; t != nil {
			expired = !t.After(now)
			st.KeyExpiring = !expired && t.Sub(now) < tailscaleExpirySoon
		}
		expired = expired || n.Expired
	}
	if s.CurrentTailnet != nil {
		st.Tailnet = s.CurrentTailnet.Name
	}
	answer, unreachable := s.loginError()
	// a sign-in is under way (when the machine was in already, it is off the tailnet until that is done). Only a web address goes to
	// the browser, whatever the daemon was told by the server it signs in to.
	if strings.HasPrefix(s.AuthURL, "https://") || strings.HasPrefix(s.AuthURL, "http://") {
		if answer != "" {
			st.State, st.Message = "link-expired", answer
			return st
		}
		st.State, st.AuthURL = "waiting", s.AuthURL
		if c, err := qr.Encode(s.AuthURL, qr.M); err == nil {
			st.QR = "data:image/png;base64," + base64.StdEncoding.EncodeToString(c.PNG())
		}
		return st
	}
	switch s.BackendState {
	case "NeedsLogin":
		st.State = "signed-out"
		if expired {
			st.State = "expired"
		}
		if unreachable {
			st.Message = tailscaleUnreachable
		}
	case "NeedsMachineAuth":
		st.State = "approval"
	case "Stopped":
		st.State = "stopped"
	case "Running":
		st.State = "connected"
		switch {
		case expired:
			st.State = "expired"
		case s.Self == nil || !s.Self.Online:
			st.State = "offline"
		}
		switch {
		case s.CurrentTailnet != nil && !s.CurrentTailnet.MagicDNSEnabled:
			st.HTTPS = "magicdns-off"
		case s.certDomain() == "":
			st.HTTPS = "https-off"
		}
	default: // NoState, Starting
		st.State = "starting"
	}
	return st
}

// tailscaleName is the name suggested for the machine: the board's own.
func (m *Manager) tailscaleName(ctx context.Context) string {
	if n, err := m.out(ctx, "hostname"); err == nil && hostLabel.MatchString(strings.ToLower(n)) {
		return strings.ToLower(n)
	}
	return "cloud-companion"
}

// tailscaleServe makes the tailnet reach the web app (HTTPS, once the tailnet has certificates) and the phone port, and nothing
// else: a configuration that differs in anything, Funnel switched on by hand included, is replaced.
func (m *Manager) tailscaleServe(ctx context.Context, domain string) error {
	// PROXY protocol: the phone port is told each phone's own address, or its limit on failed sign-ins would count them all as one
	want := map[string]any{"TCP": map[string]any{"7400": map[string]any{"TCPForward": tailscalePhone, "ProxyProtocol": 2.0}}}
	if domain != "" {
		want["TCP"].(map[string]any)["443"] = map[string]any{"HTTPS": true}
		want["Web"] = map[string]any{domain + ":443": map[string]any{"Handlers": map[string]any{"/": map[string]any{"Proxy": tailscaleWeb}}}}
	}
	out, err := m.tailscale(ctx, "serve", "status", "--json")
	if err != nil {
		return errors.New(lastLine(out))
	}
	var have map[string]any
	if err := json.Unmarshal(jsonPart([]byte(out)), &have); err != nil {
		return err
	}
	if reflect.DeepEqual(have, want) {
		return nil
	}
	cmds := [][]string{{"serve", "--bg", "--yes", "--tcp=7400", "--proxy-protocol=2", "tcp://" + tailscalePhone}}
	if domain != "" {
		cmds = append(cmds, []string{"serve", "--bg", "--yes", "--https=443", tailscaleWeb})
	}
	if len(have) > 0 {
		cmds = append([][]string{{"serve", "reset"}}, cmds...)
	}
	for _, c := range cmds {
		if out, err := m.tailscale(ctx, c...); err != nil {
			return errors.New(lastLine(out))
		}
	}
	return nil
}

// tailscaleCert asks for the certificate of a name in the background, once, and says how that goes. The daemon would get it when the
// first browser comes, which then waits up to a minute, or sees an error nobody explains. m.tsmu is held.
func (m *Manager) tailscaleCert(domain string) tailscaleCert {
	c := &m.tsCert
	if c.domain == domain && (c.state != "failed" || time.Since(c.at) < tailscaleCertRetry) {
		return *c
	}
	*c = tailscaleCert{domain: domain, state: "getting"}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		out, err := m.tailscale(ctx, "cert", "--cert-file=-", domain) // the public part only: the key stays with the daemon
		m.tsmu.Lock()
		defer m.tsmu.Unlock()
		if c.domain != domain {
			return // renamed meanwhile
		}
		c.state, c.at = "ready", time.Now()
		if err != nil {
			c.state, c.err = "failed", lastLine(out)
		}
	}()
	return *c
}

// tailscaleWait is how long a sign-in is given to come up with its link (or, with an auth key, to end), and tailscalePoll how often it
// is looked at; tests shorten both.
var (
	tailscaleWait = 25 * time.Second
	tailscalePoll = 500 * time.Millisecond
)

// TailscaleConnect starts signing the machine in: the answer has the link to open (state "waiting"), or with an auth key the
// machine is in. renew signs in again: a new link in place of one that doesn't work, or before the sign-in ends.
func (m *Manager) TailscaleConnect(ctx context.Context, name, key string, renew bool) (TailscaleStatus, error) {
	now := m.Tailscale(ctx)
	if e, no := map[string]string{"off": "Tailscale isn't installed", "busy": "Features are being changed. Try again when that's done",
		"starting": "Tailscale is still starting. Try again in a moment", "failing": "Tailscale isn't running: " + now.Message}[now.State]; no {
		return now, errors.New(e)
	}
	name, key = strings.ToLower(strings.TrimSpace(name)), strings.TrimSpace(key)
	if name == "" {
		name = now.Name
	}
	if !hostLabel.MatchString(name) {
		return TailscaleStatus{}, errBadName
	}
	if key != "" && (strings.ContainsAny(key, " \t\r\n") || !strings.HasPrefix(key, "tskey-")) {
		return TailscaleStatus{}, errors.New("That isn't a Tailscale auth key. It starts with tskey-")
	}
	// --reset with everything spelled out: whatever was set by hand before, this machine takes no routes and no DNS from the tailnet
	// and offers no SSH, no routes and no exit node
	args := []string{"up", "--reset", "--accept-dns=false", "--accept-routes=false", "--ssh=false", "--hostname=" + name,
		"--timeout=" + tailscaleWait.String()}
	if m.TailscaleServer != "" {
		args = append(args, "--login-server="+m.TailscaleServer)
	}
	before := ""
	if renew || now.State == "expired" || now.State == "link-expired" { // the daemon gives neither a new link by itself
		args = append(args, "--force-reauth")
		if s, err := m.tailscaleStatus(ctx); err == nil {
			before = s.AuthURL
		}
	}
	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() { // it runs on until the owner has signed in or its time is over; the daemon goes on waiting for the sign-in after that
		cctx, cancel := context.WithTimeout(context.Background(), tailscaleWait+10*time.Second)
		defer cancel()
		out, err := m.tailscaleUp(cctx, args, key)
		done <- result{out, err}
	}()
	for {
		var end *result
		select {
		case r := <-done:
			end = &r
		case <-ctx.Done():
			return TailscaleStatus{}, ctx.Err()
		case <-time.After(tailscalePoll):
		}
		st := m.Tailscale(ctx)
		if end == nil {
			if key == "" && st.State == "waiting" && st.AuthURL != before {
				return st, nil
			}
			continue
		}
		switch {
		case end.err == nil, st.State == "approval", key == "" && st.State == "waiting":
			return st, nil
		case key != "" && tailscaleKeyRefused(end.out):
			return st, errors.New("Tailscale didn't accept that auth key. It may be mistyped, used already or expired. Generate a new one and try again")
		case strings.Contains(end.out, "timeout waiting"):
			return st, errors.New(tailscaleUnreachable + ", then try again")
		}
		return st, errors.New("Tailscale: " + lastLine(end.out))
	}
}

var errBadName = errors.New("The name can only use lowercase letters, numbers and -, and can't start or end with -")

func tailscaleKeyRefused(out string) bool {
	out = strings.ToLower(out)
	return strings.Contains(out, "invalid key") || strings.Contains(out, "authkey") || strings.Contains(out, "auth key") || strings.Contains(out, "api key")
}

// tailscaleUp runs `tailscale up`. An auth key goes in through the environment and a file in the container's memory, never on a
// command line (which any process may read), and is taken out of whatever the command says.
func (m *Manager) tailscaleUp(ctx context.Context, args []string, key string) (string, error) {
	if key == "" {
		return m.tailscale(ctx, args...)
	}
	er, ok := m.Run.(EnvRunner)
	if !ok {
		return "", errors.New("this manager cannot pass an auth key")
	}
	const script = `umask 077; f=$(mktemp); printf %s "$TS_KEY" >"$f"; unset TS_KEY; tailscale "$@" --auth-key="file:$f"; r=$?; rm -f "$f"; exit $r`
	var out bytes.Buffer
	err := er.RunEnv(ctx, m.ComposeDir, []string{"TS_KEY=" + key},
		append([]string{"exec", "-e", "TS_KEY", tailscaleContainer, "sh", "-c", script, "sh"}, args...), &out)
	return strings.ReplaceAll(out.String(), key, "(auth key)"), err
}

// TailscaleRename gives the machine another name on the tailnet, and with it another address.
func (m *Manager) TailscaleRename(ctx context.Context, name string) (TailscaleStatus, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if !hostLabel.MatchString(name) {
		return TailscaleStatus{}, errBadName
	}
	if out, err := m.tailscale(ctx, "set", "--hostname="+name); err != nil {
		return TailscaleStatus{}, errors.New("Tailscale: " + lastLine(out))
	}
	return m.Tailscale(ctx), nil
}

// TailscaleDisconnect signs the machine out: its key ends and the tailnet can't reach it any more. The feature stays installed.
func (m *Manager) TailscaleDisconnect(ctx context.Context) (TailscaleStatus, error) {
	out, err := m.tailscale(ctx, "logout")
	m.tsmu.Lock()
	m.tsCert = tailscaleCert{}
	m.tsmu.Unlock()
	st := m.Tailscale(ctx)
	if err != nil && st.State != "signed-out" { // without the internet it is out here all the same, though Tailscale isn't told
		return st, errors.New("Tailscale: " + lastLine(out))
	}
	return st, nil
}

// KeepTailscale looks after the connection while no page is open, until ctx ends: HTTPS switched on in the tailnet, or the machine
// renamed there, takes effect within a minute.
func (m *Manager) KeepTailscale(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if !m.Busy() {
				m.Tailscale(ctx)
			}
		}
	}
}

// tailscaleNote is what the Features page says about the feature beside its container running.
func (m *Manager) tailscaleNote(ctx context.Context) string {
	switch st := m.Tailscale(ctx); st.State {
	case "signed-out", "waiting", "link-expired", "stopped":
		return "Not connected yet: finish in Settings, Tailscale"
	case "approval":
		return "Waiting for approval in your Tailscale account"
	case "expired":
		return "The Tailscale sign-in has expired: sign in again in Settings, Tailscale"
	case "offline":
		return "Tailscale can't be reached right now"
	case "connected":
		if st.URL != "" {
			return "Connected: " + st.URL
		}
		return "Connected. HTTPS isn't ready yet: see Settings, Tailscale"
	}
	return ""
}
