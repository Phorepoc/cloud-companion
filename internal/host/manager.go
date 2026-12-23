// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package host

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Project is the compose project every feature runs in.
const Project = "cloud"

// Runner runs docker (docker compose ...); the tests use a fake one.
type Runner interface {
	Run(ctx context.Context, dir string, args []string, out io.Writer) error
}

type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, dir string, args []string, out io.Writer) error {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, out, out
	return cmd.Run()
}

// State is what the owner chose, kept in state.json: the features switched on and their settings.
type State struct {
	Features map[string]map[string]string `json:"features"`
}

// Manager switches features on and off. One change runs at a time; each is a job whose progress can be read.
type Manager struct {
	Cat        *Catalogue
	Board      Board
	ComposeDir string // docker-compose.yml and the files the features name; the manager writes .env here
	StateDir   string
	Run        Runner
	Host       func(ctx context.Context, name string, args ...string) ([]byte, error) // mount, lsblk (backups to a USB disk)

	BoardIP   func() string // the board's address (BoardIP), for the HTTPS feature's certificate; nil = none
	TLSAddr   string        // Caddy's port 443 on this machine ("127.0.0.1:443"); "" = never connected to (CARoot)
	Portainer string        // Portainer's own pages on this machine (portainer.go); "" = https://127.0.0.1:9443
	OpenWebUI string        // Open WebUI on this machine, the AI feature (openwebui.go); "" = http://127.0.0.1:3000

	TailscaleServer string // where the Tailscale feature signs in (tailscale.go); "" = Tailscale itself

	SSHUser string // the board's account remote login unlocks (ssh.go); "" = no switch (a server set up by hand)

	// updates (update.go)
	Releases   string        // GitHub's release list; "" = DefaultReleases
	HTTP       *http.Client  // nil = a plain one
	Binary     string        // the manager's own program, replaced by an update; "" = never replaced (a checkout)
	Restart    func()        // hands over to a new manager (exits: systemd starts it)
	HealthWait time.Duration // how long a new release may take to be healthy; 0 = ten minutes

	// the activity page (usage.go)
	ProcRoot    string // "" = /proc
	ThermalFile string // "" = thermal zone 0
	usage       sampler

	mu    sync.Mutex // the state and the compose project
	tsmu  sync.Mutex // the Tailscale feature (tailscale.go): one look, or change, at a time
	jmu   sync.Mutex
	umu   sync.Mutex // update.json (editUpdate)
	smu   sync.Mutex // remote login (SetSSH): one change at a time
	jobs  map[string]*Job
	state State

	tsCert tailscaleCert // tsmu

	unowned atomic.Bool // Cloud Companion says that it has no owner yet (DELETE /v1/owned); false: it has one, or hasn't said
}

func (m *Manager) Load() error {
	m.jmu.Lock() // a restore calls Load while its own job is running: keep the job list
	if m.jobs == nil {
		m.jobs = map[string]*Job{}
	}
	m.jmu.Unlock()
	m.state = State{Features: map[string]map[string]string{}}
	b, err := os.ReadFile(filepath.Join(m.StateDir, "state.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &m.state); err != nil {
		return fmt.Errorf("state.json: %w", err)
	}
	if m.state.Features == nil {
		m.state.Features = map[string]map[string]string{}
	}
	return nil
}

func (m *Manager) save(s State) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(m.StateDir, "state.json"), b, 0o600)
}

// FeatureInfo is a feature as the Features page shows it.
type FeatureInfo struct {
	*Feature
	On       bool              `json:"on"`
	Fits     bool              `json:"fits"`
	Why      string            `json:"why,omitempty"`
	Values   map[string]string `json:"values,omitempty"` // its settings, secrets left out
	Required []string          `json:"requiredBy,omitempty"`
}

func (m *Manager) Features() []FeatureInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	on, _ := m.Cat.Closure(m.enabled(m.state))
	var out []FeatureInfo
	for _, id := range m.Cat.IDs() {
		f := m.Cat.Get(id)
		fi := FeatureInfo{Feature: f, On: slices.Contains(on, id)}
		fi.Fits, fi.Why = f.Fits(m.Board)
		for _, s := range f.Settings {
			if v, ok := m.state.Features[id][s.Key]; ok && !s.Secret {
				if fi.Values == nil {
					fi.Values = map[string]string{}
				}
				fi.Values[s.Key] = v
			}
		}
		for _, o := range on {
			if slices.Contains(m.Cat.Get(o).Requires, id) {
				fi.Required = append(fi.Required, o)
			}
		}
		out = append(out, fi)
	}
	return out
}

func (m *Manager) enabled(s State) []string {
	ids := make([]string, 0, len(s.Features))
	for id := range s.Features {
		if m.Cat.Get(id) == nil { // left out of the catalogue (Catalogue.Skipped): its setting is kept for a manager that knows it
			continue
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// Enable switches a feature on (and what it requires) with its settings; the work runs as a job.
func (m *Manager) Enable(id string, values map[string]string) (*Job, error) {
	return m.Choose([]string{id}, map[string]map[string]string{id: values})
}

// Choose switches features on (and what they require) with their settings, in one change: the setup's choices.
func (m *Manager) Choose(want []string, values map[string]map[string]string) (*Job, error) {
	for _, id := range want {
		if m.Cat.Get(id) == nil {
			return nil, ErrNotFound
		}
	}
	plan := func(next State) (State, error) {
		ids, err := m.Cat.Closure(append(m.enabled(next), want...))
		if err != nil {
			return next, err
		}
		for _, x := range ids {
			g := m.Cat.Get(x)
			if ok, why := g.Fits(m.Board); !ok {
				return next, fmt.Errorf("%s: %s", g.Title, why)
			}
			for _, c := range g.Conflicts {
				if slices.Contains(ids, c) {
					return next, fmt.Errorf("%s can't run at the same time as %s", g.Title, m.Cat.Get(c).Title)
				}
			}
			if next.Features[x] == nil {
				next.Features[x] = map[string]string{}
			}
			vals := next.Features[x]
			for _, s := range g.Settings {
				// a secret is never shown back, so a change of the other settings leaves it empty: it keeps the saved one
				if v, ok := values[x][s.Key]; ok && !s.Generate && !(s.Secret && strings.TrimSpace(v) == "" && vals[s.Key] != "") {
					c, err := s.Clean(v)
					if err != nil {
						return next, fmt.Errorf("%s: %w", g.Title, err)
					}
					vals[s.Key] = c
				}
				if s.Generate && vals[s.Key] == "" {
					vals[s.Key] = randomSecret()
				}
				if s.Required && vals[s.Key] == "" {
					return next, fmt.Errorf("%s: %s is required", g.Title, s.Label)
				}
			}
		}
		return next, nil
	}
	feature := ""
	if len(want) == 1 {
		feature = want[0]
	}
	return m.change("enable", feature, plan)
}

// Value is a setting of a feature that is on ("" when there is none).
func (m *Manager) Value(id, key string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state.Features[id][key]
}

// SetUp says whether the board has been set up (features were chosen and saved).
func (m *Manager) SetUp() bool {
	_, err := os.Stat(filepath.Join(m.StateDir, "state.json"))
	return err == nil
}

// Health is the state of Cloud Companion's container as Docker sees it: healthy, starting, unhealthy, running (no health
// check), exited and the like when it is not running, or missing.
func (m *Manager) Health(ctx context.Context) string {
	var out bytes.Buffer
	if err := m.Run.Run(ctx, m.ComposeDir, []string{"inspect", "-f", `{{if ne .State.Status "running"}}{{.State.Status}}{{else if .State.Health}}{{.State.Health.Status}}{{else}}running{{end}}`, "phe-cloud"}, &out); err != nil {
		return "missing"
	}
	return strings.TrimSpace(out.String())
}

// Logs is the end of a container's log.
func (m *Manager) Logs(ctx context.Context, container string, lines int) string {
	var out bytes.Buffer
	m.Run.Run(ctx, m.ComposeDir, []string{"logs", "--tail", strconv.Itoa(lines), container}, &out)
	return out.String()
}

// Busy says whether a change is running.
func (m *Manager) Busy() bool {
	m.jmu.Lock()
	defer m.jmu.Unlock()
	for _, j := range m.jobs {
		if j.Status().State == "running" {
			return true
		}
	}
	return false
}

// Disable switches a feature off; its data (volumes) stays.
func (m *Manager) Disable(id string) (*Job, error) {
	f := m.Cat.Get(id)
	if f == nil {
		return nil, ErrNotFound
	}
	if f.Core {
		return nil, fmt.Errorf("%s is always on", f.Title)
	}
	return m.change("disable", id, func(next State) (State, error) {
		on, _ := m.Cat.Closure(m.enabled(next))
		for _, o := range on {
			if o != id && slices.Contains(m.Cat.Get(o).Requires, id) && next.Features[o] != nil {
				return next, fmt.Errorf("%s needs %s. Turn it off first", m.Cat.Get(o).Title, f.Title)
			}
		}
		delete(next.Features, id)
		return next, nil
	})
}

// change runs a change to the features as a job. The change is worked out on the state as it is when the job's turn comes, so
// two changes made close together (two browsers, or one after the other) both stand; it is also tried at once on the state
// now, so a change that cannot be made is refused straight away.
func (m *Manager) change(kind, feature string, plan func(State) (State, error)) (*Job, error) {
	m.mu.Lock()
	now := m.cloneState()
	m.mu.Unlock()
	if _, err := plan(now); err != nil {
		return nil, err
	}
	return m.run(kind, feature, func() (State, error) { return plan(m.cloneState()) }), nil
}

// Apply brings the compose project to the saved state (at start, and after an update).
func (m *Manager) Apply() *Job {
	return m.run("apply", "", func() (State, error) { return m.cloneState(), nil })
}

func (m *Manager) cloneState() State {
	s := State{Features: map[string]map[string]string{}}
	for id, v := range m.state.Features {
		c := map[string]string{}
		for k, x := range v {
			c[k] = x
		}
		s.Features[id] = c
	}
	return s
}

// run runs a change as a job: next (called once the job holds m.mu) is the new state, which is applied; when that fails the old
// one is put back.
func (m *Manager) run(kind, feature string, plan func() (State, error)) *Job {
	j := m.newJob(kind, feature)
	go func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		prev := m.cloneState()
		next, err := plan()
		if err != nil {
			j.finish(err)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		err = m.apply(ctx, next, j)
		if err == nil {
			err = m.portainerPassword(ctx, prev, next, j)
		}
		if err == nil {
			err = m.openWebUIAdmin(ctx, prev, next, j)
		}
		if err == nil {
			err = m.save(next)
		}
		if err != nil {
			fmt.Fprintf(j, "failed: %v; going back to how it was\n", err)
			if rerr := m.apply(ctx, prev, j); rerr != nil {
				fmt.Fprintf(j, "going back failed too: %v\n", rerr)
			}
			j.finish(err)
			return
		}
		m.state = next
		j.finish(nil)
	}()
	return j
}

// apply writes .env and runs the compose project with the profiles of the state's features.
func (m *Manager) apply(ctx context.Context, s State, j *Job) error {
	ids, err := m.Cat.Closure(m.enabled(s))
	if err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(m.ComposeDir, ".env"), m.envFile(s, ids), 0o600); err != nil {
		return err
	}
	args := ComposeArgs(m.Cat, ids)
	fmt.Fprintf(j, "docker %s\n", strings.Join(args, " "))
	if err := m.Run.Run(ctx, m.ComposeDir, args, j); err != nil {
		return err
	}
	// a feature switched off: its services are not orphans to compose (only their profile is off), so their containers go here
	on, err := m.services(ctx, ids)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	ps := []string{"ps", "-a", "--filter", "label=com.docker.compose.project=" + Project, "--format", `{{.ID}} {{.Label "com.docker.compose.service"}}`}
	if err := m.Run.Run(ctx, m.ComposeDir, ps, &out); err != nil {
		return fmt.Errorf("docker ps: %w", err)
	}
	var off, names []string
	for _, l := range strings.Split(out.String(), "\n") {
		if f := strings.Fields(l); len(f) == 2 && !slices.Contains(on, f[1]) {
			off, names = append(off, f[0]), append(names, f[1])
		}
	}
	if len(off) == 0 {
		return nil
	}
	fmt.Fprintf(j, "removing %s\n", strings.Join(names, ", "))
	return m.Run.Run(ctx, m.ComposeDir, append([]string{"rm", "--force"}, off...), j)
}

// services lists the compose services of the features.
func (m *Manager) services(ctx context.Context, ids []string) ([]string, error) {
	var out bytes.Buffer
	if err := m.Run.Run(ctx, m.ComposeDir, append(projectArgs(m.Cat, ids), "config", "--services"), &out); err != nil {
		return nil, fmt.Errorf("compose config: %w: %s", err, strings.TrimSpace(out.String()))
	}
	return strings.Fields(out.String()), nil
}

// ComposeArgs is the docker command line for the features (pull and start what changed, remove what is no longer used). No
// --wait: it waits for every container, and one feature's (or Android parked by its bridge right after the start) failed whole
// updates. Cloud Companion itself is waited for by waitHealthy; the features show how they are doing (status.go).
func ComposeArgs(c *Catalogue, ids []string) []string {
	return append(projectArgs(c, ids), "up", "-d", "--pull", "missing", "--remove-orphans")
}

// projectArgs is "compose" with the project, the files and the profiles of the features.
func projectArgs(c *Catalogue, ids []string) []string {
	args := []string{"compose", "-p", Project, "-f", "docker-compose.yml"}
	var files, profiles []string
	for _, id := range ids {
		f := c.Get(id)
		for _, x := range f.Files {
			if !slices.Contains(files, x) {
				files = append(files, x)
			}
		}
		for _, p := range f.Profiles {
			if !slices.Contains(profiles, p) {
				profiles = append(profiles, p)
			}
		}
	}
	for _, x := range files {
		args = append(args, "-f", x)
	}
	for _, p := range profiles {
		args = append(args, "--profile", p)
	}
	return args
}

func (m *Manager) envFile(s State, ids []string) []byte {
	vars := map[string]string{}
	for _, id := range ids {
		f := m.Cat.Get(id)
		for _, st := range f.Settings {
			v := s.Features[id][st.Key]
			if c, err := st.Clean(v); err == nil { // a value saved before it was checked (a link for an address)
				v = c
			}
			vars[st.Env] = v
		}
	}
	for _, id := range ids {
		for k, v := range m.Cat.Get(id).Env {
			vars[k] = os.Expand(v, func(n string) string { return vars[n] })
		}
	}
	if m.BoardIP != nil {
		if ip := m.BoardIP(); ip != "" {
			vars["PHECLOUD_BOARD_IP"] = ip
		}
	}
	// the release the board runs (update.go): its images, not the compose files' fallback
	if v := m.Version(); v != "" {
		vars["PHECLOUD_VERSION"] = v
	}
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b bytes.Buffer
	b.WriteString("# written by the host manager (phehost): change features in Cloud Companion, not here\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=%s\n", k, strconv.Quote(vars[k]))
	}
	return b.Bytes()
}

var ErrNotFound = errors.New("no such feature")

func randomSecret() string {
	b := make([]byte, 24)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func writeFileAtomic(name string, b []byte, mode os.FileMode) error {
	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}

// Job is one change in progress: its output lines and how it ended.
type Job struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Feature string `json:"feature,omitempty"`

	mu    sync.Mutex
	lines []string
	part  string
	done  bool
	ended time.Time
	err   error
	ch    chan struct{} // closed when done
}

func (m *Manager) newJob(kind, feature string) *Job {
	m.jmu.Lock()
	defer m.jmu.Unlock()
	return m.addJob(kind, feature)
}

// addJob makes a job with a random id: a manager started again after an update counts from nothing, and a page still following
// the update's job must not be handed another job under the same number. m.jmu is held.
func (m *Manager) addJob(kind, feature string) *Job {
	b := make([]byte, 6)
	rand.Read(b)
	j := &Job{ID: hex.EncodeToString(b), Kind: kind, Feature: feature, ch: make(chan struct{})}
	for id, o := range m.jobs { // a page asks for a job's end within seconds: an hour later nobody does, and its log is only memory
		if o.endedBefore(time.Now().Add(-jobKeep)) {
			delete(m.jobs, id)
		}
	}
	m.jobs[j.ID] = j
	return j
}

// soleJob starts an update, a backup or a restore unless one of them is running already (an update backs up first, so they exclude each other
// too): a second "Update now", from another browser or after coming back to the page, would back up and download again, and
// overwrite the copies kept for going back.
var exclusive = map[string]bool{"update": true, "backup": true, "restore": true, "backup-setup": true}

// busy says whether an update, a backup, a restore or a backup set-up is running.
func (m *Manager) busy() bool {
	for _, j := range m.Running() {
		if exclusive[j.Kind] {
			return true
		}
	}
	return false
}

func (m *Manager) soleJob(kind string) (*Job, error) {
	m.jmu.Lock()
	defer m.jmu.Unlock()
	for _, j := range m.jobs {
		if exclusive[j.Kind] && !j.isDone() {
			switch j.Kind {
			case "update":
				return nil, ErrUpdating
			case "restore":
				return nil, ErrRestoring
			case "backup-setup":
				return nil, ErrCheckingBackup
			}
			return nil, ErrBackingUp
		}
	}
	return m.addJob(kind, ""), nil
}

// ErrUpdating, ErrBackingUp and ErrRestoring: one of them is running, so another one waits until it is done.
var (
	ErrUpdating       = errors.New("An update is already being installed. Wait until it's done")
	ErrBackingUp      = errors.New("A backup is already running. Wait until it's done")
	ErrRestoring      = errors.New("A restore is already running. Wait until it's done")
	ErrCheckingBackup = errors.New("The backup location is being checked. Wait until it's done")
)

// Running lists the jobs that have not ended, so a page opened (or reloaded) during an update, a backup or a feature change can
// follow it again instead of offering to start another.
func (m *Manager) Running() []*Job {
	m.jmu.Lock()
	defer m.jmu.Unlock()
	var out []*Job
	for _, j := range m.jobs {
		if !j.isDone() {
			out = append(out, j)
		}
	}
	return out
}

func (j *Job) isDone() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.done
}

func (m *Manager) Job(id string) *Job {
	m.jmu.Lock()
	defer m.jmu.Unlock()
	return m.jobs[id]
}

func (j *Job) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	s := j.part + string(p)
	for {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			break
		}
		j.lines = append(j.lines, strings.TrimRight(s[:i], "\r"))
		s = s[i+1:]
	}
	j.part = s
	return len(p), nil
}

const jobKeep = time.Hour

func (j *Job) endedBefore(t time.Time) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.done && j.ended.Before(t)
}

func (j *Job) finish(err error) {
	j.mu.Lock()
	if j.part != "" {
		j.lines, j.part = append(j.lines, j.part), ""
	}
	j.done, j.err, j.ended = true, err, time.Now()
	j.mu.Unlock()
	close(j.ch)
}

// Done is closed when the job has ended.
func (j *Job) Done() <-chan struct{} { return j.ch }

// JobStatus is a job as the API returns it.
type JobStatus struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Feature string   `json:"feature,omitempty"`
	State   string   `json:"state"` // running, done, failed
	Error   string   `json:"error,omitempty"`
	Log     []string `json:"log"`
}

func (j *Job) Status() JobStatus {
	j.mu.Lock()
	defer j.mu.Unlock()
	st := JobStatus{ID: j.ID, Kind: j.Kind, Feature: j.Feature, State: "running", Log: append([]string{}, j.lines...)} // [] not null: the pages spread it
	if j.done {
		st.State = "done"
		if j.err != nil {
			st.State, st.Error = "failed", j.err.Error()
		}
	}
	return st
}
