// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/feeds"
	"github.com/phorepoc/cloud-companion/internal/store"
)

func TestFeedsAPI(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rss" {
			w.Write([]byte("<html>not a feed</html>"))
			return
		}
		w.Write([]byte(`<rss version="2.0"><channel><title>News</title><item><title>Hello</title><link>https://n.test/1</link><pubDate>Fri, 30 Oct 2026 10:00:00 GMT</pubDate></item></channel></rss>`))
	}))
	defer up.Close()
	st := store.OpenTest(t)
	mux := newRouter(newAuth(st))
	(&feedsAPI{a: newAuth(st), st: st, f: feeds.New()}).routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mk := func(manage bool) *fakeDevice {
		id, key, err := st.NewDevice("d", listOf(manage))
		if err != nil {
			t.Fatal(err)
		}
		return &fakeDevice{id, key, srv}
	}
	owner, phone := mk(true), mk(false)
	if code, _ := (&fakeDevice{"nobody", []byte("x"), srv}).call(t, "GET", "/phe/feeds", nil); code != 403 {
		t.Fatalf("an unpaired caller got %d", code)
	}
	if code, j := phone.call(t, "GET", "/phe/feeds", nil); code != 200 || len(j["posts"].([]any)) != 0 {
		t.Fatalf("no feeds yet: %d %v", code, j)
	}
	add := map[string]any{"feeds": []map[string]any{{"url": up.URL + "/rss"}}}
	if code, _ := phone.call(t, "POST", "/phe/feeds", add); code != 403 {
		t.Fatal("only the owner changes the feeds")
	}
	if code, _ := owner.call(t, "POST", "/phe/feeds", map[string]any{"feeds": []map[string]any{{"url": up.URL + "/page"}}}); code != 422 {
		t.Fatal("an address that is not a feed is refused")
	}
	if code, _ := owner.call(t, "POST", "/phe/feeds", map[string]any{"feeds": []map[string]any{{"url": "file:///etc/passwd"}}}); code != 400 {
		t.Fatal("only http and https")
	}
	if code, j := owner.call(t, "POST", "/phe/feeds", add); code != 200 || j["feeds"].([]any)[0].(map[string]any)["title"] != "News" {
		t.Fatalf("adding a feed: %d %v", code, j)
	}
	code, j := phone.call(t, "GET", "/phe/feeds", nil)
	ps, _ := j["posts"].([]any)
	if code != 200 || len(ps) != 1 || ps[0].(map[string]any)["title"] != "Hello" || ps[0].(map[string]any)["feed"] != "News" {
		t.Fatalf("the posts: %d %v", code, j)
	}
}

// A paired phone keeps read and starred marks in step with the web app (the same feeds.read pref), and adds and removes
// single feeds; only a device that can manage may add a feed on this network.
func TestFeedsSyncForDevices(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<rss version="2.0"><channel><title>News</title><item><title>Hello</title><link>https://n.test/1</link></item></channel></rss>`))
	}))
	defer up.Close()
	st := store.OpenTest(t)
	mux := newRouter(newAuth(st))
	pushed := &fakePush{}
	(&feedsAPI{a: newAuth(st), st: st, f: feeds.New(), live: pushed}).routes(mux)
	(&prefsAPI{a: newAuth(st), st: st, live: pushed}).routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mk := func(manage bool) *fakeDevice {
		id, key, err := st.NewDevice("d", listOf(manage))
		if err != nil {
			t.Fatal(err)
		}
		return &fakeDevice{id, key, srv}
	}
	owner, phone := mk(true), mk(false)
	// marks
	if code, _ := phone.call(t, "POST", "/phe/feeds/mark", map[string]any{"op": "read", "ids": []string{"a", "b", "c"}}); code != 200 {
		t.Fatal("mark read")
	}
	phone.call(t, "POST", "/phe/feeds/mark", map[string]any{"op": "unread", "ids": []string{"b"}})
	phone.call(t, "POST", "/phe/feeds/mark", map[string]any{"op": "star", "ids": []string{"c"}})
	phone.call(t, "POST", "/phe/feeds/mark", map[string]any{"op": "read", "ids": []string{"a"}}) // twice: kept once
	_, j := owner.call(t, "GET", "/phe/feeds/state", nil)
	if fmt.Sprint(j["read"]) != "[c a]" || fmt.Sprint(j["starred"]) != "[c]" {
		t.Fatalf("state %v", j)
	}
	if _, p := owner.call(t, "GET", "/phe/prefs", nil); p["prefs"].(map[string]any)["feeds.read"] != `["c","a"]` {
		t.Fatalf("the web app's pref: %v", p)
	}
	owner.call(t, "PUT", "/phe/prefs/feeds.read", map[string]any{"value": `["z"]`}) // read in a browser
	if _, j := phone.call(t, "GET", "/phe/feeds/state", nil); fmt.Sprint(j["read"]) != "[z]" {
		t.Fatalf("the browser's marks reach the phone: %v", j)
	}
	if code, _ := phone.call(t, "POST", "/phe/feeds/mark", map[string]any{"op": "like", "ids": []string{"a"}}); code != 400 {
		t.Fatal("an unknown op")
	}
	// one feed at a time
	if code, _ := phone.call(t, "POST", "/phe/feeds/add", map[string]any{"url": up.URL + "/rss"}); code != 403 {
		t.Fatalf("a phone added a feed on this network: %d", code)
	}
	if code, j := owner.call(t, "POST", "/phe/feeds/add", map[string]any{"url": up.URL + "/rss"}); code != 200 || len(j["feeds"].([]any)) != 1 ||
		j["feeds"].([]any)[0].(map[string]any)["title"] != "News" {
		t.Fatalf("add: %d %v", code, j)
	}
	if _, j := owner.call(t, "POST", "/phe/feeds/add", map[string]any{"url": up.URL + "/rss"}); len(j["feeds"].([]any)) != 1 {
		t.Fatal("added twice")
	}
	t.Setenv("PHECLOUD_FEEDS_ALLOW_PRIVATE", "1")
	if code, j := phone.call(t, "POST", "/phe/feeds/add", map[string]any{"url": up.URL + "/other"}); code != 200 || len(j["feeds"].([]any)) != 2 {
		t.Fatalf("a test server lets the phone add a local feed: %d %v", code, j)
	}
	if code, j := phone.call(t, "POST", "/phe/feeds/remove", map[string]any{"url": up.URL + "/rss"}); code != 200 || len(j["feeds"].([]any)) != 1 {
		t.Fatalf("remove: %d %v", code, j)
	}
	if code, _ := phone.call(t, "POST", "/phe/feeds/add", map[string]any{"url": "ftp://x"}); code != 400 {
		t.Fatal("not a web address")
	}
	// each change told the other devices, never the one that made it: marks (4 by the phone, 1 browser pref, 1 refused),
	// adds (owner once, the twice-added skipped; phone once), the remove
	want := []string{"not " + phone.id, "not " + phone.id, "not " + phone.id, "not " + phone.id, "not " + owner.id,
		"not " + owner.id, "not " + phone.id, "not " + phone.id}
	if fmt.Sprint(pushed.to) != fmt.Sprint(want) {
		t.Fatalf("pushed %v, want %v", pushed.to, want)
	}
}

type fakePush struct{ to []string }

func (f *fakePush) PublishOthers(dev, topic, kind string, data map[string]any) {
	if topic == "feeds" && kind == "changed" {
		f.to = append(f.to, "not "+dev)
	}
}
