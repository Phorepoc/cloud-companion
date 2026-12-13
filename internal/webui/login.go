// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

// Owner sign-in by user name and password, with two-step verification. Cloud Companion has ONE owner: the name and password are
// the owner's (internal/store/ownerlogin.go). A sign-in ends as a passkey sign-in does: a new admin web device, {dev, key}.
//
//	GET  /auth/status                                -> {password, required}       (anyone: what the sign-in page offers)
//	POST /auth/login {username, password, name}      -> {dev, key}, or {second: true, ticket, totp, passkey} when a second step is due
//	POST /auth/login/totp {ticket, code, name}       -> {dev, key}
//	     (the passkey as the second step is the usual /passkey/login/begin + finish: a passkey alone is a full sign-in)
//	GET  /auth/settings                              (admin) -> {username, password, totp, passkeys, required}
//	POST /auth/password {username, password, current?, code?}   (admin) set it; changing it needs the current password, an
//	     authenticator code, or a second step taken on this device in the last 10 minutes
//	POST /auth/totp/begin                            (admin) -> {secret, uri, qr}   (qr: a PNG data URL; kept 10 minutes)
//	POST /auth/totp/confirm {code}                   (admin) the app's first code switches it on
//	POST /auth/totp/remove {current?, code?}         (admin) as for changing the password
//
// Two-step verification (an authenticator-app code, or a passkey) is REQUIRED while the server can be reached from outside (see
// remoteAccess), and optional otherwise. Wrong passwords count against the client address (limited) and against the name tried,
// with a growing wait (backoff); the answer for a wrong name and a wrong password is the same, and takes as long.

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/png"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"rsc.io/qr"

	"github.com/phorepoc/cloud-companion/internal/store"
)

// sealer keeps the authenticator secret unreadable in the database (connectors.Vault).
type sealer interface {
	Seal([]byte) []byte
	Open([]byte) ([]byte, error)
}

type ticket struct {
	exp   time.Time
	tries int
}

type loginState struct {
	mu      sync.Mutex
	now     func() time.Time // the clock (a test moves it)
	seal    sealer           // nil: the secret is kept as it is (still never handed out)
	tickets map[string]*ticket
	fresh   map[string]time.Time  // device -> when it last passed a second step
	users   map[string]*userFails // name tried -> its failures
	enrol   map[string]enrolment  // device -> an authenticator being added
}

type userFails struct {
	n    int
	last time.Time
}

type enrolment struct {
	secret []byte
	exp    time.Time
}

func newLoginState() *loginState {
	return &loginState{now: time.Now, tickets: map[string]*ticket{}, fresh: map[string]time.Time{}, users: map[string]*userFails{}, enrol: map[string]enrolment{}}
}

const (
	freshFor     = 10 * time.Minute
	ticketFor    = 5 * time.Minute
	ticketTries  = 5
	freeFailures = 5                // per name, before the wait starts
	maxWait      = 15 * time.Minute // the longest wait
	maxNames     = 10000            // names whose failures are kept
)

// remoteAccess says whether the server can be reached from outside the home network, so that a password alone is not enough:
// PHECLOUD_REMOTE_ACCESS=on, the server setting remote_access=on (set by the board's remote-access feature), a
// PHECLOUD_PUBLIC_URL with a public name or address, or this very request coming from a public address (through a tunnel or a
// forwarded port: the client address of a trusted proxy's headers, proxy.go).
func (a *auth) remoteAccess(r *http.Request) bool {
	on := func(v string) bool {
		v = strings.ToLower(strings.TrimSpace(v))
		return v == "1" || v == "on" || v == "true" || v == "yes"
	}
	if on(os.Getenv("PHECLOUD_REMOTE_ACCESS")) || on(a.st.Setting("remote_access")) {
		return true
	}
	if u, err := url.Parse(os.Getenv("PHECLOUD_PUBLIC_URL")); err == nil && u.Hostname() != "" && !localName(u.Hostname()) {
		return true
	}
	return r != nil && !localName(infoOf(r).ClientIP)
}

// localName: a loopback, private or link-local address, or a name that only resolves at home.
func localName(h string) bool {
	h = strings.Trim(strings.ToLower(h), "[]")
	if ip, err := netip.ParseAddr(h); err == nil {
		ip = ip.Unmap()
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
	}
	if net.ParseIP(h) != nil {
		return false
	}
	if h == "localhost" || !strings.Contains(h, ".") {
		return true
	}
	for _, s := range []string{".localhost", ".local", ".lan", ".home", ".home.arpa", ".internal"} {
		if strings.HasSuffix(h, s) {
			return true
		}
	}
	return false
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// wait says how long the name tried must wait before the next try (0: none). Every name is treated alike, known or not.
func (l *loginState) wait(name string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	f := l.users[name]
	if f == nil || f.n < freeFailures {
		return 0
	}
	d := time.Second << min(f.n-freeFailures, 10)
	d = min(d, maxWait)
	if left := f.last.Add(d).Sub(l.now()); left > 0 {
		return left
	}
	return 0
}

func (l *loginState) fail(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.users) >= maxNames {
		for k, f := range l.users {
			if now.Sub(f.last) > maxWait {
				delete(l.users, k)
			}
		}
	}
	f := l.users[name]
	if f == nil {
		if len(l.users) >= maxNames {
			return
		}
		f = &userFails{}
		l.users[name] = f
	}
	if now.Sub(f.last) > 24*time.Hour {
		f.n = 0 // a day without failures starts over
	}
	f.n++
	f.last = now
}

func (l *loginState) ok(name string) {
	l.mu.Lock()
	delete(l.users, name)
	l.mu.Unlock()
}

func (l *loginState) newTicket() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for k, t := range l.tickets {
		if now.After(t.exp) {
			delete(l.tickets, k)
		}
	}
	if len(l.tickets) >= maxPending {
		return ""
	}
	id := randHex(16)
	l.tickets[id] = &ticket{exp: now.Add(ticketFor)}
	return id
}

// useTicket checks a ticket and counts a try; the last allowed try, or done, ends it.
func (l *loginState) useTicket(id string, done bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.tickets[id]
	if t == nil || l.now().After(t.exp) {
		delete(l.tickets, id)
		return false
	}
	t.tries++
	if done || t.tries >= ticketTries {
		delete(l.tickets, id)
	}
	return true
}

func (l *loginState) markFresh(dev string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for k, t := range l.fresh {
		if now.Sub(t) > freshFor {
			delete(l.fresh, k)
		}
	}
	l.fresh[dev] = now
}

func (l *loginState) isFresh(dev string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, ok := l.fresh[dev]
	return ok && l.now().Sub(t) <= freshFor
}

// ---- TOTP (RFC 6238: HMAC-SHA1, 30-second steps, 6 digits) ----

func hotp(secret []byte, step int64) string {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(step))
	m := hmac.New(sha1.New, secret)
	m.Write(b[:])
	s := m.Sum(nil)
	o := s[len(s)-1] & 0x0f
	v := binary.BigEndian.Uint32(s[o:o+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", v%1000000)
}

// totpMatch finds the step (now, or one either side for a clock a little off) whose code this is; 0 when none.
func totpMatch(secret []byte, code string, now time.Time) int64 {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != 6 {
		return 0
	}
	cur := now.Unix() / 30
	var hit int64
	for d := int64(-1); d <= 1; d++ {
		if subtle.ConstantTimeCompare([]byte(hotp(secret, cur+d)), []byte(code)) == 1 {
			hit = cur + d
		}
	}
	return hit
}

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// the stored form: 's' + sealed by the vault, or 'p' + the secret when the server has no vault
func (l *loginState) sealSecret(secret []byte) []byte {
	if l.seal != nil {
		return append([]byte{'s'}, l.seal.Seal(secret)...)
	}
	return append([]byte{'p'}, secret...)
}

func (l *loginState) openSecret(b []byte) []byte {
	if len(b) < 2 {
		return nil
	}
	switch b[0] {
	case 'p':
		return b[1:]
	case 's':
		if l.seal != nil {
			if s, err := l.seal.Open(b[1:]); err == nil {
				return s
			}
		}
	}
	return nil
}

// checkTOTP says whether code is the owner's current authenticator code, and uses it up.
func (a *auth) checkTOTP(code string) bool {
	secret := a.lg.openSecret(a.st.OwnerTOTP())
	if secret == nil {
		return false
	}
	step := totpMatch(secret, code, a.lg.now())
	return step != 0 && a.st.UseTOTPStep(step)
}

// proven: a change to the sign-in itself needs the current password, an authenticator code, or a recent second step here.
func (a *auth) proven(dev, current, code string) bool {
	o := a.st.OwnerLogin()
	if !o.HasPassword || a.lg.isFresh(dev) {
		return true
	}
	if current != "" && a.st.CheckOwnerPassword(o.Username, current) {
		return true
	}
	return code != "" && o.HasTOTP && a.checkTOTP(code)
}

func (a *auth) loginRoutes(mux *http.ServeMux) {
	decode := func(w http.ResponseWriter, r *http.Request, v any) bool {
		if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(v) != nil {
			bad(w, 400, "bad request")
			return false
		}
		return true
	}
	mux.HandleFunc("/auth/status", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]any{"password": a.st.OwnerLogin().HasPassword, "required": a.remoteAccess(r)})
	})
	mux.HandleFunc("/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Username, Password, Name string }
		if !decode(w, r, &in) {
			return
		}
		if a.limited(r) {
			bad(w, 429, "Too many attempts. Wait a minute and try again.")
			return
		}
		name := store.NormUsername(in.Username)
		if len(name) > 64 {
			name = name[:64]
		}
		if d := a.lg.wait(name); d > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(d.Seconds())+1))
			bad(w, 429, fmt.Sprintf("Too many wrong passwords. Wait %d seconds and try again.", int(d.Seconds())+1))
			return
		}
		if !a.st.CheckOwnerPassword(name, in.Password) {
			a.failed(r)
			a.lg.fail(name)
			bad(w, 401, "That user name and password did not match.")
			return
		}
		a.lg.ok(name)
		o := a.st.OwnerLogin()
		pk := len(a.st.Passkeys()) > 0
		if o.HasTOTP || a.remoteAccess(r) {
			if !o.HasTOTP && !pk {
				bad(w, 403, "This server can be reached from outside your home, so signing in also needs two-step verification. Set it up in Settings, Security, on a device that is already connected.")
				return
			}
			t := a.lg.newTicket()
			if t == "" {
				bad(w, 503, "Too many sign-ins at once. Try again in a few minutes.")
				return
			}
			reply(w, 200, map[string]any{"second": true, "ticket": t, "totp": o.HasTOTP, "passkey": pk})
			return
		}
		a.device(w, in.Name, nil)
	})
	mux.HandleFunc("/auth/login/totp", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Ticket, Code, Name string }
		if !decode(w, r, &in) {
			return
		}
		if a.limited(r) {
			bad(w, 429, "Too many attempts. Wait a minute and try again.")
			return
		}
		if !a.lg.useTicket(in.Ticket, false) {
			bad(w, 400, "The sign-in expired. Start again.")
			return
		}
		if !a.checkTOTP(in.Code) {
			a.failed(r)
			bad(w, 401, "That code did not work. Enter the current code from your authenticator app.")
			return
		}
		a.lg.useTicket(in.Ticket, true)
		if dev := a.device(w, in.Name, nil); dev != "" {
			a.lg.markFresh(dev)
		}
	})
	mux.HandleFunc("/auth/settings", func(w http.ResponseWriter, r *http.Request) {
		if !a.adminDevice(r) {
			bad(w, 403, "sign in as the owner")
			return
		}
		o := a.st.OwnerLogin()
		reply(w, 200, map[string]any{"username": o.Username, "password": o.HasPassword, "totp": o.HasTOTP, "passkeys": len(a.st.Passkeys()), "required": a.remoteAccess(r)})
	})
	mux.HandleFunc("/auth/password", func(w http.ResponseWriter, r *http.Request) {
		dev, admin, v2, ok := a.signed(r)
		if !ok || !admin || !v2 {
			bad(w, 403, "sign in as the owner")
			return
		}
		var in struct{ Username, Password, Current, Code string }
		if !decode(w, r, &in) {
			return
		}
		if a.limited(r) {
			bad(w, 429, "Too many attempts. Wait a minute and try again.")
			return
		}
		if !a.proven(dev, in.Current, in.Code) {
			a.failed(r)
			bad(w, 403, "Enter your current password, or a code from your authenticator app.")
			return
		}
		if err := a.st.SetOwnerPassword(in.Username, in.Password); err != nil {
			bad(w, 400, err.Error())
			return
		}
		o := a.st.OwnerLogin()
		reply(w, 200, map[string]any{"ok": true, "username": o.Username, "needs_second": a.remoteAccess(r) && !o.HasTOTP && len(a.st.Passkeys()) == 0})
	})
	mux.HandleFunc("/auth/totp/begin", func(w http.ResponseWriter, r *http.Request) {
		dev, admin, v2, ok := a.signed(r)
		if r.Method != http.MethodPost || !ok || !admin || !v2 {
			bad(w, 403, "sign in as the owner")
			return
		}
		o := a.st.OwnerLogin()
		if !o.HasPassword {
			bad(w, 409, "Set a password first: the authenticator app is the second step after it.")
			return
		}
		secret := make([]byte, 20)
		rand.Read(secret)
		a.lg.mu.Lock()
		now := a.lg.now()
		for k, e := range a.lg.enrol {
			if now.After(e.exp) {
				delete(a.lg.enrol, k)
			}
		}
		a.lg.enrol[dev] = enrolment{secret: secret, exp: now.Add(10 * time.Minute)}
		a.lg.mu.Unlock()
		s := b32.EncodeToString(secret)
		label := url.PathEscape("Cloud Companion:" + o.Username)
		uri := "otpauth://totp/" + label + "?secret=" + s + "&issuer=Cloud%20Companion&algorithm=SHA1&digits=6&period=30"
		img := ""
		if c, err := qr.Encode(uri, qr.M); err == nil {
			c.Scale = 6
			var b bytes.Buffer
			if png.Encode(&b, c.Image()) == nil {
				img = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
			}
		}
		reply(w, 200, map[string]any{"secret": s, "uri": uri, "qr": img})
	})
	mux.HandleFunc("/auth/totp/confirm", func(w http.ResponseWriter, r *http.Request) {
		dev, admin, v2, ok := a.signed(r)
		if !ok || !admin || !v2 {
			bad(w, 403, "sign in as the owner")
			return
		}
		var in struct{ Code string }
		if !decode(w, r, &in) {
			return
		}
		if a.limited(r) {
			bad(w, 429, "Too many attempts. Wait a minute and try again.")
			return
		}
		a.lg.mu.Lock()
		e, have := a.lg.enrol[dev]
		a.lg.mu.Unlock()
		if !have || a.lg.now().After(e.exp) {
			bad(w, 400, "Start again: the code to scan expired.")
			return
		}
		step := totpMatch(e.secret, in.Code, a.lg.now())
		if step == 0 {
			a.failed(r)
			bad(w, 400, "That code did not work. Check the time on your phone and enter the current code.")
			return
		}
		if err := a.st.SetOwnerTOTP(a.lg.sealSecret(e.secret)); err != nil {
			bad(w, 409, "Set a password first.")
			return
		}
		a.st.UseTOTPStep(step)
		a.lg.mu.Lock()
		delete(a.lg.enrol, dev)
		a.lg.mu.Unlock()
		a.lg.markFresh(dev)
		reply(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/auth/totp/remove", func(w http.ResponseWriter, r *http.Request) {
		dev, admin, v2, ok := a.signed(r)
		if !ok || !admin || !v2 {
			bad(w, 403, "sign in as the owner")
			return
		}
		var in struct{ Current, Code string }
		if !decode(w, r, &in) {
			return
		}
		if a.limited(r) {
			bad(w, 429, "Too many attempts. Wait a minute and try again.")
			return
		}
		if !a.proven(dev, in.Current, in.Code) {
			a.failed(r)
			bad(w, 403, "Enter your current password, or a code from your authenticator app.")
			return
		}
		if a.remoteAccess(r) && len(a.st.Passkeys()) == 0 {
			bad(w, 409, "This server can be reached from outside your home, so two-step verification must stay on. Add a passkey first.")
			return
		}
		a.st.SetOwnerTOTP(nil)
		reply(w, 200, map[string]any{"ok": true})
	})
}
