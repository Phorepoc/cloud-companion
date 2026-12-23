// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

// The board's host manager (docs/host-manager.md, cmd/phehost), for the owner's Features and System pages. On a board the manager's
// socket is mounted into this container (docker-compose.board.yml); elsewhere there is none and the pages say the server is set up
// by hand. Only these calls go through, only for an admin device.
//
//	GET    /phe/host                 -> {available, system?}
//	GET    /phe/host/usage           -> the manager's /v1/usage (processor, memory, processes)
//	GET    /phe/host/features        -> the manager's /v1/features
//	GET    /phe/host/features/status -> the manager's /v1/features/status (how each installed feature is doing)
//	POST   /phe/host/features/{id}   {settings} -> a job
//	DELETE /phe/host/features/{id}   -> a job
//	GET    /phe/host/jobs            -> the jobs still running (a page opened during one follows it)
//	GET    /phe/host/jobs/{id}       -> the job (?wait=1: when it has ended)

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

type hostAPI struct {
	a    *auth
	sock string
	c    *http.Client
}

func newHostAPI(a *auth, sock string) *hostAPI {
	go markOwned(a, sock)
	return &hostAPI{a: a, sock: sock, c: newHostClient(sock)}
}

func newHostClient(sock string) *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		},
	}}
}

var hostID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

func (h *hostAPI) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /phe/host", func(w http.ResponseWriter, r *http.Request) {
		if !h.a.adminDevice(r) {
			bad(w, 403, "only an admin device can do this")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		res, err := h.do(ctx, "GET", "/v1/system", nil)
		if err != nil {
			// a board mounts the socket's folder into this container (docker-compose.board.yml), so the folder is there even while
			// the manager is stopped or restarting and its socket is gone; a server set up by hand has neither
			_, statErr := os.Stat(filepath.Dir(h.sock))
			if statErr == nil {
				slog.Warn("the host manager doesn't answer", "socket", h.sock, "err", err)
			}
			reply(w, 200, map[string]any{"available": false, "board": statErr == nil})
			return
		}
		defer res.Body.Close()
		var sys map[string]any
		json.NewDecoder(res.Body).Decode(&sys)
		reply(w, 200, map[string]any{"available": true, "system": sys})
	})
	mux.HandleFunc("GET /phe/host/usage", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "GET", "/v1/usage") })
	mux.HandleFunc("GET /phe/host/features", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "GET", "/v1/features") })
	mux.HandleFunc("GET /phe/host/features/status", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "GET", "/v1/features/status") })
	mux.HandleFunc("POST /phe/host/features/{id}", func(w http.ResponseWriter, r *http.Request) {
		h.passID(w, r, "POST", "/v1/features/")
	})
	mux.HandleFunc("DELETE /phe/host/features/{id}", func(w http.ResponseWriter, r *http.Request) {
		h.passID(w, r, "DELETE", "/v1/features/")
	})
	// backups (internal/host/backup.go)
	mux.HandleFunc("GET /phe/host/backup", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "GET", "/v1/backup") })
	mux.HandleFunc("PUT /phe/host/backup", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "PUT", "/v1/backup") })
	mux.HandleFunc("POST /phe/host/backup/run", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "POST", "/v1/backup/run") })
	mux.HandleFunc("GET /phe/host/backup/snapshots", func(w http.ResponseWriter, r *http.Request) {
		h.pass(w, r, "GET", "/v1/backup/snapshots")
	})
	mux.HandleFunc("GET /phe/host/backup/usb", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "GET", "/v1/backup/usb") })
	mux.HandleFunc("GET /phe/host/ssh", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "GET", "/v1/ssh") })
	mux.HandleFunc("PUT /phe/host/ssh", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "PUT", "/v1/ssh") })
	mux.HandleFunc("GET /phe/host/settings", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "GET", "/v1/settings") })
	mux.HandleFunc("PUT /phe/host/settings", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "PUT", "/v1/settings") })
	mux.HandleFunc("GET /phe/host/system", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "GET", "/v1/system") })
	// the Tailscale feature's connection (internal/host/tailscale.go)
	mux.HandleFunc("GET /phe/host/tailscale", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "GET", "/v1/tailscale") })
	mux.HandleFunc("POST /phe/host/tailscale/connect", func(w http.ResponseWriter, r *http.Request) {
		h.pass(w, r, "POST", "/v1/tailscale/connect")
	})
	mux.HandleFunc("PUT /phe/host/tailscale/name", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "PUT", "/v1/tailscale/name") })
	mux.HandleFunc("POST /phe/host/tailscale/disconnect", func(w http.ResponseWriter, r *http.Request) {
		h.pass(w, r, "POST", "/v1/tailscale/disconnect")
	})
	mux.HandleFunc("GET /phe/host/update", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "GET", "/v1/update") })
	mux.HandleFunc("PUT /phe/host/update", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "PUT", "/v1/update") })
	mux.HandleFunc("POST /phe/host/update", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "POST", "/v1/update") })
	mux.HandleFunc("POST /phe/host/update/check", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "POST", "/v1/update/check") })
	mux.HandleFunc("GET /phe/host/jobs", func(w http.ResponseWriter, r *http.Request) { h.pass(w, r, "GET", "/v1/jobs") })
	mux.HandleFunc("GET /phe/host/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		q := ""
		if r.URL.Query().Get("wait") == "1" {
			q = "?wait=1"
		}
		id := r.PathValue("id")
		if !hostID.MatchString(id) {
			bad(w, 400, "bad id")
			return
		}
		h.pass(w, r, "GET", "/v1/jobs/"+id+q)
	})
}

func (h *hostAPI) passID(w http.ResponseWriter, r *http.Request, method, prefix string) {
	id := r.PathValue("id")
	if !hostID.MatchString(id) {
		bad(w, 400, "bad id")
		return
	}
	h.pass(w, r, method, prefix+url.PathEscape(id))
}

// pass sends the request on to the manager and its answer back.
func (h *hostAPI) pass(w http.ResponseWriter, r *http.Request, method, path string) {
	if !h.a.adminDevice(r) {
		bad(w, 403, "only an admin device can do this")
		return
	}
	var body io.Reader
	if method == "POST" || method == "PUT" {
		body = http.MaxBytesReader(w, r.Body, 64<<10)
	}
	res, err := h.do(r.Context(), method, path, body)
	if err != nil {
		bad(w, 503, "the board's manager is not reachable")
		return
	}
	defer res.Body.Close()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(res.StatusCode)
	io.Copy(w, io.LimitReader(res.Body, 4<<20))
}

func (h *hostAPI) do(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://phehost"+path, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return h.c.Do(req)
}

// markOwned tells the host manager over its socket whether the server has an owner: not yet, again and again (the manager may
// start after this, or again), so that its setup page stays or comes back; then that it has one, so that the page stops handing over
// the first-owner link (internal/host/setup.go). A server set up by hand has no socket folder and this stops at once.
func markOwned(a *auth, sock string) {
	h := newHostClient(sock)
	for {
		if _, err := os.Stat(filepath.Dir(sock)); err != nil {
			return
		}
		owned, err := a.st.Owned()
		if err != nil { // the database can't say now: neither do we
			time.Sleep(3 * time.Second)
			continue
		}
		method := "DELETE"
		if owned {
			method = "POST"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		req, _ := http.NewRequestWithContext(ctx, method, "http://phehost/v1/owned", nil)
		res, err := h.Do(req)
		cancel()
		if err == nil {
			res.Body.Close()
			if owned && res.StatusCode < 300 {
				return
			}
		}
		time.Sleep(3 * time.Second)
	}
}
