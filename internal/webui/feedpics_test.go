// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/feeds"
	"github.com/phorepoc/cloud-companion/internal/store"
)

// A picture of a post is had by post and picture, by a device with the feeds, and never through a share.
func TestFeedPictures(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<rss version="2.0"><channel><title>News</title><item><title>Hello</title><link>https://n.test/1</link><description>&lt;p&gt;Body&lt;/p&gt;&lt;img src="https://pics.test/a.png" alt="A tram"&gt;&lt;img src="https://pics.test/gone.png"&gt;</description></item></channel></rss>`))
	}))
	defer up.Close()
	st := store.OpenTest(t)
	mux := newRouter(newAuth(st))
	fe := &feedsAPI{a: newAuth(st), st: st, f: feeds.New()}
	var pic bytes.Buffer
	png.Encode(&pic, image.NewGray(image.Rect(0, 0, 9, 9)))
	var asked atomic.Int32
	fe.f.Fetch = func(_ context.Context, src string) ([]byte, string, error) {
		asked.Add(1)
		if src != "https://pics.test/a.png" {
			return nil, "", errors.New("dial tcp 10.1.2.3: refused")
		}
		return pic.Bytes(), "image/png", nil
	}
	fe.routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mk := func(l access.List) *fakeDevice {
		id, key, err := st.NewDevice("d", l)
		if err != nil {
			t.Fatal(err)
		}
		return &fakeDevice{id, key, srv}
	}
	owner, reader := mk(access.Everything()), mk(may(false, "feeds", "read"))
	if code, j := owner.call(t, "POST", "/phe/feeds/add", map[string]any{"url": up.URL + "/rss"}); code != 200 {
		t.Fatal(code, j)
	}
	_, j := reader.call(t, "GET", "/phe/feeds", nil)
	p := j["posts"].([]any)[0].(map[string]any)
	pics := p["pictures"].([]any)
	first, gone := pics[0].(map[string]any), pics[1].(map[string]any)
	if first["alt"] != "A tram" || p["html"] != fmt.Sprintf(`<p>Body</p><span data-picture="%s"></span><span data-picture="%s"></span>`, first["id"], gone["id"]) || strings.Contains(fmt.Sprint(j), "pics.test") {
		t.Fatalf("%v", p)
	}
	at := func(post, pic any) string { return fmt.Sprintf("/phe/feeds/posts/%s/pictures/%s", post, pic) }
	get := func(d *fakeDevice, path string) (*http.Response, []byte) {
		t.Helper()
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		if d != nil {
			req.Header.Set("X-Phe-Auth", signV2(d.id, d.key, "GET", req.URL, nil))
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, b
	}
	if asked.Load() != 0 {
		t.Error("fetched before anybody asked")
	}
	for range 2 {
		if res, b := get(reader, at(p["id"], first["id"])); res.StatusCode != 200 || !bytes.Equal(b, pic.Bytes()) || res.Header.Get("Content-Type") != "image/png" ||
			res.Header.Get("Content-Security-Policy") != "default-src 'none'; sandbox" || res.Header.Get("Cache-Control") != "private, max-age=3600" {
			t.Errorf("%d %v", res.StatusCode, res.Header)
		}
	}
	if asked.Load() != 1 {
		t.Errorf("fetched %d times", asked.Load())
	}
	if res, b := get(reader, at(p["id"], gone["id"])); res.StatusCode != 502 || strings.Contains(string(b), "10.1.2.3") {
		t.Errorf("%d %s", res.StatusCode, b)
	}
	for _, path := range []string{at(p["id"], "0123456789abcdef"), at("0123456789abcdef", first["id"]), at(p["id"], "https:%2F%2Fpics.test%2Fa.png")} {
		if res, _ := get(reader, path); res.StatusCode != 404 {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
	}
	if res, _ := get(nil, at(p["id"], first["id"])); res.StatusCode != 403 {
		t.Errorf("a stranger: %d", res.StatusCode)
	}
	if res, _ := get(mk(may(false, "mail", "change", "ai", "on")), at(p["id"], first["id"])); res.StatusCode != 403 {
		t.Errorf("without the feeds: %d", res.StatusCode)
	}

	owner.call(t, "POST", "/phe/feeds/share", map[string]any{"mode": "public"})
	for _, path := range []string{"/feeds/index.json", "/feeds/atom.xml"} {
		if res, b := get(nil, path); res.StatusCode != 200 || strings.Contains(string(b), "picture") || strings.Contains(string(b), first["id"].(string)) || !strings.Contains(string(b), "Body") {
			t.Errorf("%s: %d %s", path, res.StatusCode, b)
		}
	}
	if res, _ := get(nil, fmt.Sprintf("/feeds/posts/%s/pictures/%s", p["id"], first["id"])); res.StatusCode != 404 {
		t.Errorf("a share serves pictures: %d", res.StatusCode)
	}
	if _, j := reader.call(t, "GET", "/phe/feeds", nil); j["posts"].([]any)[0].(map[string]any)["pictures"] == nil {
		t.Error("the share took them from the owner's devices")
	}
	if asked.Load() != 2 {
		t.Errorf("fetched %d times", asked.Load())
	}
}
