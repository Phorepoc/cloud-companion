// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

// Whether the site of a link is on a list of harmful sites (internal/linkcheck, docs/links.md). Every paired device may ask, and one that
// can manage turns it on or off. The site comes in the body, so that no log of requests has it.
//
//	GET  /phe/linkcheck        {on, lists: [{name, home, sites, ts, error}]}
//	PUT  /phe/linkcheck        {on}
//	POST /phe/linkcheck/check  {site}  →  {ready, lists: [name]}

import (
	"net/http"

	"github.com/phorepoc/cloud-companion/internal/linkcheck"
)

func linkcheckRoutes(mux *router, s *linkcheck.Service) {
	mux.HandleFunc("GET /phe/linkcheck", func(w http.ResponseWriter, r *http.Request) { reply(w, 200, s.State()) })
	mux.HandleFunc("PUT /phe/linkcheck", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			On *bool `json:"on"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		if in.On == nil {
			bad(w, 400, "on is missing")
			return
		}
		if err := s.Set(*in.On); err != nil {
			bad(w, 409, err.Error())
			return
		}
		reply(w, 200, s.State())
	})
	mux.HandleFunc("POST /phe/linkcheck/check", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Site string `json:"site"`
		}
		if readJSON(w, r, &in) {
			reply(w, 200, s.Check(in.Site))
		}
	})
}
