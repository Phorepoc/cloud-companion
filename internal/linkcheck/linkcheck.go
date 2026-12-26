// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package linkcheck tells whether the site that a link leads to is on a list of harmful sites (docs/links.md). The lists are fetched
// whole, twice a day, and looked through here, so nobody outside learns which link was asked about. Only the site's name is needed, and
// it is neither kept nor logged.
package linkcheck

import (
	"bufio"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"
)

// List is one of the lists.
type List struct {
	ID   string
	Name string
	Home string // its page, for people
	URL  string
	// Under: a site below a listed one is meant as well. Without it only the very name counts, and neither a name that many share (a
	// host of other people's pages) nor a well-known site: the list has pages of such by their site's name alone.
	Under bool
}

// Lists are the lists that are used. Both may be used and passed on: GPL-3.0 and MIT.
var Lists = []List{
	{"hagezi", "HaGeZi Threat Intelligence Feeds", "https://github.com/hagezi/dns-blocklists",
		"https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/wildcard/tif.medium-onlydomains.txt", true},
	{"phishing", "Phishing.Database", "https://github.com/Phishing-Database/Phishing.Database",
		"https://phish.co.za/latest/phishing-domains-ACTIVE.txt", false},
}

const (
	every   = 12 * time.Hour
	again   = time.Hour // after one could not be fetched
	soonest = 10 * time.Minute
	tooOld  = 14 * 24 * time.Hour // a list that could not be renewed for so long says nothing any more
	maxList = 64 << 20
	setting = "linkcheck"
)

//go:embed wellknown.txt
var wellKnownText string
var wellKnown = func() map[string]bool {
	m := map[string]bool{}
	for _, l := range strings.Split(wellKnownText, "\n") {
		if l = strings.TrimSpace(l); l != "" && l[0] != '#' {
			m[l] = true
		}
	}
	return m
}()

// Settings is where the owner's choice is kept (the store).
type Settings interface {
	Setting(name string) string
	SetSetting(name, value string) error
}

// kept is a list as it is here: the names' hashes, in order. In its file they stand after a line with the rest.
type kept struct {
	Tag   string    `json:"tag,omitempty"` // the ETag
	URL   string    `json:"url"`
	Time  time.Time `json:"time"` // when it was last the newest
	names []uint64
	err   string
	tried time.Time
}

// Service keeps the lists. Off: none are here and none are fetched.
type Service struct {
	set    Settings
	dir    string
	from   func(List) string
	log    *slog.Logger
	HTTP   *http.Client
	now    func() time.Time
	mu     sync.Mutex
	lists  map[string]*kept
	wake   chan struct{}
	never  bool
	asking sync.Mutex // one fetch at a time
}

// New keeps its lists in dir. mirror is another place to fetch them from, each as <id>.txt; "off": this server never fetches any.
func New(set Settings, dir, mirror string, log *slog.Logger) *Service {
	s := &Service{set: set, dir: dir, log: log, now: time.Now, lists: map[string]*kept{}, wake: make(chan struct{}, 1), never: mirror == "off",
		from: func(l List) string { return l.URL }, HTTP: &http.Client{Timeout: 3 * time.Minute}}
	if mirror != "" && !s.never {
		s.from = func(l List) string { return strings.TrimRight(mirror, "/") + "/" + l.ID + ".txt" }
	}
	for _, l := range Lists {
		s.lists[l.ID] = &kept{}
		if s.On() {
			if k, err := s.read(l); err == nil {
				s.lists[l.ID] = k
			}
		}
	}
	return s
}

// On: the owner has not turned it off.
func (s *Service) On() bool { return !s.never && s.set.Setting(setting) != "off" }

// Set turns it on or off. Off, the lists are deleted.
func (s *Service) Set(on bool) error {
	if s.never {
		return errors.New("This server is set up not to fetch the lists (PHECLOUD_LINK_LISTS).")
	}
	v := "off"
	if on {
		v = "on"
	}
	if err := s.set.SetSetting(setting, v); err != nil {
		return err
	}
	if on {
		s.look()
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range Lists {
		s.lists[l.ID] = &kept{}
		if err := os.Remove(s.file(l)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// ListState is a list as the settings show it.
type ListState struct {
	Name  string `json:"name"`
	Home  string `json:"home"`
	Sites int    `json:"sites"`
	Time  int64  `json:"ts,omitempty"` // when it was last the newest, in seconds; 0: it is not here
	Error string `json:"error,omitempty"`
}

// State is what the settings show.
type State struct {
	On    bool        `json:"on"`
	Lists []ListState `json:"lists"`
}

func (s *Service) State() State {
	out := State{On: s.On()}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range Lists {
		k := s.lists[l.ID]
		st := ListState{Name: l.Name, Home: l.Home, Sites: len(k.names), Error: k.err}
		if !k.Time.IsZero() {
			st.Time = k.Time.Unix()
		}
		out.Lists = append(out.Lists, st)
	}
	return out
}

// Found is the answer about a site.
type Found struct {
	// Ready: there was a list to look in. Without it nothing is known.
	Ready bool `json:"ready"`
	// Lists has the names of those that the site is on.
	Lists []string `json:"lists"`
}

// Check looks a site up. It never goes out for it.
func (s *Service) Check(site string) Found {
	out := Found{Lists: []string{}}
	if !s.On() {
		return out
	}
	name := clean(site)
	missing := false
	s.mu.Lock()
	for _, l := range Lists {
		k := s.lists[l.ID]
		if len(k.names) == 0 || s.now().Sub(k.Time) > tooOld {
			missing = true
			continue
		}
		out.Ready = true
		if name != "" && k.has(l, name) {
			out.Lists = append(out.Lists, l.Name)
		}
	}
	s.mu.Unlock()
	if missing {
		s.look()
	}
	return out
}

func (k *kept) has(l List, name string) bool {
	in := func(n string) bool { _, ok := slices.BinarySearch(k.names, hash(n)); return ok }
	if !l.Under {
		return in(strings.TrimPrefix(name, "www."))
	}
	for {
		if in(name) {
			return true
		}
		_, up, ok := strings.Cut(name, ".")
		if !ok || !strings.Contains(up, ".") {
			return false
		}
		name = up
	}
}

// clean is a site's name as the lists write it; "" for what is none, as a number.
func clean(site string) string {
	n := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(site), "."))
	if len(n) > 253 || !strings.Contains(n, ".") {
		return ""
	}
	for i := 0; i < len(n); i++ {
		if c := n[i]; !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_') {
			return ""
		}
	}
	if _, err := netip.ParseAddr(n); err == nil || strings.Contains(n, "..") || n[0] == '.' {
		return ""
	}
	return n
}

func hash(n string) uint64 { h := sha256.Sum256([]byte(n)); return binary.BigEndian.Uint64(h[:8]) }

// shared: the name is one that many people have pages under, or a well-known site.
func shared(n string) bool {
	if wellKnown[n] {
		return true
	}
	suffix, _ := publicsuffix.PublicSuffix(n)
	return suffix == n
}

func (s *Service) look() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run fetches the lists when they are due, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	if s.never {
		return
	}
	// not all servers at the same minute, and not while this one is starting
	wait := 2*time.Minute + rand.N(3*time.Minute)
	for {
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-s.wake:
			t.Stop()
		case <-t.C:
		}
		s.Renew(ctx)
		wait = 10*time.Minute + rand.N(10*time.Minute)
	}
}

// Renew fetches the lists that are due.
func (s *Service) Renew(ctx context.Context) {
	s.asking.Lock()
	defer s.asking.Unlock()
	for _, l := range Lists {
		s.mu.Lock()
		k := *s.lists[l.ID]
		s.mu.Unlock()
		pause := again
		if k.err == "" || len(k.names) == 0 {
			pause = soonest
		}
		if !s.On() || s.now().Sub(k.Time) < every || s.now().Sub(k.tried) < pause {
			continue
		}
		n, err := s.fetch(ctx, l, k)
		if err != nil {
			s.log.Warn("a list of harmful sites could not be fetched", "list", l.Name, "err", err)
			n = k
			n.err = "It could not be fetched. It is tried again within an hour."
		}
		n.tried = s.now()
		s.mu.Lock()
		if s.On() { // it may have been turned off meanwhile
			s.lists[l.ID] = &n
			if err == nil {
				if err := s.write(l, &n); err != nil {
					s.log.Warn("a list of harmful sites could not be kept", "list", l.Name, "err", err)
				}
			}
		}
		s.mu.Unlock()
	}
}

func (s *Service) fetch(ctx context.Context, l List, old kept) (kept, error) {
	from := s.from(l)
	req, err := http.NewRequestWithContext(ctx, "GET", from, nil)
	if err != nil {
		return kept{}, err
	}
	req.Header.Set("User-Agent", "cloud-companion")
	if old.Tag != "" && old.URL == from && len(old.names) > 0 {
		req.Header.Set("If-None-Match", old.Tag)
	}
	res, err := s.HTTP.Do(req)
	if err != nil {
		return kept{}, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotModified && req.Header.Get("If-None-Match") != "" {
		old.Time, old.err = s.now(), ""
		return old, nil
	}
	if res.StatusCode != http.StatusOK {
		return kept{}, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	names, err := parse(l, io.LimitReader(res.Body, maxList))
	if err != nil {
		return kept{}, err
	}
	// half of a list is worse than yesterday's
	if 2*len(names) < len(old.names) {
		return kept{}, fmt.Errorf("only %d sites, after %d", len(names), len(old.names))
	}
	return kept{Tag: res.Header.Get("ETag"), URL: from, Time: s.now(), names: names}, nil
}

// parse reads a list with a name on each line; # begins a comment.
func parse(l List, r io.Reader) ([]uint64, error) {
	var out []uint64
	bad := 0
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		t := strings.TrimSpace(sc.Text())
		if t == "" || t[0] == '#' {
			continue
		}
		n := clean(t)
		if n == "" {
			bad++
			continue
		}
		if !l.Under {
			if n = strings.TrimPrefix(n, "www."); shared(n) {
				continue
			}
		}
		out = append(out, hash(n))
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 || bad > len(out)/10 {
		return nil, fmt.Errorf("it is no list of sites: %d names, %d other lines", len(out), bad)
	}
	slices.Sort(out)
	return slices.Clip(slices.Compact(out)), nil
}

func (s *Service) file(l List) string { return filepath.Join(s.dir, l.ID+".sites") }

func (s *Service) write(l List, k *kept) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	head, err := json.Marshal(k)
	if err != nil {
		return err
	}
	b := append(head, '\n')
	b = slices.Grow(b, 8*len(k.names))
	for _, h := range k.names {
		b = binary.BigEndian.AppendUint64(b, h)
	}
	tmp := s.file(l) + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.file(l))
}

func (s *Service) read(l List) (*kept, error) {
	b, err := os.ReadFile(s.file(l))
	if err != nil {
		return nil, err
	}
	i := slices.Index(b, '\n')
	if i < 0 || (len(b)-i-1)%8 != 0 {
		return nil, errors.New("not whole")
	}
	k := &kept{}
	if err := json.Unmarshal(b[:i], k); err != nil {
		return nil, err
	}
	for b = b[i+1:]; len(b) > 0; b = b[8:] {
		k.names = append(k.names, binary.BigEndian.Uint64(b))
	}
	if !slices.IsSorted(k.names) {
		return nil, errors.New("not in order")
	}
	return k, nil
}
