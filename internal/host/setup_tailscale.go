// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package host

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
)

// Tailscale in the board's setup: an addition to the board's own certificate, chosen by a tick, and connected in the setup page
// once Cloud Companion runs. It can be left for later at any moment; the address at home works all along.
//
// The setup page is plain HTTP on the home network, so whoever can listen there sees what goes over it, as they do the recovery
// passphrase. For Tailscale that means:
//   - Only the browser that ran the setup gets anything of it, not every one that knows the setup code; another one, or the same
//     one after the board restarted, needs the recovery passphrase.
//   - The sign-in link is the first thing offered: it is worth nothing without a Tailscale account. Someone who opened it first
//     could put the board on their own tailnet. The page shows the account it is connected to, and the owner's browser, which is
//     not on that tailnet, can't open the address there: it is sent nowhere, and the first owner's code with it.
//   - An auth key can be read on its way. The page says so and asks for one that isn't reusable: it is worth nothing once the board
//     has used it. The key is not kept.
//   - The first owner's code is in the same answer to the same browser as without Tailscale. The page puts it behind the
//     Tailscale address only after that address answered this browser with a valid certificate.

// tailscaleStep is setup's own note, kept until the board has its owner, so that a restart doesn't lose the place.
type tailscaleStep struct {
	Later    bool `json:"later,omitempty"`    // skipped: "Ready" comes without it
	Restored bool `json:"restored,omitempty"` // the board was set up from a backup
}

func (s *Setup) tailscaleFile() string { return filepath.Join(s.M.StateDir, "setup-tailscale.json") }

func (s *Setup) loadTailscale() *tailscaleStep {
	b, err := os.ReadFile(s.tailscaleFile())
	if err != nil {
		return nil
	}
	var t tailscaleStep
	json.Unmarshal(b, &t) // damaged by a power cut: still a step
	return &t
}

// saveTailscale sets the step, nil when there is none. s.mu is held.
func (s *Setup) saveTailscale(t *tailscaleStep) {
	s.ts = t
	if t == nil {
		os.Remove(s.tailscaleFile())
		return
	}
	b, _ := json.Marshal(t)
	writeFileAtomic(s.tailscaleFile(), b, 0o600) // failed: only a restart in the next minutes would miss it
}

// setupTailscale is the step as the page gets it.
type setupTailscale struct {
	TailscaleStatus
	Later bool   `json:"later"`
	Open  string `json:"open,omitempty"` // Cloud Companion at the Tailscale address, as ownerLink
}

func (s *Setup) tailscale(r *http.Request, step *tailscaleStep, restored bool) setupTailscale {
	st := setupTailscale{TailscaleStatus: s.M.Tailscale(r.Context()), Later: step.Later}
	if st.URL != "" {
		if st.Open = st.URL + "/"; !restored {
			st.Open += s.firstOwner()
		}
	} else if !step.Later { // its owner is at it: the page stays
		s.mu.Lock()
		s.doneAt = s.now()
		s.mu.Unlock()
	}
	return st
}

func (s *Setup) tailscaleCalls(mux *http.ServeMux) {
	for path, h := range map[string]http.HandlerFunc{
		"connect": s.M.serveTailscaleConnect,
		"cancel":  s.M.serveTailscaleDisconnect,
		"later":   s.tailscaleLater,
	} {
		mux.HandleFunc("POST /api/tailscale/"+path, func(w http.ResponseWriter, r *http.Request) {
			s.mu.Lock()
			ok := s.phase == PhaseDone && s.ts != nil && s.isOwner(r)
			s.mu.Unlock()
			if !ok {
				writeError(w, http.StatusForbidden, errors.New("Not available right now"))
				return
			}
			h(w, r)
		})
	}
}

// tailscaleLater leaves connecting for later ({"later": true}), or comes back to it.
func (s *Setup) tailscaleLater(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Later bool `json:"later"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ts != nil {
		s.saveTailscale(&tailscaleStep{Later: in.Later, Restored: s.ts.Restored})
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}
