// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package host

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/scrypt"
)

//go:embed setup.html
var setupPage []byte

// The page's stylesheet: style/setup.css, built from the Etesian design packages by web/scripts/page-style.ts before a
// release (deploy/board/bundle.sh). A checkout without it serves the fallback, and the page still works unstyled.
//
//go:embed style
var setupStyle embed.FS

func setupCSS() []byte {
	if b, err := setupStyle.ReadFile("style/setup.css"); err == nil {
		return b
	}
	b, _ := setupStyle.ReadFile("style/fallback.css")
	return b
}

// The manager's own page (docs/host-manager.md, "First boot" and "Recovery"). It is on port 80 only while it is needed: until
// the board is set up and Cloud Companion is healthy, and again when Cloud Companion stays unhealthy. Otherwise the port is free
// (Cloud Companion's HTTPS feature uses it).
const (
	PhaseSetup    = "setup"    // not set up yet
	PhaseDone     = "done"     // set up: the page hands the owner over to Cloud Companion for a while, then goes
	PhaseOff      = "off"      // Cloud Companion is the only page
	PhaseRecovery = "recovery" // Cloud Companion has been unhealthy too long
)

// Setup serves the setup and recovery page and decides when it is shown.
type Setup struct {
	M         *Manager
	Listen    string                                                                 // ":80"
	CodeFile  string                                                                 // the setup code on the boot partition ("" or missing: the open window)
	Uptime    func() time.Duration                                                   // since the board started
	Exec      func(ctx context.Context, name string, args ...string) ([]byte, error) // timedatectl, systemctl
	Window    time.Duration                                                          // without a code: setup is open this long after boot (30 min)
	Unhealthy time.Duration                                                          // recovery after this long unhealthy (5 min)
	Owned     func() bool                                                            // Cloud Companion has its first owner; nil: after HandOver
	HandOver  time.Duration                                                          // the done page stays this long (10 min)
	Net       *Network                                                               // nil: the network is not the manager's (a plain server)
	HotspotAt time.Duration                                                          // no network this long after boot: the setup hotspot (90 s)

	mu        sync.Mutex
	phase     string
	tokens    map[string]time.Time
	fails     map[string]int       // wrong codes, per address: ten lock that address out for 10 minutes, not everyone
	lockUntil map[string]time.Time // per address
	allFails  int                  // from every address together: 100 lock everyone out (guessing from many addresses)
	allLock   time.Time
	job       *Job
	badSince  time.Time
	doneAt    time.Time
	srv       *http.Server
	net       netState
	owner     string         // the token of the browser that ran setup or restore: the only one handed the owner's link at the end
	restored  bool           // set up from a backup: the owner and their devices are back, so no owner code to hand over
	ts        *tailscaleStep // Tailscale was chosen and the board has no owner yet (setup_tailscale.go)
	Now       func() time.Time
}

func (s *Setup) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Phase is what the page shows now.
func (s *Setup) Phase() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.phase
}

// Start picks the first phase; Run keeps it up to date and the page's port open or closed.
func (s *Setup) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens = map[string]time.Time{}
	s.fails, s.lockUntil = map[string]int{}, map[string]time.Time{}
	s.ts = s.loadTailscale()
	if s.M.SetUp() {
		s.phase = PhaseOff // without an owner, resume brings the page back
	} else {
		s.phase = PhaseSetup
	}
}

// netState is what the page shows of the network during setup.
type netState struct {
	Online  bool   `json:"online"`
	Hotspot bool   `json:"hotspot"`
	Joining string `json:"joining,omitempty"` // the Wi-Fi being joined
	Error   string `json:"error,omitempty"`   // why the last join or hotspot failed
	WiFi    []WiFi `json:"wifi,omitempty"`
}

// Tick looks at Cloud Companion's health and moves between the phases (every 15 s from Run; the tests call it).
func (s *Setup) Tick(ctx context.Context) {
	if s.Net != nil && s.Phase() == PhaseSetup {
		s.tickNet(ctx)
	}
	h := s.M.Health(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	healthy := h == "healthy" || h == "running"
	switch s.phase {
	case PhaseSetup:
		if s.job != nil && s.job.Status().State == "done" && healthy {
			s.phase, s.doneAt = PhaseDone, now
			// Tailscale is on in the backup too: this board has to be connected again, as its identity there isn't in a backup
			if s.ts == nil && s.restored && s.M.On(TailscaleFeature) {
				s.saveTailscale(&tailscaleStep{})
			}
		}
	case PhaseDone, PhaseOff:
		s.resume()
		// the done page (with the first-owner link) stays until someone has paired, and at least HandOver
		if s.phase == PhaseDone && now.Sub(s.doneAt) > s.HandOver && (s.Owned == nil || s.Owned()) {
			s.phase = PhaseOff
		}
		if s.phase == PhaseOff && s.ts != nil && s.Owned != nil && s.Owned() {
			s.saveTailscale(nil)
		}
		if healthy || s.M.Busy() {
			s.badSince = time.Time{}
		} else if s.badSince.IsZero() {
			s.badSince = now
		} else if now.Sub(s.badSince) > s.Unhealthy {
			s.phase, s.tokens = PhaseRecovery, map[string]time.Time{}
		}
	case PhaseRecovery:
		if healthy && (s.job == nil || s.job.Status().State != "running") {
			s.phase, s.badSince = PhaseOff, time.Time{}
			s.resume()
		}
	}
}

// resume brings the page back on a board that is set up and has no owner: it went off before its owner had opened Cloud Companion,
// who has no other way to the first owner's code. Cloud Companion itself says that there is no owner; until it has, or when it
// can't, the page stays away. s.mu is held.
func (s *Setup) resume() {
	if s.phase == PhaseOff && s.M.unowned.Load() {
		s.phase, s.doneAt, s.restored = PhaseDone, s.now(), false
	}
}

// tickNet keeps the network state for the page, and opens the setup hotspot when the board has been without a network for
// HotspotAt after boot (and has Wi-Fi). A failed join opens it again.
func (s *Setup) tickNet(ctx context.Context) {
	s.mu.Lock()
	joining := s.net.Joining != ""
	s.mu.Unlock()
	if joining {
		return
	}
	online, hot := s.Net.Online(ctx), s.Net.Hotspot(ctx)
	var errMsg string
	if !online && !hot && s.Uptime() >= s.HotspotAt && s.Net.HasWiFi(ctx) {
		if err := s.Net.StartHotspot(ctx); err != nil {
			errMsg = err.Error()
		} else {
			hot = true
		}
	}
	wifi := s.Net.Scan(ctx)
	s.mu.Lock()
	s.net.Online, s.net.Hotspot, s.net.WiFi = online, hot, wifi
	if errMsg != "" {
		s.net.Error = errMsg
	}
	s.mu.Unlock()
}

// join connects to a Wi-Fi network away from the request: the hotspot, and with it the browser's connection, goes first.
func (s *Setup) join(ssid, password string) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	time.Sleep(time.Second) // the answer reaches the browser before the hotspot goes
	err := s.Net.Join(ctx, ssid, password)
	if err != nil {
		s.Net.StartHotspot(ctx)
	}
	s.mu.Lock()
	s.net.Joining = ""
	s.net.Error = ""
	if err != nil {
		s.net.Error = "Could not join " + ssid + ": " + err.Error()
	}
	s.mu.Unlock()
	s.tickNet(ctx)
}

// Run serves the page while the phase needs it, until ctx ends. With HTTPS on, the port stays open after setup to send
// browsers that type the board's name (http://cloud-companion.local/) on to https.
func (s *Setup) Run(ctx context.Context) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		s.serve(s.Phase() != PhaseOff || s.M.On(TLSFeature))
		select {
		case <-ctx.Done():
			s.serve(false)
			return
		case <-t.C:
			s.Tick(ctx)
		}
	}
}

func (s *Setup) serve(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case on && s.srv == nil:
		l, err := net.Listen("tcp", s.Listen)
		if err != nil {
			return // tried again on the next tick
		}
		s.srv = &http.Server{Handler: s.withRedirect(s.Handler()), ReadHeaderTimeout: 10 * time.Second}
		go s.srv.Serve(l)
	case !on && s.srv != nil:
		s.srv.Close()
		s.srv = nil
	}
}

func (s *Setup) setupCode() string {
	if s.CodeFile == "" {
		return ""
	}
	b, err := os.ReadFile(s.CodeFile)
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if v, ok := strings.CutPrefix(l, "code="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// Handler is the page and its calls (/api/...).
func (s *Setup) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'unsafe-inline'; style-src 'self' 'unsafe-inline'; font-src data:; img-src data:; "+
			"connect-src 'self' https://*.ts.net") // the page looks whether this browser can open the board's Tailscale address
		w.Write(setupPage)
	})
	mux.HandleFunc("GET /setup.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(setupCSS())
	})
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		phase, job, unlocked, restored, owner := s.phase, s.job, s.unlocked(r), s.restored, s.isOwner(r)
		var step *tailscaleStep
		if s.ts != nil && phase == PhaseDone && owner {
			x := *s.ts
			step = &x
		}
		s.mu.Unlock()
		out := map[string]any{"phase": phase, "unlocked": unlocked, "board": s.M.Board}
		if phase == PhaseSetup {
			out["needsCode"] = s.setupCode() != ""
			out["ssh"] = s.M.SSHUser != "" // the board manages SSH (installed from the image)
			if s.M.SSHUser != "" {
				out["sshUser"] = s.M.SSH().User
			}
			out["windowOpen"] = s.setupCode() == "" && s.Uptime() < s.Window
		}
		if phase == PhaseDone && !owner && s.M.unowned.Load() {
			out["resume"] = true // the recovery passphrase lets this browser go on
		}
		if unlocked {
			var fs []FeatureInfo
			for _, f := range s.M.Features() {
				if f.ID == TailscaleFeature { // a choice of its own, beside the board's own certificate
					if phase == PhaseSetup {
						out["tailscaleOffer"] = map[string]any{"fits": f.Fits, "why": f.Why}
					}
				} else if !f.Core && !f.Later && !f.InSetup {
					fs = append(fs, f)
				}
			}
			out["features"] = fs
			if phase == PhaseSetup {
				if k, err := s.M.SSHKey(); err == nil {
					out["sshKey"] = k
				}
			}
			if s.Net != nil && phase == PhaseSetup {
				s.mu.Lock()
				out["network"] = s.net
				s.mu.Unlock()
			}
			if job != nil {
				out["job"] = job.Status()
			}
			if phase == PhaseDone && owner {
				out["open"] = s.ownerLink(r, restored, s.M.On(TLSFeature))
				if s.M.On(TLSFeature) {
					out["fallback"] = s.ownerLink(r, restored, false)
					ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
					if _, fp, err := s.M.CARoot(ctx); err == nil {
						out["fingerprint"] = fp
					}
					cancel()
				}
				out["restored"] = restored
				if step != nil {
					out["tailscale"] = s.tailscale(r, step, restored)
				}
			}
		}
		writeJSON(w, http.StatusOK, out)
	})
	// the board's root certificate (HTTPS): phones and computers that trust it stop warning. Not a secret.
	mux.HandleFunc("GET /api/ca.crt", func(w http.ResponseWriter, r *http.Request) {
		if !s.M.On(TLSFeature) {
			http.NotFound(w, r)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		b, _, err := s.M.CARoot(ctx)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, err)
			return
		}
		w.Header().Set("Content-Type", "application/x-x509-ca-cert")
		w.Header().Set("Content-Disposition", `attachment; filename="cloud-companion.crt"`)
		w.Write(b)
	})
	mux.HandleFunc("POST /api/unlock", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Secret string }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
		s.mu.Lock()
		defer s.mu.Unlock()
		from := clientAddr(r)
		if s.now().Before(s.lockUntil[from]) || s.now().Before(s.allLock) {
			writeError(w, http.StatusTooManyRequests, errors.New("Too many attempts. Wait a few minutes and try again"))
			return
		}
		ok := false
		switch s.phase {
		case PhaseSetup: // once set up, the code opens nothing: the owner's link is for the browser that ran it
			if c := s.setupCode(); c != "" {
				ok = subtle.ConstantTimeCompare([]byte(strings.TrimSpace(in.Secret)), []byte(c)) == 1
			} else {
				ok = s.Uptime() < s.Window
			}
		case PhaseRecovery:
			ok = s.checkPassphrase(in.Secret)
		case PhaseDone: // restarted, or in another browser, before there is an owner: who chose the passphrase in setup goes on
			ok = s.M.unowned.Load() && s.checkPassphrase(in.Secret)
		}
		if !ok {
			if s.fails[from]++; s.fails[from] >= 10 {
				delete(s.fails, from)
				s.lockUntil[from] = s.now().Add(10 * time.Minute)
			}
			if s.allFails++; s.allFails >= 100 {
				s.allFails, s.allLock = 0, s.now().Add(10*time.Minute)
			}
			writeError(w, http.StatusForbidden, errors.New("That's not right. Try again"))
			return
		}
		delete(s.fails, from)
		b := make([]byte, 24)
		rand.Read(b)
		tok := hex.EncodeToString(b)
		for t, at := range s.tokens { // none lives longer than 2 hours: the old ones are only memory
			if s.now().Sub(at) > 2*time.Hour {
				delete(s.tokens, t)
			}
		}
		s.tokens[tok] = s.now()
		if s.phase == PhaseDone {
			s.owner = tok
		}
		http.SetCookie(w, &http.Cookie{Name: "phehost", Value: tok, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		writeJSON(w, http.StatusOK, map[string]any{})
	})
	mux.HandleFunc("POST /api/setup", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Passphrase string   `json:"passphrase"`
			Features   []string `json:"features"`
			TimeZone   string   `json:"timeZone"`
			SSH        *struct {
				Password string `json:"password"`
			} `json:"ssh"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.phase != PhaseSetup || !s.unlocked(r) {
			writeError(w, http.StatusForbidden, errors.New("Not available right now"))
			return
		}
		if s.job != nil && s.job.Status().State == "running" {
			writeError(w, http.StatusConflict, errors.New("Setup is already running"))
			return
		}
		if s.Net != nil && !s.net.Online {
			writeError(w, http.StatusConflict, errors.New("Connect to the internet first"))
			return
		}
		if len([]rune(in.Passphrase)) < 10 {
			writeError(w, http.StatusBadRequest, errors.New("The recovery passphrase must be at least 10 characters"))
			return
		}
		if in.TimeZone != "" && !validZone(in.TimeZone) {
			writeError(w, http.StatusBadRequest, errors.New("Unknown time zone"))
			return
		}
		if in.SSH != nil && len([]rune(in.SSH.Password)) < 8 {
			writeError(w, http.StatusBadRequest, errors.New("The SSH password must be at least 8 characters"))
			return
		}
		s.owner = token(r)
		if err := s.savePassphrase(in.Passphrase); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		if in.SSH != nil {
			if _, err := s.M.SetSSH(r.Context(), true, "", in.SSH.Password); err != nil {
				writeError(w, http.StatusInternalServerError, fmt.Errorf("SSH: %w", err))
				return
			}
		}
		if in.TimeZone != "" && s.Exec != nil {
			if out, err := s.Exec(r.Context(), "timedatectl", "set-timezone", in.TimeZone); err != nil && !errors.Is(err, exec.ErrNotFound) { // none: not a systemd board
				writeError(w, http.StatusInternalServerError, fmt.Errorf("time zone: %v: %s", err, out))
				return
			}
		}
		for _, id := range in.Features {
			if f := s.M.Cat.Get(id); f != nil && f.Later {
				writeError(w, http.StatusBadRequest, fmt.Errorf("%s can be turned on after setup, in Settings", f.Title))
				return
			}
		}
		for _, id := range s.M.Cat.IDs() { // HTTPS and the like: on from the start, when the board can run them
			if f := s.M.Cat.Get(id); f.InSetup && !slices.Contains(in.Features, id) {
				if ok, _ := f.Fits(s.M.Board); ok {
					in.Features = append(in.Features, id)
				}
			}
		}
		// kept before the work starts: a board that goes off in the middle still knows that Tailscale is to be connected
		var step *tailscaleStep
		if slices.Contains(in.Features, TailscaleFeature) {
			step = &tailscaleStep{}
		}
		s.saveTailscale(step)
		j, err := s.M.Choose(in.Features, nil)
		if err != nil {
			writeError(w, http.StatusConflict, err)
			return
		}
		s.job = j
		writeJSON(w, http.StatusAccepted, j.Status())
	})
	// a fresh board restored from a backup instead of set up
	mux.HandleFunc("POST /api/restore/snapshots", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Dest Destination `json:"dest"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if !s.mayRestore(w, r) {
			return
		}
		if err := in.Dest.check(); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		snaps, err := s.M.Snapshots(r.Context(), in.Dest)
		if err != nil {
			writeError(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"snapshots": snaps})
	})
	mux.HandleFunc("GET /api/restore/usb", func(w http.ResponseWriter, r *http.Request) {
		if !s.mayRestore(w, r) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"disks": s.M.USBDisks(r.Context())})
	})
	mux.HandleFunc("POST /api/restore", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Dest      Destination `json:"dest"`
			Snapshot  string      `json:"snapshot"`
			Tailscale bool        `json:"tailscale"` // add Tailscale to what the backup has
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		// checked and started under one lock: two taps, or a restore and a setup from two browsers, can't both start
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.restoreAllowed(w, r) {
			return
		}
		var add []string
		var step *tailscaleStep
		if f := s.M.Cat.Get(TailscaleFeature); in.Tailscale && f != nil {
			if ok, why := f.Fits(s.M.Board); !ok {
				writeError(w, http.StatusBadRequest, fmt.Errorf("%s: %s", f.Title, why))
				return
			}
			add, step = []string{f.ID}, &tailscaleStep{}
		}
		j, err := s.M.Restore(in.Dest, in.Snapshot, add...)
		if err != nil {
			writeError(w, http.StatusConflict, err)
			return
		}
		s.saveTailscale(step)
		s.job, s.restored, s.owner = j, true, token(r)
		writeJSON(w, http.StatusAccepted, j.Status())
	})
	s.tailscaleCalls(mux)
	mux.HandleFunc("POST /api/wifi", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			SSID     string `json:"ssid"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil || in.SSID == "" {
			writeError(w, http.StatusBadRequest, errors.New("Choose a network"))
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.Net == nil || s.phase != PhaseSetup || !s.unlocked(r) {
			writeError(w, http.StatusForbidden, errors.New("Not available right now"))
			return
		}
		if s.net.Joining != "" {
			writeError(w, http.StatusConflict, errors.New("already joining "+s.net.Joining))
			return
		}
		s.net.Joining, s.net.Error = in.SSID, ""
		go s.join(in.SSID, in.Password)
		writeJSON(w, http.StatusAccepted, map[string]any{})
	})
	// phones look for a sign-in page on the hotspot: every other address shows this page
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		hot := s.net.Hotspot
		s.mu.Unlock()
		if !hot {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "http://10.42.0.1/", http.StatusFound)
	})
	// recovery
	mux.HandleFunc("POST /api/retry", func(w http.ResponseWriter, r *http.Request) {
		if !s.recoveryUnlocked(w, r) {
			return
		}
		j := s.M.Apply()
		s.mu.Lock()
		s.job = j
		s.mu.Unlock()
		writeJSON(w, http.StatusAccepted, j.Status())
	})
	mux.HandleFunc("GET /api/logs", func(w http.ResponseWriter, r *http.Request) {
		if !s.recoveryUnlocked(w, r) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		writeJSON(w, http.StatusOK, map[string]any{"log": s.M.Logs(ctx, "phe-cloud", 200)})
	})
	mux.HandleFunc("POST /api/reboot", func(w http.ResponseWriter, r *http.Request) {
		if !s.recoveryUnlocked(w, r) {
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{})
		if s.Exec != nil {
			go s.Exec(context.Background(), "systemctl", "reboot")
		}
	})
	return mux
}

// restoreAllowed: setting up (not yet set up), unlocked, online, and no setup or restore running.
// mayRestore is restoreAllowed for the questions asked before a restore (the backups there, the USB drives).
func (s *Setup) mayRestore(w http.ResponseWriter, r *http.Request) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.restoreAllowed(w, r)
}

// restoreAllowed runs with s.mu held.
func (s *Setup) restoreAllowed(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case s.phase != PhaseSetup || !s.unlocked(r):
		writeError(w, http.StatusForbidden, errors.New("Not available right now"))
	case s.Net != nil && !s.net.Online:
		writeError(w, http.StatusConflict, errors.New("Connect to the internet first"))
	case s.job != nil && s.job.Status().State == "running":
		writeError(w, http.StatusConflict, errors.New("Setup is already running"))
	default:
		return true
	}
	return false
}

func (s *Setup) recoveryUnlocked(w http.ResponseWriter, r *http.Request) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.phase != PhaseRecovery || !s.unlocked(r) {
		writeError(w, http.StatusForbidden, errors.New("Not available right now"))
		return false
	}
	return true
}

func token(r *http.Request) string {
	if c, err := r.Cookie("phehost"); err == nil {
		return c.Value
	}
	return ""
}

// isOwner: the request comes from the browser that ran setup or restore, still within its token's time. s.mu is held.
func (s *Setup) isOwner(r *http.Request) bool {
	t := token(r)
	return t != "" && t == s.owner && s.unlockedAt(t, 2*time.Hour)
}

func (s *Setup) unlockedAt(tok string, ttl time.Duration) bool {
	at, ok := s.tokens[tok]
	return ok && s.now().Sub(at) < ttl
}

// clientAddr is the address a request came from, without its port.
func clientAddr(r *http.Request) string {
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return h
	}
	return r.RemoteAddr
}

// unlocked: the request carries a token from /api/unlock (setup: 2 hours; recovery: 30 minutes). s.mu is held.
func (s *Setup) unlocked(r *http.Request) bool {
	c, err := r.Cookie("phehost")
	if err != nil {
		return false
	}
	t, ok := s.tokens[c.Value]
	ttl := 2 * time.Hour
	if s.phase == PhaseRecovery {
		ttl = 30 * time.Minute
	}
	return ok && s.now().Sub(t) < ttl
}

// withRedirect sends every request on to https at the same name once the page is off (HTTPS on: Run keeps the port open).
func (s *Setup) withRedirect(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.resume()
		s.mu.Unlock()
		if s.Phase() == PhaseOff {
			http.Redirect(w, r, "https://"+hostOnly(r)+r.URL.RequestURI(), http.StatusFound)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// hostOnly is the name the browser used, without the port ([...] around an IPv6 address).
func hostOnly(r *http.Request) string {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host = strings.Trim(host, "[]"); strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return host
}

// ownerLink is Cloud Companion's pairing page with the first owner's code, at the address the browser used for this page:
// https (Caddy, port 443) when HTTPS is on, else the web app's own port 8080.
func (s *Setup) ownerLink(r *http.Request, restored, https bool) string {
	base := "http://" + hostOnly(r) + ":8080/"
	if https {
		base = "https://" + hostOnly(r) + "/"
	}
	if restored {
		return base
	}
	return base + s.firstOwner()
}

// firstOwner is the pairing page with the first owner's code, after an address of Cloud Companion. The code is behind the #: the
// browser keeps that part to itself.
func (s *Setup) firstOwner() string { return "#/pair?code=" + s.M.Value("core", "first-owner") }

var zoneName = regexp.MustCompile(`^[A-Za-z_]+(/[A-Za-z0-9_+-]+){0,2}$`)

func validZone(z string) bool {
	if z == "UTC" {
		return true
	}
	if !zoneName.MatchString(z) {
		return false
	}
	_, err := time.LoadLocation(z)
	return err == nil
}

type passphrase struct {
	Salt []byte `json:"salt"`
	Hash []byte `json:"hash"`
}

func (s *Setup) savePassphrase(p string) error {
	salt := make([]byte, 16)
	rand.Read(salt)
	h, err := scrypt.Key([]byte(p), salt, 1<<15, 8, 1, 32)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(passphrase{salt, h})
	return writeFileAtomic(filepath.Join(s.M.StateDir, "recovery.json"), b, 0o600)
}

func (s *Setup) checkPassphrase(p string) bool {
	b, err := os.ReadFile(filepath.Join(s.M.StateDir, "recovery.json"))
	if err != nil {
		return false
	}
	var rp passphrase
	if json.Unmarshal(b, &rp) != nil {
		return false
	}
	h, err := scrypt.Key([]byte(p), rp.Salt, 1<<15, 8, 1, 32)
	return err == nil && subtle.ConstantTimeCompare(h, rp.Hash) == 1
}
