// SPDX-License-Identifier: AGPL-3.0-only
package host

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// a /proc with two cores and two processes, the second in a container
func writeProc(t *testing.T, root string, core0, core1 [2]int, ticks1, ticks2 int) {
	t.Helper()
	w := func(name, body string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	line := func(n string, c [2]int) string { // busy in user time, the rest idle
		return n + " " + itoa(c[0]) + " 0 0 " + itoa(c[1]-c[0]) + " 0 0 0 0 0 0\n"
	}
	w("stat", "cpu  0 0 0 0 0 0 0 0 0 0\n"+line("cpu0", core0)+line("cpu1", core1)+"intr 1 2\n")
	w("meminfo", "MemTotal:  8000000 kB\nMemFree: 1000000 kB\nMemAvailable:  6000000 kB\nBuffers: 100000 kB\nCached: 900000 kB\nSwapTotal: 1000 kB\nSwapFree: 400 kB\n")
	w("loadavg", "0.50 0.25 0.10 1/200 999\n")
	w("uptime", "3600.5 100.0\n")
	stat := func(pid int, name string, ticks, rss int) string {
		return itoa(pid) + " (" + name + ") S 1 1 1 0 -1 0 0 0 0 0 " + itoa(ticks) + " 0 0 0 20 0 1 0 100 1000 " + itoa(rss) + " 0\n"
	}
	w("1/stat", stat(1, "init (x)", ticks1, 10))
	w("1/comm", "init\n")
	w("1/cmdline", "/sbin/init\x00splash\x00")
	w("1/status", "Name: init\nUid:\t0\t0\t0\t0\n")
	w("1/cgroup", "0::/init.scope\n")
	w("42/stat", stat(42, "firefox", ticks2, 1000))
	w("42/comm", "firefox\n")
	w("42/cmdline", "firefox-esr\x00")
	w("42/status", "Name: firefox\nUid:\t1000\t1000\t1000\t1000\n")
	w("42/cgroup", "0::/system.slice/docker-0123456789ab"+"cdef0123456789abcdef0123456789abcdef0123456789abcdef0123.scope\n")
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

func TestUsage(t *testing.T) {
	d := &fakeDocker{}
	m, srv := newTestManager(t, d)
	m.ProcRoot = t.TempDir()
	m.ThermalFile = filepath.Join(m.ProcRoot, "temp")
	os.WriteFile(m.ThermalFile, []byte("51234\n"), 0o644)
	writeProc(t, m.ProcRoot, [2]int{100, 1000}, [2]int{100, 1000}, 10, 10)
	if _, err := m.Usage(context.Background()); err != nil { // the first look, to compare with
		t.Fatal(err)
	}
	// 100 jiffies later on each core: core 0 was busy 50, core 1 busy 10; the processes took 30 and 20
	writeProc(t, m.ProcRoot, [2]int{150, 1100}, [2]int{110, 1100}, 40, 30)
	code, j := call(t, srv, "GET", "/v1/usage", "")
	if code != http.StatusOK {
		t.Fatalf("usage: %d %v", code, j)
	}
	b, _ := json.Marshal(j)
	var u Usage
	json.Unmarshal(b, &u)
	if u.CPU != 30 || len(u.Cores) != 2 || u.Cores[0] != 50 || u.Cores[1] != 10 {
		t.Errorf("processor: %v %v", u.CPU, u.Cores)
	}
	if u.Memory.Total != 8000000*1024 || u.Memory.Used != 2000000*1024 || u.Memory.Cache != 1000000*1024 || u.Memory.SwapUsed != 600*1024 {
		t.Errorf("memory: %+v", u.Memory)
	}
	if u.Temperature != 51.2 || u.Uptime != 3600 || len(u.Load) != 3 || u.Load[0] != 0.5 {
		t.Errorf("temperature %v, uptime %v, load %v", u.Temperature, u.Uptime, u.Load)
	}
	if len(u.Processes) != 2 {
		t.Fatalf("processes: %+v", u.Processes)
	}
	p, q := u.Processes[0], u.Processes[1] // the busiest first
	if p.PID != 1 || p.Name != "init" || p.Command != "/sbin/init splash" || p.User != "root" || p.CPU != 15 || p.Container != "" {
		t.Errorf("init: %+v", p)
	}
	if q.PID != 42 || q.CPU != 10 || q.Memory != 1000*int64(os.Getpagesize()) || q.Container != "0123456789ab" {
		t.Errorf("firefox: %+v", q)
	}
}
