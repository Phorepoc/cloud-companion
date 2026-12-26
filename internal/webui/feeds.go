// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

// The Feeds API (internal/feeds). Devices with access to feeds read the posts, those that may change them add
// and remove feeds. Only a device that can manage Cloud Companion may add an address on this network: another one must not make the
// server fetch internal hosts.
//
//	GET  /phe/feeds          {feeds, posts, errors}: the owner's feeds and their posts merged, newest first
//	POST /phe/feeds          {feeds: [{url, title}]}: replaces the list; each new address is read first
//	POST /phe/feeds/add      {url, title?}: adds one feed (read first)
//	POST /phe/feeds/remove   {url}: removes one feed
//	GET  /phe/feeds/state    {read, starred}: post ids, the same marks the web app keeps (prefs feeds.read)
//	POST /phe/feeds/mark     {op: read | unread | star | unstar, ids}
//	GET  /phe/feeds/posts/{post}/pictures/{picture}   a picture of a post, by their ids: fetched here (internal/feeds)
//
// Shared with feed readers, off unless the owner turns it on: feedshare.go.

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/phorepoc/cloud-companion/internal/feeds"
	"github.com/phorepoc/cloud-companion/internal/store"
)

type feedsAPI struct {
	a  *auth
	st *store.Store
	f  *feeds.Service
	// live tells the other devices that sync feeds (a phone's Feeds) of a change: feeds/changed (nil in tests)
	live interface {
		PublishOthers(dev, topic, kind string, data map[string]any)
	}
}

func (fa *feedsAPI) changed(dev string) {
	if fa.live != nil {
		fa.live.PublishOthers(dev, "feeds", "changed", nil)
	}
}

const (
	feedsSetting = "feeds"
	// read and starred post ids; read is the web app's own pref (web/src/desktop/feeds.ts), so the browser and the phone agree
	readSetting    = prefsPrefix + "feeds.read"
	starredSetting = prefsPrefix + "feeds.starred"
	readMax        = 3000
	maxFeeds       = 50
)

// marksMu keeps two devices marking at once from losing each other's marks.
var marksMu sync.Mutex

func (fa *feedsAPI) ids(setting string) []string {
	out := []string{}
	if s := fa.st.Setting(setting); s != "" {
		json.Unmarshal([]byte(s), &out)
	}
	return out
}

// publicAddress refuses feeds on this network (loopback, private, link-local) for devices that can't manage Cloud Companion.
// PHECLOUD_FEEDS_ALLOW_PRIVATE=1 lets them, for test servers whose feeds run on localhost.
func publicAddress(ctx context.Context, u string) error {
	if os.Getenv("PHECLOUD_FEEDS_ALLOW_PRIVATE") == "1" {
		return nil
	}
	p, err := url.Parse(u)
	if err != nil {
		return err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, p.Hostname())
	if err != nil {
		return errors.New("that address cannot be found")
	}
	for _, ip := range ips {
		if ip.IP.IsLoopback() || ip.IP.IsPrivate() || ip.IP.IsLinkLocalUnicast() || ip.IP.IsUnspecified() {
			return errors.New("Only a device that can manage Cloud Companion can add a feed on this network.")
		}
	}
	return nil
}

func (fa *feedsAPI) list() []feeds.Feed {
	out := []feeds.Feed{}
	if s := fa.st.Setting(feedsSetting); s != "" {
		json.Unmarshal([]byte(s), &out)
	}
	return out
}

func (fa *feedsAPI) routes(mux *router) {
	fa.shareRoutes(mux) // feedshare.go: the feeds for readers, public or with a token
	mux.HandleFunc("GET /phe/feeds", func(w http.ResponseWriter, r *http.Request) {
		list := fa.list()
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		res := fa.f.All(ctx, list)
		reply(w, 200, map[string]any{"feeds": list, "posts": res.Posts, "errors": res.Errors})
	})
	mux.HandleFunc("POST /phe/feeds", func(w http.ResponseWriter, r *http.Request) {
		dev := callerOf(r).dev
		var in struct {
			Feeds []feeds.Feed `json:"feeds"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		if len(in.Feeds) > 50 {
			bad(w, 400, "at most 50 feeds")
			return
		}
		old := map[string]bool{}
		for _, f := range fa.list() {
			old[f.URL] = true
		}
		seen := map[string]bool{}
		out := []feeds.Feed{}
		for _, f := range in.Feeds {
			f.URL, f.Title = strings.TrimSpace(f.URL), strings.TrimSpace(f.Title)
			if err := feeds.Check(f.URL); err != nil {
				bad(w, 400, err.Error())
				return
			}
			if seen[f.URL] {
				continue
			}
			seen[f.URL] = true
			if !old[f.URL] { // tried before it is kept
				if !callerOf(r).list.Manage {
					if err := publicAddress(r.Context(), f.URL); err != nil {
						bad(w, 403, err.Error())
						return
					}
				}
				ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
				title, _, err := fa.f.Read(ctx, f.URL)
				cancel()
				if err != nil {
					bad(w, 422, f.URL+": "+err.Error())
					return
				}
				if f.Title == "" {
					f.Title = title
				}
			}
			out = append(out, f)
		}
		b, _ := json.Marshal(out)
		if err := fa.st.SetSetting(feedsSetting, string(b)); err != nil {
			bad(w, 500, "could not save the feeds")
			return
		}
		fa.changed(dev)
		reply(w, 200, map[string]any{"feeds": out})
	})
	mux.HandleFunc("POST /phe/feeds/add", func(w http.ResponseWriter, r *http.Request) {
		dev := callerOf(r).dev
		var in feeds.Feed
		if !readJSON(w, r, &in) {
			return
		}
		in.URL, in.Title = strings.TrimSpace(in.URL), strings.TrimSpace(in.Title)
		if err := feeds.Check(in.URL); err != nil {
			bad(w, 400, err.Error())
			return
		}
		if !callerOf(r).list.Manage {
			if err := publicAddress(r.Context(), in.URL); err != nil {
				bad(w, 403, err.Error())
				return
			}
		}
		marksMu.Lock()
		defer marksMu.Unlock()
		list := fa.list()
		if slices.ContainsFunc(list, func(f feeds.Feed) bool { return f.URL == in.URL }) {
			reply(w, 200, map[string]any{"feeds": list})
			return
		}
		if len(list) >= maxFeeds {
			bad(w, 400, "at most 50 feeds")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		title, _, err := fa.f.Read(ctx, in.URL)
		cancel()
		if err != nil {
			bad(w, 422, in.URL+": "+err.Error())
			return
		}
		if in.Title == "" {
			in.Title = title
		}
		list = append(list, in)
		b, _ := json.Marshal(list)
		if err := fa.st.SetSetting(feedsSetting, string(b)); err != nil {
			bad(w, 500, "could not save the feeds")
			return
		}
		fa.changed(dev)
		reply(w, 200, map[string]any{"feeds": list})
	})
	mux.HandleFunc("POST /phe/feeds/remove", func(w http.ResponseWriter, r *http.Request) {
		dev := callerOf(r).dev
		var in struct{ URL string }
		if !readJSON(w, r, &in) {
			return
		}
		marksMu.Lock()
		defer marksMu.Unlock()
		list := slices.DeleteFunc(fa.list(), func(f feeds.Feed) bool { return f.URL == strings.TrimSpace(in.URL) })
		b, _ := json.Marshal(list)
		if err := fa.st.SetSetting(feedsSetting, string(b)); err != nil {
			bad(w, 500, "could not save the feeds")
			return
		}
		fa.changed(dev)
		reply(w, 200, map[string]any{"feeds": list})
	})
	mux.HandleFunc("GET /phe/feeds/posts/{post}/pictures/{picture}", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer cancel()
		b, kind, err := fa.f.Picture(ctx, fa.list(), r.PathValue("post"), r.PathValue("picture"))
		switch {
		case errors.Is(err, feeds.ErrNoPicture):
			bad(w, 404, err.Error())
			return
		case err != nil:
			bad(w, 502, feeds.ErrPicture.Error())
			return
		}
		h := w.Header()
		h.Set("Content-Type", kind)
		h.Set("Content-Length", strconv.Itoa(len(b)))
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		h.Set("Cache-Control", "private, max-age=3600")
		w.Write(b)
	})
	mux.HandleFunc("GET /phe/feeds/state", func(w http.ResponseWriter, r *http.Request) {
		marksMu.Lock()
		defer marksMu.Unlock()
		reply(w, 200, map[string]any{"read": fa.ids(readSetting), "starred": fa.ids(starredSetting)})
	})
	mux.HandleFunc("POST /phe/feeds/mark", func(w http.ResponseWriter, r *http.Request) {
		dev := callerOf(r).dev
		var in struct {
			Op  string
			IDs []string
		}
		if !readJSON(w, r, &in) {
			return
		}
		setting, on := map[string]string{"read": readSetting, "unread": readSetting, "star": starredSetting, "unstar": starredSetting}[in.Op], in.Op == "read" || in.Op == "star"
		if setting == "" || len(in.IDs) > readMax {
			bad(w, 400, "op is read, unread, star or unstar, with up to 3000 ids")
			return
		}
		marksMu.Lock()
		defer marksMu.Unlock()
		cur := fa.ids(setting)
		drop := map[string]bool{}
		for _, id := range in.IDs {
			drop[id] = true
		}
		cur = slices.DeleteFunc(cur, func(id string) bool { return drop[id] })
		if on {
			cur = append(cur, in.IDs...)
		}
		if len(cur) > readMax { // the oldest marks go first, as in the web app
			cur = cur[len(cur)-readMax:]
		}
		b, _ := json.Marshal(cur)
		if err := fa.st.SetSetting(setting, string(b)); err != nil {
			bad(w, 500, "could not save the marks")
			return
		}
		fa.changed(dev)
		reply(w, 200, map[string]any{"ok": true})
	})
}
