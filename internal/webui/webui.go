// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package webui embeds the built web app (web/ -> internal/webui/dist) and serves it with the WebSocket endpoint.
package webui

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/coder/websocket"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/agents"
	"github.com/phorepoc/cloud-companion/internal/browser"
	"github.com/phorepoc/cloud-companion/internal/catalogue"
	"github.com/phorepoc/cloud-companion/internal/connectors"
	"github.com/phorepoc/cloud-companion/internal/dlna"
	"github.com/phorepoc/cloud-companion/internal/feeds"
	"github.com/phorepoc/cloud-companion/internal/linkcheck"
	"github.com/phorepoc/cloud-companion/internal/news"
	"github.com/phorepoc/cloud-companion/internal/proto"
	"github.com/phorepoc/cloud-companion/internal/server"
	"github.com/phorepoc/cloud-companion/internal/weather"
)

//go:embed all:dist
var distFS embed.FS

type wsIO struct {
	c   *websocket.Conn
	ctx context.Context
}

func (w *wsIO) Read() (string, []byte, error) {
	_, b, err := w.c.Read(w.ctx)
	if err != nil {
		return "", nil, err
	}
	t, err := proto.TypeOf(b)
	return t, b, err
}

func (w *wsIO) Write(v any) error {
	b, err := proto.Marshal(v)
	if err != nil {
		return err
	}
	return w.c.Write(w.ctx, websocket.MessageBinary, b)
}

func (w *wsIO) Close() error { return w.c.CloseNow() }

// Handler serves the web app at / and the frame WebSocket at /ws.
func Handler(s *server.Server, m *connectors.Manager, cat *catalogue.Manager) http.Handler {
	trust, err := ParseTrust(os.Getenv("PHECLOUD_TRUSTED_PROXIES"))
	if err != nil {
		slog.Error("PHECLOUD_TRUSTED_PROXIES ignored (nobody is trusted)", "err", err)
		trust = &Trust{}
	}
	return securityHeaders(trust.withInfo(keepSignedBody(routes(s, m, cat))))
}

// routes is everything this server answers.
func routes(s *server.Server, m *connectors.Manager, cat *catalogue.Manager) *router {
	a := newAuth(s.Store)
	a.live, a.watch = &s.Live, s.Watch
	s.WayBack = a.wayBack
	s.OnAccess = func(dev string, l access.List) {
		for _, f := range a.lost {
			f(dev, l)
		}
	}
	mux := newRouter(a) // every route goes through the access table (gate.go)
	sub, _ := fs.Sub(distFS, "dist")
	files := http.FileServer(http.FS(sub))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "sw.js") {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	}))
	a.routes(mux)
	a.androidRoutes(mux)
	ff, _ := s.Browser.(*browser.Firefox)
	a.browserRoutes(mux, ff)
	a.pairRoutes(mux)
	a.deviceRoutes(mux, s)
	(&smsAPI{a: a, st: s.Store, hub: s.Hub, srv: s}).routes(mux)
	(&mailAPI{a: a, hub: s.Hub}).routes(mux)
	if s.Chat != nil {
		ca := &chatAPI{a: a, st: s.Store, hub: s.Chat}
		if m != nil {
			ca.dataDir = m.DataDir
		}
		ca.routes(mux)
	}
	if cat != nil {
		(&catAPI{a: a, st: s.Store, m: cat}).routes(mux)
	}
	var vault *connectors.Vault
	if m != nil {
		vault = m.V
	}
	if vault != nil {
		a.lg.seal = vault // the authenticator-app secret is sealed like the accounts' passwords
	}
	a.loginRoutes(mux)
	(&weatherAPI{a: a, st: s.Store, v: vault, w: weather.New()}).routes(mux)
	fe := &feedsAPI{a: a, st: s.Store, f: feeds.New(), live: s}
	fe.routes(mux)
	(&prefsAPI{a: a, st: s.Store, live: s}).routes(mux)
	newServicesAPI(a, s.Store, vault).routes(mux)
	ai := newAIAPI(a, s.Store, vault)
	ai.routes(mux)
	engine := agents.New(s.Store, ai.gw, func(kind string, data map[string]any, may func(access.List) bool) {
		s.PublishInOrder("agents", kind, data, may)
	}, s.Log)
	engine.Hold = s.Hold
	ag := &agentsAPI{a: a, st: s.Store, gw: ai.gw, e: engine}
	ag.routes(mux)
	nw := news.New(s.Store, engine, func(ctx context.Context) []feeds.Post { return fe.f.All(ctx, fe.list()).Posts }, func() {
		s.PublishInOrder("feeds", "summary", nil, func(l access.List) bool { return l.Allows(access.AI, access.On) })
	}, s.Log)
	(&newsAPI{st: s.Store, n: nw}).routes(mux)
	ag.gone = nw.AgentGone
	go nw.Run(context.Background())
	lc := linkcheck.New(s.Store, filepath.Join(envOr("PHECLOUD_TLSDIR", "/data"), "linklists"), os.Getenv("PHECLOUD_LINK_LISTS"), s.Log)
	linkcheckRoutes(mux, lc)
	go lc.Run(context.Background())
	if s.Chat != nil {
		s.Chat.Add(&agents.Conn{E: engine})
	}
	newHostAPI(a, envOr("PHECLOUD_HOST_SOCKET", "/run/phehost/api.sock")).routes(mux)
	filesDir := os.Getenv("PHECLOUD_FILES_DIR")
	if filesDir == "" {
		filesDir = filepath.Join(envOr("PHECLOUD_TLSDIR", "/data"), "files")
	}
	fa := newFilesAPI(a, s.Store, filesDir)
	fa.live = s
	if m != nil {
		fa.secret = m.Secret // the folders of other services (Nextcloud, WebDAV, Seafile accounts)
	}
	fa.routes(mux)
	ag.shelf = &shelf{st: s.Store, hub: s.Hub, chat: s.Chat, feeds: fe, files: fa}
	engine.Shelf = ag.shelf
	if dl := os.Getenv("PHECLOUD_DLNA_LISTEN"); dl != "" && dl != "off" {
		// the media server for TVs and players on the home network (no sign-in there: off unless asked for)
		ds := dlna.New(envOr("PHECLOUD_DLNA_NAME", "Cloud Companion"), dlnaLib{fa}, slog.Default())
		go func() {
			if err := ds.ListenAndServe(context.Background(), dl); err != nil {
				slog.Error("DLNA media server", "err", err)
			}
		}()
	}
	if m != nil {
		(&conns{a: a, st: s.Store, hub: s.Hub, m: m}).routes(mux)
		(&oauthAPI{a: a, m: m, st: map[string]*oauthState{}}).routes(mux)
	}
	// the addresses other apps' servers send their messages to (push for other apps): no sign-in, the address is the right
	mux.Handle("/push/", s.PushHandler(func(r *http.Request) string { return infoOf(r).Host }, func(r *http.Request) string { return infoOf(r).ClientIP }))
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		in := infoOf(r)
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{in.Host}})
		if err != nil {
			return
		}
		c.SetReadLimit(1 << 20)
		s.ServeConn(&wsIO{c: c, ctx: r.Context()}, in.ClientIP)
	})
	return mux
}

// securityHeaders adds the headers every response of the web app should carry: no content sniffing, no framing, no referrer leaks, a content policy that only allows what the app
// itself loads (its own scripts and styles, images and sockets from its own origin).
func securityHeaders(h http.Handler) http.Handler {
	const csp = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; " +
		"connect-src 'self' ws: wss:; media-src 'self' blob:; worker-src 'self' blob:; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("X-Frame-Options", "DENY")
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("Content-Security-Policy", csp)
		hd.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		h.ServeHTTP(w, r)
	})
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
