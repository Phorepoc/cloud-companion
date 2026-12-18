// SPDX-License-Identifier: AGPL-3.0-only
package host

import (
	"bytes"
	"context"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Usage is the board's activity, as a task manager shows it: processor and memory use, and the processes with what each takes.
type Usage struct {
	CPU         float64   `json:"cpu"`   // per cent of the whole processor since the last look
	Cores       []float64 `json:"cores"` // per cent of each core
	Memory      Memory    `json:"memory"`
	Load        []float64 `json:"load"`                  // 1, 5 and 15 minutes
	Temperature float64   `json:"temperature,omitempty"` // °C of the processor; 0 = not known
	Uptime      int64     `json:"uptime"`                // seconds
	Processes   []Process `json:"processes"`
}

type Memory struct {
	Total     int64 `json:"total"` // bytes
	Used      int64 `json:"used"`  // what programs hold: total less what is available
	Cache     int64 `json:"cache"` // files kept in memory, given back when programs need it
	SwapTotal int64 `json:"swapTotal"`
	SwapUsed  int64 `json:"swapUsed"`
}

type Process struct {
	PID       int     `json:"pid"`
	Name      string  `json:"name"`
	Command   string  `json:"command"`
	User      string  `json:"user"`
	CPU       float64 `json:"cpu"`    // per cent of the whole processor
	Memory    int64   `json:"memory"` // bytes resident
	Container string  `json:"container,omitempty"`
}

// sampler keeps the last look at the counters, so the next one can say what was used in between.
type sampler struct {
	mu    sync.Mutex
	at    time.Time
	cores [][2]uint64       // busy, total jiffies of each core
	procs map[int]uint64    // jiffies of each process
	names map[string]string // container id → name
	named time.Time
}

func (m *Manager) procRoot() string {
	if m.ProcRoot != "" {
		return m.ProcRoot
	}
	return "/proc"
}

// Usage looks at the counters now; the first look (or one long after the last) waits a moment to have something to compare with.
func (m *Manager) Usage(ctx context.Context) (Usage, error) {
	s := &m.usage
	s.mu.Lock()
	defer s.mu.Unlock()
	root := m.procRoot()
	cores, err := readCores(root)
	if err != nil {
		return Usage{}, err
	}
	procs := readProcs(root)
	if s.at.IsZero() || time.Since(s.at) > 30*time.Second || len(s.cores) != len(cores) {
		s.cores, s.procs = cores, procs
		select {
		case <-ctx.Done():
			return Usage{}, ctx.Err()
		case <-time.After(400 * time.Millisecond):
		}
		cores, _ = readCores(root)
		procs = readProcs(root)
	}
	u := Usage{Cores: make([]float64, len(cores))}
	var busy, total uint64
	for i, c := range cores {
		db, dt := c[0]-min(c[0], s.cores[i][0]), c[1]-min(c[1], s.cores[i][1])
		busy, total = busy+db, total+dt
		if dt > 0 {
			u.Cores[i] = round1(float64(db) * 100 / float64(dt))
		}
	}
	if total > 0 {
		u.CPU = round1(float64(busy) * 100 / float64(total))
	}
	if time.Since(s.named) > 10*time.Second {
		s.names, s.named = m.containerNames(ctx), time.Now()
	}
	pageSize := int64(os.Getpagesize())
	for pid, ticks := range procs {
		p, ok := readProcess(root, pid, pageSize)
		if !ok {
			continue
		}
		if before, ok := s.procs[pid]; ok && total > 0 && ticks >= before {
			p.CPU = round1(float64(ticks-before) * 100 / float64(total))
		}
		p.Container = containerOf(root, pid, s.names)
		u.Processes = append(u.Processes, p)
	}
	sort.Slice(u.Processes, func(i, j int) bool {
		a, b := u.Processes[i], u.Processes[j]
		if a.CPU != b.CPU {
			return a.CPU > b.CPU
		}
		return a.Memory > b.Memory
	})
	s.at, s.cores, s.procs = time.Now(), cores, procs
	u.Memory = readMemory(root)
	u.Load = readLoad(root)
	u.Uptime = readUptime(root)
	u.Temperature = m.temperature()
	return u, nil
}

func round1(f float64) float64 { return float64(int64(f*10+0.5)) / 10 }

// readCores is /proc/stat's cpuN lines: busy and total jiffies of each core.
func readCores(root string) ([][2]uint64, error) {
	b, err := os.ReadFile(filepath.Join(root, "stat"))
	if err != nil {
		return nil, err
	}
	var out [][2]uint64
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) < 5 || !strings.HasPrefix(f[0], "cpu") || f[0] == "cpu" {
			continue
		}
		var total, idle uint64
		for i, x := range f[1:] {
			n, _ := strconv.ParseUint(x, 10, 64)
			if i >= 8 { // guest time is already in user time
				break
			}
			total += n
			if i == 3 || i == 4 { // idle, iowait
				idle += n
			}
		}
		out = append(out, [2]uint64{total - idle, total})
	}
	return out, nil
}

// readProcs is the jiffies (user + system) of every process.
func readProcs(root string) map[int]uint64 {
	ents, _ := os.ReadDir(root)
	out := map[int]uint64{}
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if f := statFields(root, pid); len(f) > 12 {
			u, _ := strconv.ParseUint(f[11], 10, 64)
			s, _ := strconv.ParseUint(f[12], 10, 64)
			out[pid] = u + s
		}
	}
	return out
}

// statFields is /proc/<pid>/stat after the name (which may hold spaces and brackets): state is [0], utime [11], stime [12], rss [21].
func statFields(root string, pid int) []string {
	b, err := os.ReadFile(filepath.Join(root, strconv.Itoa(pid), "stat"))
	if err != nil {
		return nil
	}
	i := bytes.LastIndexByte(b, ')')
	if i < 0 {
		return nil
	}
	return strings.Fields(string(b[i+1:]))
}

func readProcess(root string, pid int, pageSize int64) (Process, bool) {
	f := statFields(root, pid)
	if len(f) < 22 {
		return Process{}, false
	}
	p := Process{PID: pid}
	rss, _ := strconv.ParseInt(f[21], 10, 64)
	p.Memory = rss * pageSize
	name, _ := os.ReadFile(filepath.Join(root, strconv.Itoa(pid), "comm"))
	p.Name = strings.TrimSpace(string(name))
	cmd, _ := os.ReadFile(filepath.Join(root, strconv.Itoa(pid), "cmdline"))
	p.Command = strings.TrimSpace(strings.ReplaceAll(string(cmd), "\x00", " "))
	if len(p.Command) > 300 {
		p.Command = p.Command[:300]
	}
	if st, err := os.ReadFile(filepath.Join(root, strconv.Itoa(pid), "status")); err == nil {
		for _, l := range strings.Split(string(st), "\n") {
			if f := strings.Fields(l); len(f) > 1 && f[0] == "Uid:" {
				p.User = uidName(f[1])
			}
		}
	}
	return p, true
}

var uidNames sync.Map

func uidName(uid string) string {
	if n, ok := uidNames.Load(uid); ok {
		return n.(string)
	}
	n := uid
	if u, err := user.LookupId(uid); err == nil {
		n = u.Username
	}
	uidNames.Store(uid, n)
	return n
}

var dockerID = regexp.MustCompile(`docker[-/]([0-9a-f]{64})`)

// containerOf names the Docker container a process runs in, from its control group.
func containerOf(root string, pid int, names map[string]string) string {
	b, err := os.ReadFile(filepath.Join(root, strconv.Itoa(pid), "cgroup"))
	if err != nil {
		return ""
	}
	m := dockerID.FindSubmatch(b)
	if m == nil {
		return ""
	}
	id := string(m[1])
	if n, ok := names[id[:12]]; ok {
		return n
	}
	return id[:12]
}

func (m *Manager) containerNames(ctx context.Context) map[string]string {
	out := map[string]string{}
	if m.Run == nil {
		return out
	}
	var b bytes.Buffer
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := m.Run.Run(c, m.ComposeDir, []string{"ps", "--no-trunc", "--format", "{{.ID}} {{.Names}}"}, &b); err != nil {
		return out
	}
	for _, l := range strings.Split(b.String(), "\n") {
		if f := strings.Fields(l); len(f) == 2 && len(f[0]) >= 12 {
			out[f[0][:12]] = f[1]
		}
	}
	return out
}

func readMemory(root string) Memory {
	b, _ := os.ReadFile(filepath.Join(root, "meminfo"))
	v := map[string]int64{}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) >= 2 {
			n, _ := strconv.ParseInt(f[1], 10, 64)
			v[strings.TrimSuffix(f[0], ":")] = n * 1024
		}
	}
	return Memory{
		Total: v["MemTotal"], Used: v["MemTotal"] - v["MemAvailable"], Cache: v["Cached"] + v["Buffers"],
		SwapTotal: v["SwapTotal"], SwapUsed: v["SwapTotal"] - v["SwapFree"],
	}
}

func readLoad(root string) []float64 {
	b, _ := os.ReadFile(filepath.Join(root, "loadavg"))
	f := strings.Fields(string(b))
	out := []float64{}
	for i := 0; i < 3 && i < len(f); i++ {
		x, _ := strconv.ParseFloat(f[i], 64)
		out = append(out, x)
	}
	return out
}

func readUptime(root string) int64 {
	b, _ := os.ReadFile(filepath.Join(root, "uptime"))
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	x, _ := strconv.ParseFloat(f[0], 64)
	return int64(x)
}

// temperature is the processor's (the first thermal zone: the SoC on a Raspberry Pi).
func (m *Manager) temperature() float64 {
	p := m.ThermalFile
	if p == "" {
		p = "/sys/class/thermal/thermal_zone0/temp"
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return 0
	}
	x, _ := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	return round1(x / 1000)
}
