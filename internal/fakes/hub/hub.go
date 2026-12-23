// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package hub is a stand-in for the personal hub (Stalwart): the owner's address book and calendar over CardDAV and CalDAV,
// and the owner's mail over JMAP (mail.go), just as internal/davhub uses them. One owner (owner@hub.lan, API key Token), collections /dav/{card,cal}/<owner>/default/;
// REPORT lists every item (a calendar-query's time range is not applied), GET, PUT and DELETE honour If-Match and
// If-None-Match, and every write gets a new ETag.
package hub

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"

	"github.com/phorepoc/cloud-companion/internal/fakes"
)

const (
	Owner = "owner@hub.lan"
	Token = "fake-hub-token"
	Port  = "8095"
)

func init() {
	fakes.Register(fakes.Fake{Name: "hub", Run: func(ctx context.Context) error {
		hs := &http.Server{Addr: fakes.Addr(Port), Handler: New()}
		go func() { <-ctx.Done(); hs.Close() }()
		if err := hs.ListenAndServe(); err != http.ErrServerClosed {
			return err
		}
		return nil
	}})
}

type item struct {
	body string
	etag string
}

// Server holds the items by path, and the owner's mail (mail.go).
type Server struct {
	mu    sync.Mutex
	items map[string]item
	mails map[string]*mail
	blobs map[string][]byte
	n     int
}

func New() *Server {
	s := &Server{items: map[string]item{}, mails: map[string]*mail{}, blobs: map[string][]byte{}}
	s.seedMail()
	return s
}

func collection(p string) (string, bool) {
	for _, k := range []string{"card", "cal"} {
		base := "/dav/" + k + "/" + Owner + "/default/"
		if strings.HasPrefix(p, base) {
			return base, true
		}
	}
	return "", false
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+Token {
		http.Error(w, "not signed in", http.StatusUnauthorized)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/jmap") {
		s.jmap(w, r)
		return
	}
	p := strings.ReplaceAll(r.URL.Path, "%40", "@")
	base, ok := collection(p)
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p == base {
		if r.Method != "REPORT" {
			http.Error(w, "a collection", http.StatusMethodNotAllowed)
			return
		}
		data := "address-data"
		if strings.Contains(base, "/cal/") {
			data = "calendar-data"
		}
		var names []string
		for k := range s.items {
			if strings.HasPrefix(k, base) {
				names = append(names, k)
			}
		}
		sort.Strings(names)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		io.WriteString(w, `<?xml version="1.0"?><D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">`)
		for _, k := range names {
			it := s.items[k]
			fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:prop><D:getetag>%s</D:getetag><C:%s>%s</C:%s></D:prop></D:propstat></D:response>`,
				esc(k), esc(it.etag), data, esc(it.body), data)
		}
		io.WriteString(w, `</D:multistatus>`)
		return
	}
	it, exists := s.items[p]
	if m := r.Header.Get("If-Match"); m != "" && (!exists || m != it.etag) {
		http.Error(w, "changed", http.StatusPreconditionFailed)
		return
	}
	switch r.Method {
	case "GET":
		if !exists {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("ETag", it.etag)
		io.WriteString(w, it.body)
	case "PUT":
		if r.Header.Get("If-None-Match") == "*" && exists {
			http.Error(w, "exists", http.StatusPreconditionFailed)
			return
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		s.n++
		s.items[p] = item{body: string(b), etag: fmt.Sprintf(`"%d"`, s.n)}
		w.Header().Set("ETag", s.items[p].etag)
		if exists {
			w.WriteHeader(http.StatusNoContent)
		} else {
			w.WriteHeader(http.StatusCreated)
		}
	case "DELETE":
		if !exists {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		delete(s.items, p)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "no", http.StatusMethodNotAllowed)
	}
}

func esc(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}
