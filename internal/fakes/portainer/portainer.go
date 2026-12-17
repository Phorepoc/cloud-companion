// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package portainer is a stand-in Portainer CE for the Services page (internal/portainer, web/test/services.sh): one environment,
// "local", with Cloud Companion's own containers (phe-cloud, phe-caddy and phecloud-worker of the compose project "phecloud") and two
// others (whoami of the stack "tools", running; backup-job, exited), an access token and the admin's password, and just the
// API calls Cloud Companion makes: sign-in, environments, containers, stacks, start, stop, restart and logs. Logs come in Docker's
// multiplexed form, as the real server sends them.
package portainer

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"

	"github.com/phorepoc/cloud-companion/internal/fakes"
)

const (
	Token    = "ptr_fake-portainer-token"      // a seeded access token
	User     = "admin"                         // the admin
	Password = "fake-portainer-admin-password" // the admin's password
	jwt      = "fake.portainer.jwt"
)

// Addr is where the real server listens over HTTP.
const Addr = ":9000"

func init() {
	fakes.Register(fakes.Fake{Name: "portainer", Run: func(ctx context.Context) error { return run(ctx, fakes.Addr("9000")) }})
}

func run(ctx context.Context, addr string) error {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	s := &http.Server{Handler: New()}
	go func() { <-ctx.Done(); s.Close() }()
	if err := s.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

type container struct {
	ID, Name, Image, Project string
	Running                  bool
	Port                     int
	Created                  int64
}

// Server is the fake.
type Server struct {
	mu     sync.Mutex
	cs     []*container
	calls  []string
	logins int
}

// Calls lists the actions taken ("stop whoami"); Logins counts the password sign-ins.
func (s *Server) Calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}
func (s *Server) Logins() int { s.mu.Lock(); defer s.mu.Unlock(); return s.logins }

// New is a fresh, seeded Portainer.
func New() *Server {
	return &Server{cs: []*container{
		{ID: "c0ffee01", Name: "phe-cloud", Image: "ghcr.io/phorepoc/phecloud:v0.2.0", Project: "phecloud", Running: true, Port: 8080, Created: 1796000000},
		{ID: "c0ffee02", Name: "phe-caddy", Image: "caddy:2", Project: "phecloud", Running: true, Port: 443, Created: 1796000100},
		{ID: "c0ffee03", Name: "phecloud-worker", Image: "ghcr.io/phorepoc/phecloud:v0.2.0", Project: "phecloud", Running: true, Created: 1796000200},
		{ID: "beef0001", Name: "whoami", Image: "traefik/whoami:v1.10", Project: "tools", Running: true, Port: 8000, Created: 1796100000},
		{ID: "beef0002", Name: "backup-job", Image: "alpine:3.20", Created: 1796200000},
	}}
}

func (s *Server) authed(r *http.Request) bool {
	return r.Header.Get("X-API-Key") == Token || r.Header.Get("Authorization") == "Bearer "+jwt
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) find(id string) *container {
	for _, c := range s.cs {
		if c.ID == id || c.Name == id {
			return c
		}
	}
	return nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := r.URL.Path
	if r.Method == "GET" && p == "/api/system/status" {
		reply(w, 200, map[string]any{"Version": "2.45.6"})
		return
	}
	if r.Method == "POST" && p == "/api/auth" {
		var in struct{ Username, Password string }
		json.NewDecoder(r.Body).Decode(&in)
		if in.Username != User || in.Password != Password {
			reply(w, 422, map[string]any{"message": "Invalid credentials", "details": "Unauthorized"})
			return
		}
		s.logins++
		reply(w, 200, map[string]any{"jwt": jwt})
		return
	}
	if !s.authed(r) {
		reply(w, 401, map[string]any{"message": "Unauthorized", "details": "A valid authorisation token is missing"})
		return
	}
	switch {
	case r.Method == "GET" && p == "/api/endpoints":
		reply(w, 200, []any{map[string]any{"Id": 1, "Name": "local", "Type": 1, "Status": 1, "URL": "unix:///var/run/docker.sock"}})
	case r.Method == "GET" && p == "/api/stacks":
		reply(w, 200, []any{map[string]any{"Id": 3, "Name": "tools", "EndpointId": 1, "Status": 1, "Type": 2}})
	case strings.HasPrefix(p, "/api/endpoints/1/docker/"):
		s.docker(w, r, strings.TrimPrefix(p, "/api/endpoints/1/docker"))
	case strings.HasPrefix(p, "/api/endpoints/"):
		reply(w, 404, map[string]any{"message": "Unable to find an environment with the specified identifier inside the database"})
	default:
		reply(w, 404, map[string]any{"message": "not found"})
	}
}

func (s *Server) docker(w http.ResponseWriter, r *http.Request, p string) {
	if r.Method == "GET" && p == "/containers/json" {
		all := r.URL.Query().Get("all") == "1"
		out := []any{}
		for _, c := range s.cs {
			if !all && !c.Running {
				continue
			}
			state, status := "exited", "Exited (0) 2 days ago"
			if c.Running {
				state, status = "running", "Up 3 hours"
			}
			ports := []any{}
			if c.Port != 0 { // as Docker lists them: once for IPv4, once for IPv6
				ports = append(ports, map[string]any{"IP": "0.0.0.0", "PrivatePort": c.Port, "PublicPort": c.Port, "Type": "tcp"},
					map[string]any{"IP": "::", "PrivatePort": c.Port, "PublicPort": c.Port, "Type": "tcp"})
			}
			labels := map[string]string{}
			if c.Project != "" {
				labels["com.docker.compose.project"] = c.Project
			}
			out = append(out, map[string]any{"Id": c.ID, "Names": []string{"/" + c.Name}, "Image": c.Image, "State": state, "Status": status,
				"Created": c.Created, "Ports": ports, "Labels": labels})
		}
		reply(w, 200, out)
		return
	}
	rest, ok := strings.CutPrefix(p, "/containers/")
	id, what, _ := strings.Cut(rest, "/")
	c := s.find(id)
	if !ok || c == nil {
		reply(w, 404, map[string]any{"message": "No such container: " + id})
		return
	}
	switch {
	case r.Method == "GET" && what == "logs":
		w.Header().Set("Content-Type", "application/vnd.docker.multiplexed-stream")
		frame := func(stream byte, line string) {
			h := make([]byte, 8)
			h[0] = stream
			binary.BigEndian.PutUint32(h[4:], uint32(len(line)))
			w.Write(append(h, line...))
		}
		frame(1, c.Name+" started\n")
		frame(2, c.Name+" warning: nothing to do\n")
		frame(1, c.Name+" ready\n")
	case r.Method == "POST" && (what == "start" || what == "stop" || what == "restart"):
		s.calls = append(s.calls, what+" "+c.Name)
		if (what == "start" && c.Running) || (what == "stop" && !c.Running) {
			w.WriteHeader(304)
			return
		}
		c.Running = what != "stop"
		w.WriteHeader(204)
	default:
		reply(w, 404, map[string]any{"message": "page not found"})
	}
}
