// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

// Pairing codes from the web app (Settings, "Pair a new device"), the same single-use codes `phecloud paircode [--manage]` prints.
//
//	POST /phe/pair/code {manage: bool, access: {kind: level}}  -> {code, expires, ttl, manage, access, fingerprint}
//
// `admin` is the deprecated name of `manage`, taken and answered for apps that don't know the new one.
//
// The code carries what the device it pairs may do; without `access` that is everything for a device that can manage, and
// access.Ordinary for another. `expires` is a unix time, `ttl` the lifetime in seconds, `fingerprint` the SHA-256 of the
// phone-port certificate (what the CLI prints), which a new device can check at pairing.

import (
	"encoding/json"
	"net/http"
	"os"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/tlsutil"
)

const pairCodeTTL = 10 * time.Minute

func (a *auth) pairRoutes(mux *router) {
	mux.HandleFunc("/phe/pair/code", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			bad(w, 405, "use POST")
			return
		}
		var in struct {
			Manage *bool
			Admin  bool // deprecated: what apps without access lists send for manage
			Access map[string]string
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in); err != nil {
			bad(w, 400, "bad request")
			return
		}
		manage := in.Admin
		if in.Manage != nil {
			manage = *in.Manage
		}
		l := access.Ordinary()
		if manage {
			l = access.Everything()
		}
		if in.Access != nil {
			ks, err := access.FromMap(in.Access, nil)
			if err != nil {
				bad(w, 400, err.Error())
				return
			}
			l = access.List{Manage: manage, Kinds: ks}
		}
		code, err := a.st.NewPairCode(pairCodeTTL, l)
		if err != nil {
			bad(w, 500, "could not make a code")
			return
		}
		dir := os.Getenv("PHECLOUD_TLSDIR")
		if dir == "" {
			dir = "/data"
		}
		fp, _ := tlsutil.FingerprintFile(dir) // empty when this server has no phone-port certificate (a test)
		reply(w, 200, map[string]any{"code": code, "expires": time.Now().Add(pairCodeTTL).Unix(), "ttl": int(pairCodeTTL.Seconds()), "manage": l.Manage, "admin": l.Manage, "access": l.Map(), "fingerprint": fp})
	})
}
