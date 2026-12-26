// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

// The daily summary of the feeds (internal/news, docs/feeds.md). A device that reads feeds and may use the AI models sees it; one that
// may change feeds chooses the agent and the hour, and has one made now. A change is told as feeds/summary, without what it is.
//
//	GET  /phe/feeds/summary              {agent, hour, zone, busy, error, summary: {points: [{text, stories}], ts, agent, chat}}
//	PUT  /phe/feeds/summary              {agent, hour, zone}
//	POST /phe/feeds/summary/{make|stop}

import (
	"errors"
	"net/http"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/news"
	"github.com/phorepoc/cloud-companion/internal/store"
)

type newsAPI struct {
	st *store.Store
	n  *news.Service
}

func (a *newsAPI) says(w http.ResponseWriter, err error) {
	var no *access.Refusal
	switch {
	case err == nil:
		reply(w, 200, a.n.State())
	case errors.As(err, &no):
		refused(w, no)
	case errors.Is(err, news.ErrBusy):
		bad(w, 409, err.Error())
	default:
		bad(w, 400, err.Error())
	}
}

func (a *newsAPI) routes(mux *router) {
	mux.HandleFunc("GET /phe/feeds/summary", func(w http.ResponseWriter, r *http.Request) { a.says(w, nil) })
	mux.HandleFunc("PUT /phe/feeds/summary", func(w http.ResponseWriter, r *http.Request) {
		var in news.Setting
		if readJSON(w, r, &in) {
			a.says(w, a.n.Set(in))
		}
	})
	mux.HandleFunc("POST /phe/feeds/summary/{op}", func(w http.ResponseWriter, r *http.Request) {
		dev := callerOf(r).dev
		switch r.PathValue("op") {
		case "make":
			a.says(w, a.n.Make(dev, a.st.DeviceName(dev)))
		case "stop":
			a.says(w, a.n.Stop(dev))
		default:
			bad(w, 404, "there is no such thing to do")
		}
	})
}
