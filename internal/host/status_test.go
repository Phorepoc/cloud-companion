// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package host

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"
)

// statusDocker answers what status.go asks: the services of the profiles named, the project's containers, their logs.
type statusDocker struct {
	ctrs string
	logs []string // the containers whose logs were read
}

func (d *statusDocker) Run(ctx context.Context, dir string, args []string, out io.Writer) error {
	switch {
	case slices.Contains(args, "config"):
		svc := map[string]string{"signal": "signal-cli", "android": "redroid dockerproxy android", "hub": "stalwart zpush", "hub-legacy": "legacytls", "db-postgres": "postgres"}
		io.WriteString(out, "phecloud\n")
		for i, a := range args {
			if a == "--profile" {
				io.WriteString(out, strings.ReplaceAll(svc[args[i+1]], " ", "\n")+"\n")
			}
		}
	case args[0] == "ps":
		io.WriteString(out, "a b c d e\n")
	case args[0] == "inspect":
		io.WriteString(out, d.ctrs)
	case args[0] == "logs":
		d.logs = append(d.logs, args[len(args)-1])
		io.WriteString(out, "signal-cli: cannot reach the account\n")
	}
	return nil
}

func (d *statusDocker) RunEnv(ctx context.Context, dir string, env, args []string, out io.Writer) error {
	return d.Run(ctx, dir, args, out)
}

func TestFeatureStatuses(t *testing.T) {
	d := &statusDocker{ctrs: "/phe-cloud|phecloud|running|0|0|2026-12-20T01:46:00.5Z|healthy|\n" +
		"/phe-redroid|redroid|exited|137|0|2026-12-20T01:46:01Z||true\n" +
		"/phe-android|android|running|0|0|2026-12-20T01:46:01Z||\n" +
		"/phe-dockerproxy|dockerproxy|running|0|0|2026-12-20T01:46:01Z||\n" +
		"/phe-signal-cli|signal-cli|restarting|1|7|2026-12-20T01:46:02Z||\n"}
	m := &Manager{Cat: realCatalogue(t), Run: d, state: State{Features: map[string]map[string]string{"core": {}, "android": {}, "signal": {}, "hub-legacy": {}}}}
	st, err := m.FeatureStatuses(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]FeatureStatus{}
	for _, f := range st {
		by[f.ID] = f
	}
	if f := by["core"]; f.State != "ok" || len(f.Containers) != 1 || f.Containers[0].StartedAt.IsZero() {
		t.Errorf("Cloud Companion: %+v", f)
	}
	if f := by["android"]; f.State != "parked" || len(f.Containers) != 3 || !strings.Contains(f.Message, "starts again") || f.Logs != "" {
		t.Errorf("Android parked by its bridge is not shown as parked: %+v", f)
	}
	if f := by["signal"]; f.State != "failing" || !strings.Contains(f.Message, "keeps stopping and starting again") || !strings.Contains(f.Message, "7 restarts") ||
		!strings.Contains(f.Logs, "cannot reach the account") || f.Containers[0].ExitCode != 1 {
		t.Errorf("a restarting Signal: %+v", f)
	}
	// hub-legacy adds legacytls to hub's services: only its own one, which is not there
	if f := by["hub-legacy"]; f.State != "failing" || len(f.Containers) != 1 || f.Containers[0].State != "missing" {
		t.Errorf("hub-legacy: %+v", f)
	}
	if f := by["hub"]; f.State != "failing" || len(f.Containers) != 2 { // required by hub-legacy, so on; none of its containers
		t.Errorf("hub: %+v", f)
	}
	if !slices.Equal(d.logs, []string{"phe-signal-cli"}) {
		t.Errorf("logs read of %v; only the failing containers'", d.logs)
	}
}

func TestParseContainer(t *testing.T) {
	for line, want := range map[string]string{
		"/x|x|running|0|0|2026-12-20T01:46:00Z|starting|":  "starting",
		"/x|x|running|0|0|2026-12-20T01:46:00Z|unhealthy|": "unhealthy",
		"/x|x|exited|0|0|0001-01-01T00:00:00Z||":           "stopped",
		"/x|x|exited|139|0|2026-12-20T01:46:00Z||":         "failed",
		"/x|x|paused|0|0|2026-12-20T01:46:00Z||true":       "parked",
		"/x|x|created|0|0|0001-01-01T00:00:00Z||":          "starting",
	} {
		c, ok := parseContainer(line)
		if !ok || c.State != want {
			t.Errorf("%s: %s, want %s", line, c.State, want)
		}
		if (want == "stopped" || want == "failed" || want == "unhealthy") && c.Problem == "" {
			t.Errorf("%s: no words for what is wrong", line)
		}
	}
	if c, _ := parseContainer("/x|x|exited|139|0|0001-01-01T00:00:00Z||"); !c.StartedAt.IsZero() || !strings.Contains(c.Problem, "crashed") {
		t.Errorf("%+v", c)
	}
}
