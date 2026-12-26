// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

// Every REST route is registered here, and only here is it decided who gets in: package access says what each route needs, by the
// pattern it is registered with, and a pattern that isn't in its table is refused. A route's handler then takes who asks and what
// they may do from callerOf; it verifies nothing itself.
//
// A refusal is 403 {"error": <what is missing and where to change it>, "code": "access"}. What a device has running (a download,
// an upload, a stream) is cut off when its list stops allowing it.

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/aigw"
	"github.com/phorepoc/cloud-companion/internal/store"
)

type router struct {
	mux      *http.ServeMux
	a        *auth
	patterns []string // what is registered, for the test that walks it
}

func newRouter(a *auth) *router { return &router{mux: http.NewServeMux(), a: a} }

func (m *router) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	m.Handle(pattern, http.HandlerFunc(h))
}

func (m *router) Handle(pattern string, h http.Handler) {
	m.patterns = append(m.patterns, pattern)
	need, ok := access.Routes[pattern]
	if !ok {
		slog.Error("a route has no entry in the access table: it is refused", "route", pattern)
	}
	m.mux.Handle(pattern, m.a.gate(need, h))
}

func (m *router) ServeHTTP(w http.ResponseWriter, r *http.Request) { m.mux.ServeHTTP(w, r) }

// caller is who sent a request that passed the gate.
type caller struct {
	dev    string
	list   access.List
	finish func() // see settled
}

type callerKey struct{}

// callerOf is the device a request came from; no device and an empty list for a route that is open to others.
func callerOf(r *http.Request) caller {
	c, _ := r.Context().Value(callerKey{}).(caller)
	return c
}

// settled lets a request finish although it takes away what it needed itself: a device that gives up managing gets its answer.
func (c caller) settled() {
	if c.finish != nil {
		c.finish()
	}
}

func refused(w http.ResponseWriter, r *access.Refusal) {
	reply(w, 403, map[string]string{"error": r.Msg, "code": access.Code})
}

const unpaired = "Pair this device first."

func (a *auth) gate(n access.Need, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch n.Who {
		case access.Public, access.Token, access.Service, access.Login:
			h.ServeHTTP(w, r)
			return
		case access.Paired, access.Data, access.Manager:
		default:
			bad(w, 403, "This is not open to devices.")
			return
		}
		if n.OrKey && r.Header.Get("Authorization") != "" {
			if a.apiKey == nil || !a.apiKey(r) {
				aigw.Fail(w, 401, "authentication_error", "sign in with a paired device or a Cloud Companion API key")
				return
			}
			h.ServeHTTP(w, r)
			return
		}
		dev, v2, ok := a.signed(r) // once: a v2 signature is good for one request
		if !ok {
			if n.OrKey {
				aigw.Fail(w, 401, "authentication_error", "sign in with a paired device or a Cloud Companion API key")
				return
			}
			bad(w, 403, unpaired)
			return
		}
		if n.Signed && !v2 {
			bad(w, 403, "This needs a request signed for one use (docs/architecture.md).")
			return
		}
		w, r, done, no := a.hold(w, r, dev, n.Check)
		defer done()
		if no != nil {
			refused(w, no)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// hold ties a request to what a device may do: it says why not, or runs until done is called or the device's list stops allowing
// it (check). The writer and the request it returns take the place of the ones it got. It is for the gate, and for what comes with
// a ticket a device was given.
func (a *auth) hold(w http.ResponseWriter, r *http.Request, dev string, check func(access.List) *access.Refusal) (http.ResponseWriter, *http.Request, func(), *access.Refusal) {
	return a.holdFor(w, r, dev, a.st.Access, check)
}

func (a *auth) holdFor(w http.ResponseWriter, r *http.Request, who string, load func(string) (access.List, error), check func(access.List) *access.Refusal) (http.ResponseWriter, *http.Request, func(), *access.Refusal) {
	ctx, cancel := context.WithCancel(r.Context())
	rc := http.NewResponseController(w)
	// noted first and looked at after: a change in between cuts it, or is seen
	over := a.live.Start(who, func(l access.List) bool { return check(l) == nil }, func() {
		cancel()
		rc.SetReadDeadline(time.Unix(1, 0)) // a read or a write that is waiting for the other side ends too
		rc.SetWriteDeadline(time.Unix(1, 0))
	})
	done := func() { over(); cancel() }
	l, err := load(who)
	if err != nil {
		why := &access.Refusal{Msg: unpaired}
		if !errors.Is(err, store.ErrUnknown) {
			why.Msg = "Could not look up this device. Try again."
		}
		return w, r, done, why
	}
	if no := check(l); no != nil {
		return w, r, done, no
	}
	if a.watch != nil {
		a.watch()
	}
	r = r.WithContext(context.WithValue(ctx, callerKey{}, caller{who, l, over}))
	if r.Body != nil {
		r.Body = &heldBody{r.Body, ctx}
	}
	return &heldWriter{w, ctx}, r, done, nil
}

var errCut = errors.New("no longer allowed for this device")

// heldWriter writes until its context ends.
type heldWriter struct {
	http.ResponseWriter
	ctx context.Context
}

func (h *heldWriter) Write(b []byte) (int, error) {
	if h.ctx.Err() != nil {
		return 0, errCut
	}
	return h.ResponseWriter.Write(b)
}

func (h *heldWriter) Flush()                      { http.NewResponseController(h.ResponseWriter).Flush() }
func (h *heldWriter) Unwrap() http.ResponseWriter { return h.ResponseWriter }

// heldBody is read until its context ends: an upload that is cut off is an interrupted one, and nothing of it is kept.
type heldBody struct {
	io.ReadCloser
	ctx context.Context
}

func (h *heldBody) Read(b []byte) (int, error) {
	if h.ctx.Err() != nil {
		return 0, errCut
	}
	n, err := h.ReadCloser.Read(b)
	if h.ctx.Err() != nil {
		return 0, errCut
	}
	return n, err
}
