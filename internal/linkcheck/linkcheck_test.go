// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package linkcheck

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type settings map[string]string

func (s settings) Setting(n string) string      { return s[n] }
func (s settings) SetSetting(n, v string) error { s[n] = v; return nil }

// site serves the lists; what each has can be changed, and what was asked is kept.
type site struct {
	*httptest.Server
	mu    sync.Mutex
	lists map[string]string // by path
	asked []string
}

func newSite(t *testing.T) *site {
	s := &site{lists: map[string]string{
		"/hagezi.txt":   "# Title\n\nevil.example\nBad.Shared.Example\n",
		"/phishing.txt": "phish.example\nwww.second.example\nsites.google.com\nwww.bit.ly\ngithub.io\ns3.eu-west-1.amazonaws.com\nmine.github.io\n",
	}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		body, ok := s.lists[r.URL.Path]
		tag := fmt.Sprintf(`"%x"`, hash(body))
		s.asked = append(s.asked, r.URL.Path+" "+fmt.Sprint(r.Header.Get("If-None-Match") == tag))
		switch {
		case !ok:
			w.WriteHeader(503)
		case r.Header.Get("If-None-Match") == tag:
			w.WriteHeader(304)
		default:
			w.Header().Set("ETag", tag)
			io.WriteString(w, body)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *site) put(path, body string) { s.mu.Lock(); s.lists[path] = body; s.mu.Unlock() }
func (s *site) take() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.asked
	s.asked = nil
	return a
}

type clock struct{ t time.Time }

func service(t *testing.T, set settings, dir, mirror string, c *clock) *Service {
	s := New(set, dir, mirror, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.now = func() time.Time { return c.t }
	return s
}

func TestASiteIsLookedUp(t *testing.T) {
	web, c := newSite(t), &clock{time.Unix(1800000000, 0)}
	s := service(t, settings{}, t.TempDir(), web.URL+"/", c)
	if f := s.Check("evil.example"); f.Ready || len(f.Lists) != 0 {
		t.Fatalf("nothing is known yet: %v", f)
	}
	select {
	case <-s.wake: // but it is fetched now
	default:
		t.Error("a question without lists does not have them fetched")
	}
	s.Renew(context.Background())
	hagezi, phishing := Lists[0].Name, Lists[1].Name
	for name, want := range map[string][]string{
		"evil.example": {hagezi}, "EVIL.example.": {hagezi}, "a.b.evil.example": {hagezi}, "www.bad.shared.example": {hagezi},
		"shared.example": nil, "notevil.example": nil, "evil.example.org": nil, "example": nil,
		"phish.example": {phishing}, "www.phish.example": {phishing}, "second.example": {phishing},
		"login.phish.example": nil,                // only the very name
		"sites.google.com":    nil, "bit.ly": nil, // a well-known site, and hosts that many share
		"github.io": nil, "other.github.io": nil, "s3.eu-west-1.amazonaws.com": nil, "mine.github.io": {phishing},
		"": nil, ".": nil, "..": nil, "93.184.216.34": nil, "[::1]": nil, "a b.example": nil, strings.Repeat("a.", 200) + "evil.example": nil,
	} {
		if f := s.Check(name); !f.Ready || f.Lists == nil || !slices.Equal(f.Lists, want) {
			t.Errorf("%q: %v", name, f)
		}
	}
	if st := s.State(); !st.On || st.Lists[0].Sites != 2 || st.Lists[1].Sites != 3 || st.Lists[0].Time != c.t.Unix() || st.Lists[0].Error != "" {
		t.Errorf("%+v", st)
	}
}

func TestTheListsAreRenewed(t *testing.T) {
	ctx, dir, web, c, set := context.Background(), t.TempDir(), newSite(t), &clock{time.Unix(1800000000, 0)}, settings{}
	s := service(t, set, dir, web.URL, c)
	s.Renew(ctx)
	s.Renew(ctx)
	if a := web.take(); len(a) != 2 {
		t.Fatalf("fetched again at once: %v", a)
	}
	// after a restart they are there, and are not fetched before they are due
	s = service(t, set, dir, web.URL, c)
	s.Renew(ctx)
	if f := s.Check("evil.example"); len(f.Lists) != 1 || len(web.take()) != 0 {
		t.Fatalf("%v", f)
	}
	c.t = c.t.Add(every)
	s.Renew(ctx)
	if a := web.take(); !slices.Equal(a, []string{"/hagezi.txt true", "/phishing.txt true"}) { // unchanged: not sent again
		t.Fatalf("%v", a)
	}
	if st := s.State(); st.Lists[0].Time != c.t.Unix() || st.Lists[0].Sites != 2 {
		t.Errorf("%+v", st)
	}
	// what is no list, or half of one, leaves the old one
	for _, body := range []string{"<html><body>Too many requests</body></html>", "", "# nothing\n"} {
		web.put("/hagezi.txt", body)
		c.t = c.t.Add(every)
		s.Renew(ctx)
		if f, st := s.Check("evil.example"), s.State(); len(f.Lists) != 1 || st.Lists[0].Error == "" || st.Lists[1].Error != "" {
			t.Errorf("%q: %v %+v", body, f, st)
		}
	}
	web.put("/phishing.txt", "phish.example\n")
	c.t = c.t.Add(every)
	s.Renew(ctx)
	if st := s.State(); st.Lists[1].Error == "" || st.Lists[1].Sites != 3 {
		t.Errorf("%+v", st)
	}
	// it is tried again within the hour, not at once
	web.take()
	s.Renew(ctx)
	if a := web.take(); len(a) != 0 {
		t.Errorf("%v", a)
	}
	web.put("/hagezi.txt", "new.example\nother.example\n")
	c.t = c.t.Add(again)
	s.Renew(ctx)
	if f, st := s.Check("new.example"), s.State(); len(f.Lists) != 1 || st.Lists[0].Error != "" || len(s.Check("evil.example").Lists) != 0 {
		t.Errorf("%v %+v", f, st)
	}
	// weeks without a new one: it says nothing any more
	c.t = c.t.Add(tooOld + time.Hour)
	if f := s.Check("new.example"); f.Ready || len(f.Lists) != 0 {
		t.Errorf("%v", f)
	}
}

func TestOff(t *testing.T) {
	ctx, dir, web, c, set := context.Background(), t.TempDir(), newSite(t), &clock{time.Unix(1800000000, 0)}, settings{}
	s := service(t, set, dir, web.URL, c)
	s.Renew(ctx)
	if err := s.Set(false); err != nil {
		t.Fatal(err)
	}
	web.take()
	c.t = c.t.Add(every)
	s.Renew(ctx)
	if f, st := s.Check("evil.example"), s.State(); f.Ready || len(f.Lists) != 0 || st.On || st.Lists[0].Sites != 0 || len(web.take()) != 0 {
		t.Errorf("%v %+v", f, st)
	}
	if l, _ := os.ReadDir(dir); len(l) != 0 {
		t.Errorf("left: %v", l)
	}
	if err := service(t, set, dir, web.URL, c).Set(true); err != nil {
		t.Fatal(err)
	}
	if s.Renew(ctx); !s.On() || len(s.Check("evil.example").Lists) != 1 {
		t.Error("it is not on again")
	}
	// a server that never fetches them
	s = service(t, settings{}, t.TempDir(), "off", c)
	s.Renew(ctx)
	s.Run(ctx)
	if s.On() || s.Set(true) == nil || s.Check("evil.example").Ready {
		t.Error("off is not off")
	}
}

func TestAFileThatIsNotWhole(t *testing.T) {
	dir, web, c := t.TempDir(), newSite(t), &clock{time.Unix(1800000000, 0)}
	s := service(t, settings{}, dir, web.URL, c)
	s.Renew(context.Background())
	f := filepath.Join(dir, "hagezi.sites")
	whole, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range [][]byte{nil, whole[:len(whole)-3], whole[:5], []byte("\n"), append([]byte("{}\n"), 9, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0)} {
		os.WriteFile(f, b, 0o600)
		if s := service(t, settings{}, dir, web.URL, c); len(s.Check("evil.example").Lists) != 0 || len(s.Check("phish.example").Lists) != 1 {
			t.Errorf("%q", b)
		}
	}
}
