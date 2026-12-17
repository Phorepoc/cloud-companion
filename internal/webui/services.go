// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

// The Services page (owner only): the containers of a Portainer server (internal/portainer), Cloud Companion's own and the
// others, with start, stop, restart and their logs. Portainer is set by the environment (the board's Portainer feature,
// docker-compose.portainer.yml, or PHECLOUD_PORTAINER_* on a server of your own), or else on the page: its address and an
// access token, the token sealed by the vault like the accounts' passwords.
//
//	GET  /phe/services/config                  {configured, fromEnv, url, insecure, hasToken, canKeepKeys}
//	POST /phe/services/config                  {url, token, insecure} tried first; an empty token keeps the stored one; {clear: true} forgets it all
//	GET  /phe/services?endpoint=               {configured, open, endpoints, endpoint, containers, stacks}
//	POST /phe/services/{endpoint}/{id}/{action} start, stop or restart a container
//	GET  /phe/services/{endpoint}/{id}/logs    {logs}: its last 200 lines

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/phorepoc/cloud-companion/internal/connectors"
	"github.com/phorepoc/cloud-companion/internal/portainer"
	"github.com/phorepoc/cloud-companion/internal/store"
)

type servicesAPI struct {
	a   *auth
	st  *store.Store
	v   *connectors.Vault // seals the access token; nil: only the environment can set Portainer
	env func(string) string

	mu  sync.Mutex
	c   *portainer.Client
	key string // the configuration c was made for
}

const (
	portainerSetting    = "portainer"
	portainerKeySetting = "portainer.token"
	servicesLogLines    = 200
)

func newServicesAPI(a *auth, st *store.Store, v *connectors.Vault) *servicesAPI {
	return &servicesAPI{a: a, st: st, v: v, env: os.Getenv}
}

// fromEnv is the environment's Portainer, if it names one.
func (sa *servicesAPI) fromEnv() (portainer.Config, bool) {
	u := sa.env("PHECLOUD_PORTAINER_URL")
	if u == "" {
		return portainer.Config{}, false
	}
	cfg := portainer.Config{URL: u, Token: sa.env("PHECLOUD_PORTAINER_TOKEN"), Password: sa.env("PHECLOUD_PORTAINER_PASSWORD")}
	if cfg.Password != "" {
		cfg.Username = sa.env("PHECLOUD_PORTAINER_USER")
		if cfg.Username == "" {
			cfg.Username = "admin"
		}
	}
	cfg.Insecure, _ = strconv.ParseBool(sa.env("PHECLOUD_PORTAINER_INSECURE"))
	return cfg, true
}

// stored is the configuration set on the page, its token opened.
func (sa *servicesAPI) stored() portainer.Config {
	var cfg portainer.Config
	if s := sa.st.Setting(portainerSetting); s != "" {
		_ = json.Unmarshal([]byte(s), &cfg)
	}
	if k := sa.st.Setting(portainerKeySetting); k != "" && sa.v != nil {
		if b, err := base64.StdEncoding.DecodeString(k); err == nil {
			if plain, err := sa.v.Open(b); err == nil {
				cfg.Token = string(plain)
			}
		}
	}
	return cfg
}

func (sa *servicesAPI) config() (cfg portainer.Config, env bool) {
	if cfg, ok := sa.fromEnv(); ok {
		return cfg, true
	}
	return sa.stored(), false
}

// client is the Portainer client of the current configuration, or nil when there is none.
func (sa *servicesAPI) client() *portainer.Client {
	cfg, _ := sa.config()
	if cfg.Check() != nil {
		return nil
	}
	b, _ := json.Marshal([]any{cfg.URL, cfg.Token, cfg.Username, cfg.Password, cfg.Insecure})
	sa.mu.Lock()
	defer sa.mu.Unlock()
	if sa.c == nil || sa.key != string(b) {
		sa.c, sa.key = portainer.New(cfg), string(b)
	}
	return sa.c
}

// open is the address of Portainer's own pages for the owner's browser: PHECLOUD_PORTAINER_PUBLIC_URL, else this server's
// name with PHECLOUD_PORTAINER_PUBLIC_PORT (a board's Portainer, on its own port), else the address Cloud Companion uses.
func (sa *servicesAPI) open(r *http.Request, cfg portainer.Config) string {
	if u := sa.env("PHECLOUD_PORTAINER_PUBLIC_URL"); u != "" {
		return u
	}
	if p := sa.env("PHECLOUD_PORTAINER_PUBLIC_PORT"); p != "" {
		h := infoOf(r).Host
		if hh, _, err := net.SplitHostPort(h); err == nil {
			h = hh
		}
		if strings.Contains(h, ":") {
			h = "[" + h + "]"
		}
		return "https://" + h + ":" + p
	}
	return strings.TrimRight(cfg.URL, "/")
}

// failed answers a Portainer error in words for the page.
func failed(w http.ResponseWriter, err error) {
	var pe *portainer.Error
	switch {
	case errors.Is(err, portainer.ErrAuth):
		bad(w, 502, "Portainer refused the access token. Check it in Portainer, under My account, Access tokens.")
	case errors.As(err, &pe) && pe.Code == 404:
		bad(w, 404, pe.Msg)
	case errors.As(err, &pe):
		bad(w, 502, pe.Msg)
	default:
		bad(w, 502, "Portainer is not reachable. Check that it is running and that its address is correct.")
	}
}

func (sa *servicesAPI) routes(mux *http.ServeMux) {
	owner := func(w http.ResponseWriter, r *http.Request) bool {
		if !sa.a.adminDevice(r) {
			bad(w, 403, "sign in as the owner")
			return false
		}
		return true
	}
	mux.HandleFunc("GET /phe/services/config", func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		cfg, env := sa.config()
		reply(w, 200, map[string]any{"configured": cfg.Check() == nil, "fromEnv": env, "url": cfg.URL, "insecure": cfg.Insecure,
			"hasToken": cfg.Token != "" || cfg.Password != "", "canKeepKeys": sa.v != nil})
	})
	mux.HandleFunc("POST /phe/services/config", func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		if _, env := sa.fromEnv(); env {
			bad(w, 409, "Portainer is set by the server's configuration (PHECLOUD_PORTAINER_URL)")
			return
		}
		var in struct {
			URL      string `json:"url"`
			Token    string `json:"token"`
			Insecure bool   `json:"insecure"`
			Clear    bool   `json:"clear"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		if in.Clear {
			sa.st.SetSetting(portainerSetting, "")
			sa.st.SetSetting(portainerKeySetting, "")
			reply(w, 200, map[string]any{"configured": false})
			return
		}
		if sa.v == nil {
			bad(w, 400, "this server cannot keep access tokens (no vault configured)")
			return
		}
		cfg := portainer.Config{URL: strings.TrimSpace(in.URL), Token: strings.TrimSpace(in.Token), Insecure: in.Insecure}
		if cfg.Token == "" {
			cfg.Token = sa.stored().Token
		}
		if err := cfg.Check(); err != nil {
			bad(w, 400, err.Error())
			return
		}
		// tried before it is kept: a wrong address or token fails here, not on every visit
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		if _, err := portainer.New(cfg).Endpoints(ctx); err != nil {
			failed(w, err)
			return
		}
		b, _ := json.Marshal(cfg) // the address and the certificate choice; the token is sealed apart
		if err := sa.st.SetSetting(portainerSetting, string(b)); err != nil {
			bad(w, 500, "could not save the settings")
			return
		}
		sa.st.SetSetting(portainerKeySetting, base64.StdEncoding.EncodeToString(sa.v.Seal([]byte(cfg.Token))))
		reply(w, 200, map[string]any{"configured": true, "url": cfg.URL, "insecure": cfg.Insecure, "hasToken": true})
	})
	mux.HandleFunc("GET /phe/services", func(w http.ResponseWriter, r *http.Request) {
		if !owner(w, r) {
			return
		}
		c := sa.client()
		if c == nil {
			reply(w, 200, map[string]any{"configured": false})
			return
		}
		cfg, _ := sa.config()
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		eps, err := c.Endpoints(ctx)
		if err != nil {
			failed(w, err)
			return
		}
		out := map[string]any{"configured": true, "open": sa.open(r, cfg), "endpoints": eps, "containers": []portainer.Container{}, "stacks": []portainer.Stack{}}
		if len(eps) == 0 {
			reply(w, 200, out)
			return
		}
		ep := eps[0].ID
		if n, err := strconv.Atoi(r.URL.Query().Get("endpoint")); err == nil && slices.ContainsFunc(eps, func(e portainer.Endpoint) bool { return e.ID == n }) {
			ep = n
		}
		out["endpoint"] = ep
		cs, err := c.Containers(ctx, ep)
		if err != nil {
			failed(w, err)
			return
		}
		out["containers"] = cs
		if st, err := c.Stacks(ctx); err == nil { // stacks are extra: a Portainer that hides them still lists its containers
			mine := []portainer.Stack{}
			for _, s := range st {
				if s.Endpoint == ep {
					mine = append(mine, s)
				}
			}
			out["stacks"] = mine
		}
		reply(w, 200, out)
	})
	target := func(w http.ResponseWriter, r *http.Request) (*portainer.Client, int, string, bool) {
		if !owner(w, r) {
			return nil, 0, "", false
		}
		ep, err := strconv.Atoi(r.PathValue("endpoint"))
		id := r.PathValue("id")
		if err != nil || !portainer.ValidID(id) {
			bad(w, 400, "no such container")
			return nil, 0, "", false
		}
		c := sa.client()
		if c == nil {
			bad(w, 409, "Portainer is not set up")
			return nil, 0, "", false
		}
		return c, ep, id, true
	}
	mux.HandleFunc("POST /phe/services/{endpoint}/{id}/{action}", func(w http.ResponseWriter, r *http.Request) {
		c, ep, id, ok := target(w, r)
		if !ok {
			return
		}
		act := r.PathValue("action")
		if !slices.Contains(portainer.Actions, act) {
			bad(w, 400, "the action is start, stop or restart")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second) // a stop waits for the container to end
		defer cancel()
		if err := c.Act(ctx, ep, id, act); err != nil {
			failed(w, err)
			return
		}
		reply(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("GET /phe/services/{endpoint}/{id}/logs", func(w http.ResponseWriter, r *http.Request) {
		c, ep, id, ok := target(w, r)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		logs, err := c.Logs(ctx, ep, id, servicesLogLines)
		if err != nil {
			failed(w, err)
			return
		}
		reply(w, 200, map[string]any{"logs": logs})
	})
}
