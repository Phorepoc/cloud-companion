// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package host

// How each installed feature is doing: its containers (running, parked, restarting, stopped), their exit codes, restarts and last
// start, the end of their logs when something is wrong and a plain sentence saying what. Only Cloud Companion itself (the core
// features of the catalogue, `core: true`) decides whether an update worked: a feature that fails shows here, on the Features page,
// and never stops the manager or rolls an update back.

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// OnDemandLabel marks a container that is stopped while nobody uses it (Android's Redroid, parked by its bridge): stopped, it is
// "parked", not broken.
const OnDemandLabel = "cloud.phorepoc.on-demand"

// Container is one container of the compose project as docker inspect sees it.
type Container struct {
	Name      string    `json:"name"`
	Service   string    `json:"service"`
	State     string    `json:"state"` // running, starting (running, health check not passed yet), unhealthy, restarting, parked, stopped, failed, missing
	ExitCode  int       `json:"exitCode,omitempty"`
	Restarts  int       `json:"restarts,omitempty"`
	StartedAt time.Time `json:"startedAt,omitzero"`
	Problem   string    `json:"problem,omitempty"` // what is wrong, in plain words
	onDemand  bool
}

// FeatureStatus is how an installed feature is doing. State: ok, starting, parked, failing.
type FeatureStatus struct {
	ID         string      `json:"id"`
	State      string      `json:"state"`
	Message    string      `json:"message,omitempty"`
	Containers []Container `json:"containers"`
	Logs       string      `json:"logs,omitempty"` // the end of the logs of the containers that are not well
}

const inspectFormat = `{{.Name}}|{{index .Config.Labels "com.docker.compose.service"}}|{{.State.Status}}|{{.State.ExitCode}}|{{.RestartCount}}|{{.State.StartedAt}}|{{if .State.Health}}{{.State.Health.Status}}{{end}}|{{index .Config.Labels "` + OnDemandLabel + `"}}`

// projectContainers lists the compose project's containers by service.
func (m *Manager) projectContainers(ctx context.Context) (map[string]Container, error) {
	var ids bytes.Buffer
	if err := m.Run.Run(ctx, m.ComposeDir, []string{"ps", "-a", "--filter", "label=com.docker.compose.project=" + Project, "--format", "{{.ID}}"}, &ids); err != nil {
		return nil, fmt.Errorf("docker ps: %w", err)
	}
	out := map[string]Container{}
	if len(strings.Fields(ids.String())) == 0 {
		return out, nil
	}
	var b bytes.Buffer
	if err := m.Run.Run(ctx, m.ComposeDir, append([]string{"inspect", "-f", inspectFormat}, strings.Fields(ids.String())...), &b); err != nil {
		return nil, fmt.Errorf("docker inspect: %w", err)
	}
	for _, l := range strings.Split(b.String(), "\n") {
		if c, ok := parseContainer(l); ok {
			out[c.Service] = c
		}
	}
	return out, nil
}

func parseContainer(l string) (Container, bool) {
	f := strings.Split(strings.TrimSpace(l), "|")
	if len(f) != 8 || f[1] == "" {
		return Container{}, false
	}
	c := Container{Name: strings.TrimPrefix(f[0], "/"), Service: f[1]}
	c.ExitCode, _ = strconv.Atoi(f[3])
	c.Restarts, _ = strconv.Atoi(f[4])
	if t, err := time.Parse(time.RFC3339Nano, f[5]); err == nil && t.Year() > 1 {
		c.StartedAt = t
	}
	c.onDemand = f[7] == "true"
	health := f[6]
	switch f[2] {
	case "running":
		switch health {
		case "starting":
			c.State = "starting"
		case "unhealthy":
			c.State, c.Problem = "unhealthy", c.Name+" is running but its health check fails"
		default:
			c.State = "running"
		}
	case "restarting":
		c.State, c.Problem = "restarting", fmt.Sprintf("%s keeps stopping and starting again (%s, %d restarts)", c.Name, exitWords(c.ExitCode), c.Restarts)
	case "created":
		c.State = "starting"
	case "paused", "exited":
		switch {
		case c.onDemand:
			c.State = "parked"
		case c.ExitCode == 0:
			c.State, c.Problem = "stopped", c.Name+" is stopped"
		default:
			c.State, c.Problem = "failed", fmt.Sprintf("%s stopped: %s", c.Name, exitWords(c.ExitCode))
		}
	default: // dead, removing
		c.State, c.Problem = "failed", fmt.Sprintf("%s is %s", c.Name, f[2])
	}
	return c, true
}

func exitWords(code int) string {
	switch code {
	case 0:
		return "it ended"
	case 137:
		return "it was killed (out of memory, or stopped by force; exit code 137)"
	case 139:
		return "it crashed (exit code 139)"
	case 143:
		return "it was told to stop (exit code 143)"
	}
	return fmt.Sprintf("it ended with an error (exit code %d)", code)
}

// coreServices are Cloud Companion's own services: those of the core features (and what they require), no feature's.
func (m *Manager) coreServices(ctx context.Context) ([]string, error) {
	var core []string
	for _, id := range m.Cat.IDs() {
		if m.Cat.Get(id).Core {
			core = append(core, id)
		}
	}
	ids, err := m.Cat.Closure(core)
	if err != nil {
		return nil, err
	}
	return m.services(ctx, ids)
}

// coreProblem says why Cloud Companion itself is not up ("" when it is): phe-cloud's health check and every core service running.
func (m *Manager) coreProblem(ctx context.Context) string {
	if h := m.Health(ctx); h != "healthy" && h != "running" {
		return "Cloud Companion is " + h
	}
	svc, err := m.coreServices(ctx)
	if err != nil {
		return err.Error()
	}
	cs, err := m.projectContainers(ctx)
	if err != nil {
		return err.Error()
	}
	for _, s := range svc {
		c, ok := cs[s]
		switch {
		case !ok:
			if len(cs) > 0 { // a fake or an old Docker that lists nothing is judged by the health check alone
				return s + " has no container"
			}
		case c.State != "running":
			return fmt.Sprintf("%s is %s", c.Name, c.State)
		}
	}
	return ""
}

// FeatureStatuses is how each installed feature is doing (Cloud Companion itself first).
func (m *Manager) FeatureStatuses(ctx context.Context) ([]FeatureStatus, error) {
	m.mu.Lock()
	on := m.enabled(m.state)
	m.mu.Unlock()
	cs, err := m.projectContainers(ctx)
	if err != nil {
		return nil, err
	}
	coreSvc, err := m.coreServices(ctx)
	if err != nil {
		return nil, err
	}
	all, err := m.Cat.Closure(on)
	if err != nil {
		return nil, err
	}
	out := []FeatureStatus{}
	for _, id := range all {
		f := m.Cat.Get(id)
		var own []string
		if f.Core {
			own = coreSvc
		} else {
			// a feature's own services: what it adds to what it requires (and to Cloud Companion)
			mine, err := m.services(ctx, []string{id})
			if err != nil {
				return nil, err
			}
			base, err := m.services(ctx, f.Requires)
			if err != nil {
				return nil, err
			}
			for _, s := range mine {
				if !slices.Contains(base, s) && !slices.Contains(coreSvc, s) {
					own = append(own, s)
				}
			}
		}
		st := m.featureStatus(ctx, id, own, cs)
		if id == TailscaleFeature && st.State == "ok" { // running is not yet connected
			st.Message = m.tailscaleNote(ctx)
		}
		out = append(out, st)
	}
	return out, nil
}

func (m *Manager) featureStatus(ctx context.Context, id string, services []string, cs map[string]Container) FeatureStatus {
	st := FeatureStatus{ID: id, State: "ok", Containers: []Container{}}
	var bad []string
	for _, s := range services {
		c, ok := cs[s]
		if !ok {
			c = Container{Service: s, State: "missing", Problem: s + " isn't there (it was never started, or was removed)"}
		}
		st.Containers = append(st.Containers, c)
		switch {
		case c.Problem != "":
			if st.State != "failing" {
				st.Message = c.Problem
			}
			st.State = "failing"
			if ok {
				bad = append(bad, c.Name)
			}
		case c.State == "starting" && st.State != "failing":
			st.State, st.Message = "starting", c.Name+" is starting"
		case c.State == "parked" && st.State == "ok":
			st.State, st.Message = "parked", "Parked while nobody uses it: it starts again when it's opened"
		}
	}
	for _, n := range bad {
		st.Logs += "── " + n + "\n" + strings.TrimRight(m.Logs(ctx, n, 40), "\n") + "\n"
	}
	return st
}
