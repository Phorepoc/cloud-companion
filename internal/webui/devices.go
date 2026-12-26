// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

// What a device and a phone login may do, set by a device that can manage (package access, docs/access.md).
//
//	PUT /phe/devices/{id}/access        {manage, access: {kind: level}} -> the same; 409 for the last device that can manage
//	PUT /phe/sip/logins/{name}/access   {access: {kind: level}}         -> the same
//	PUT /phe/connections/{id}/access    {access: "read" | "change"}     -> the same (mail and chat accounts)
//
// A kind that isn't named is off. All of it holds at once, for what is running too.

import (
	"errors"
	"net/http"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/server"
	"github.com/phorepoc/cloud-companion/internal/store"
)

func (a *auth) deviceRoutes(mux *router, s *server.Server) {
	mux.HandleFunc("PUT /phe/devices/{id}/access", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Manage *bool
			Access map[string]string
		}
		if !readJSON(w, r, &in) {
			return
		}
		if in.Manage == nil || in.Access == nil {
			bad(w, 400, "say both manage and access")
			return
		}
		ks, err := access.FromMap(in.Access, nil)
		if err != nil {
			bad(w, 400, err.Error())
			return
		}
		l := access.List{Manage: *in.Manage, Kinds: ks}
		callerOf(r).settled() // it may be its own list
		switch err := s.SetAccess(r.PathValue("id"), l); {
		case errors.Is(err, store.ErrUnknown):
			bad(w, 404, "no such device")
		case errors.Is(err, server.ErrLastManager):
			bad(w, 409, err.Error())
		case err != nil:
			bad(w, 500, "could not change the access")
		default:
			reply(w, 200, map[string]any{"manage": l.Manage, "access": l.Map()})
		}
	})
}
