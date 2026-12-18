// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

// Where a paired phone finds this server's language models (docs/ai.md). Cloud Companion does not run or proxy them: the board's
// AI feature (docker-compose.ai.yml: Ollama behind Open WebUI) or a server of your own does, and the phone talks to it
// directly with its own Open WebUI API key. This only tells the phone where, so it need not be typed in.
//
//	GET /phe/ai   (signed device) -> {configured, kind: "open-webui"|"ollama", url, reachable}
//
// Set by the environment: PHECLOUD_AI_URL (how Cloud Companion reaches it, to check it answers), PHECLOUD_AI_KIND (default
// open-webui), and the address for phones: PHECLOUD_AI_PUBLIC_URL, else this server's name on PHECLOUD_AI_PUBLIC_PORT (the
// board's feature, port 3000), else PHECLOUD_AI_URL.

import (
	"context"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

type aiAPI struct {
	a   *auth
	env func(string) string
	hc  *http.Client
}

func newAIAPI(a *auth) *aiAPI {
	return &aiAPI{a: a, env: os.Getenv, hc: &http.Client{Timeout: 3 * time.Second}}
}

// health is what each kind answers without an account.
var aiHealth = map[string]string{"open-webui": "/health", "ollama": "/api/version"}

func (ai *aiAPI) kind() string {
	k := strings.ToLower(strings.TrimSpace(ai.env("PHECLOUD_AI_KIND")))
	if k == "" {
		return "open-webui"
	}
	return k
}

// public is the address a phone uses, as open() does for Portainer: on a board, this server's name on the feature's port.
func (ai *aiAPI) public(r *http.Request) string {
	if u := ai.env("PHECLOUD_AI_PUBLIC_URL"); u != "" {
		return strings.TrimRight(u, "/")
	}
	if p := ai.env("PHECLOUD_AI_PUBLIC_PORT"); p != "" {
		h := infoOf(r).Host
		if hh, _, err := net.SplitHostPort(h); err == nil {
			h = hh
		}
		if strings.Contains(h, ":") {
			h = "[" + h + "]"
		}
		return "http://" + h + ":" + p // Open WebUI on a board has no certificate of its own
	}
	return strings.TrimRight(ai.env("PHECLOUD_AI_URL"), "/")
}

func (ai *aiAPI) reachable(ctx context.Context) bool {
	u := strings.TrimRight(ai.env("PHECLOUD_AI_URL"), "/")
	if u == "" {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u+aiHealth[ai.kind()], nil)
	if err != nil {
		return false
	}
	res, err := ai.hc.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode/100 == 2
}

func (ai *aiAPI) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /phe/ai", func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := ai.a.signedDevice(r); !ok {
			bad(w, 403, "this device is not signed in")
			return
		}
		k := ai.kind()
		if _, known := aiHealth[k]; !known || (ai.env("PHECLOUD_AI_URL") == "" && ai.env("PHECLOUD_AI_PUBLIC_URL") == "") {
			reply(w, 200, map[string]any{"configured": false})
			return
		}
		reply(w, 200, map[string]any{"configured": true, "kind": k, "url": ai.public(r), "reachable": ai.reachable(r.Context())})
	})
}
