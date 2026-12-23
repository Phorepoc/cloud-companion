// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package mailpics

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/safehtml"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestRefusedAddresses(t *testing.T) {
	for _, a := range []string{"127.0.0.1", "10.1.2.3", "172.16.0.9", "192.168.200.201", "169.254.169.254", "100.64.0.1", "0.0.0.0", "224.0.0.1", "255.255.255.255",
		"::1", "::", "fe80::1", "fc00::1", "fd12:3456::1", "ff02::1", "::ffff:127.0.0.1", "::ffff:192.168.1.1", "64:ff9b::a00:1", "2002:c0a8:101::1", "198.18.0.1", "192.0.2.1"} {
		if !Refused(netip.MustParseAddr(a)) {
			t.Errorf("%s is fetched from; it must be refused", a)
		}
	}
	for _, a := range []string{"93.184.216.34", "1.1.1.1", "2606:4700:4700::1111", "172.32.0.1", "100.128.0.1"} {
		if Refused(netip.MustParseAddr(a)) {
			t.Errorf("%s is refused; it is a public address", a)
		}
	}
	if !Refused(netip.Addr{}) {
		t.Error("no address at all must be refused")
	}
}

func TestRefusedURLs(t *testing.T) {
	for _, raw := range []string{"ftp://example.org/a.png", "file:///etc/passwd", "javascript:alert(1)", "http://user:pw@example.org/a.png", "http://user@example.org/a.png",
		"http://example.org:8080/a.png", "https://example.org:22/a.png", "http://example.org:443/a.png", "http://127.0.0.1/a.png", "http://[::1]/a.png", "http://192.168.200.201/a.png",
		"http://169.254.169.254/latest/meta-data/", "https://10.0.0.1/a.png", "http:///a.png", "//example.org/a.png", "a.png"} {
		u, err := url.Parse(raw)
		if err == nil {
			err = checkURL(u)
		}
		if err == nil {
			t.Errorf("%s would be fetched; it must be refused", raw)
		}
	}
	for _, raw := range []string{"http://example.org/a.png", "https://example.org/a.png?x=1", "https://example.org:443/a.png", "http://example.org:80/a.png", "https://93.184.216.34/a.png"} {
		u, _ := url.Parse(raw)
		if err := checkURL(u); err != nil {
			t.Errorf("%s is refused: %v", raw, err)
		}
	}
	// the real fetcher, with its real rules, connects to nothing local: neither by address nor by a name that resolves to one
	f := NewFetcher()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("a refused address was connected to") }))
	defer srv.Close()
	for _, raw := range []string{srv.URL + "/a.png", "http://localhost/a.png", "http://127.0.0.1/a.png", "http://[::1]/a.png"} {
		if _, _, err := f.Get(context.Background(), raw); err == nil {
			t.Errorf("%s was fetched", raw)
		}
	}
}

// local lets a fetcher reach the given test servers and nothing else; every other rule stays as it is.
func local(f *Fetcher, servers ...*httptest.Server) {
	ok := map[string]bool{}
	for _, s := range servers {
		ok[strings.TrimPrefix(s.URL, "http://")] = true
	}
	rule := f.allowed
	f.allowed = func(ap netip.AddrPort) bool { return ok[ap.String()] || rule(ap) }
	f.check = func(u *url.URL) error {
		if ok[u.Host] && u.User == nil && u.Scheme == "http" {
			return nil
		}
		return checkURL(u)
	}
}

func TestFetchTellsTheSenderNothing(t *testing.T) {
	pic := pngBytes(t)
	var mu sync.Mutex
	var seen []http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Clone())
		mu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: "track", Value: "you"})
		switch r.URL.Path {
		case "/hop":
			http.Redirect(w, r, "/a.png", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/inside":
			http.Redirect(w, r, "http://192.168.200.201/a.png", http.StatusFound)
		case "/meta":
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
		case "/file":
			http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
		case "/big":
			w.Write(append(pic, make([]byte, MaxPicture)...))
		case "/page":
			w.Header().Set("Content-Type", "image/png") // says picture, is a page
			w.Write([]byte("<html><script>alert(1)</script></html>"))
		case "/svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
		case "/gone":
			http.Error(w, "no", http.StatusNotFound)
		default:
			w.Header().Set("Content-Type", "text/plain") // says text, is a picture: the bytes decide
			w.Write(pic)
		}
	}))
	defer srv.Close()
	f := NewFetcher()
	local(f, srv)
	ctx := context.Background()

	b, kind, err := f.Get(ctx, srv.URL+"/a.png")
	if err != nil || kind != "image/png" || !bytes.Equal(b, pic) {
		t.Fatalf("a picture: %v %q %d bytes", err, kind, len(b))
	}
	if _, _, err := f.Get(ctx, srv.URL+"/hop"); err != nil { // twice: a cookie set the first time must not come back
		t.Fatalf("a redirect to a picture: %v", err)
	}
	if _, _, err := f.Get(ctx, srv.URL+"/a.png"); err != nil {
		t.Fatal(err)
	}
	for i, h := range seen {
		for _, k := range []string{"Cookie", "Referer", "Authorization", "Accept-Language", "Origin", "X-Forwarded-For", "Via", "Forwarded"} {
			if v := h.Get(k); v != "" {
				t.Errorf("request %d carries %s: %q", i, k, v)
			}
		}
		if h.Get("User-Agent") != userAgent {
			t.Errorf("request %d has User-Agent %q", i, h.Get("User-Agent"))
		}
	}
	for path, why := range map[string]string{"/loop": "a redirect loop", "/inside": "a redirect to a private address", "/meta": "a redirect to the link-local metadata address",
		"/file": "a redirect to a file", "/big": "a picture over the size limit", "/page": "a page named a picture", "/svg": "an SVG", "/gone": "a 404"} {
		if _, _, err := f.Get(ctx, srv.URL+path); err == nil {
			t.Errorf("%s was accepted", why)
		}
	}
	if _, _, err := f.Get(ctx, strings.Replace(srv.URL, "http://", "http://me:secret@", 1)+"/a.png"); err == nil {
		t.Error("an address with credentials was fetched")
	}
}

func TestInline(t *testing.T) {
	pic := pngBytes(t)
	data := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pic)
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[r.URL.Path]++
		if r.URL.Path == "/bad.png" {
			w.Write([]byte("not a picture"))
			return
		}
		w.Write(pic)
	}))
	defer srv.Close()
	f := NewFetcher()
	local(f, srv)
	embedded := func(cid string) ([]byte, error) {
		if cid == "logo@mail" {
			return pic, nil
		}
		if cid == "script@mail" {
			return []byte("<script>alert(1)</script>"), nil
		}
		return nil, errors.New("no such part")
	}
	doc := `<html><head><style>p{color:red}</style></head><body onload="alert(1)"><p>Hello</p>
<img src="cid:logo@mail" alt="Logo" width="40" height="20" onerror="alert(1)" style="position:fixed" srcset="http://tracker.example/x.png 2x">
<img src="CID:<logo@mail>"><img src="cid:missing@mail"><img src="cid:script@mail">
<img src="` + srv.URL + `/a.png" width="100%"><img src="` + srv.URL + `/a.png"><img src="` + srv.URL + `/bad.png">
<img src="http://192.168.200.201/inside.png"><img src="/relative.png"><img src="file:///etc/passwd"><img src="javascript:alert(1)"><img>
<img src="` + data + `"><img src="data:text/html;base64,PHNjcmlwdD5hbGVydCgxKTwvc2NyaXB0Pg=="><img src="data:image/svg+xml,<svg onload=alert(1)>">
<a href="https://example.org/">a link</a><script>alert(2)</script></body></html>`

	if n := Count(doc); n != 11 { // every cid, remote and data picture; not the relative, file, javascript and empty ones
		t.Errorf("Count = %d, want 11", n)
	}
	if c := Cids(doc); len(c) != 3 || !c["logo@mail"] || !c["missing@mail"] || !c["script@mail"] {
		t.Errorf("Cids = %v", c)
	}
	res := Inline(context.Background(), doc, embedded, f)
	if res.Shown != 5 || res.Left != 6 {
		t.Errorf("shown %d left %d, want 5 and 6", res.Shown, res.Left)
	}
	if hits["/a.png"] != 1 {
		t.Errorf("the same picture was fetched %d times", hits["/a.png"])
	}
	safe := safehtml.SanitizePictures(res.HTML)
	if got := strings.Count(safe, `src="`+data+`"`); got != 5 {
		t.Errorf("%d pictures in the safe text, want 5:\n%s", got, safe)
	}
	if strings.Count(safe, "<img") != 5 {
		t.Errorf("an img without a vetted picture is left:\n%s", safe)
	}
	for _, bad := range []string{"script", "onerror", "onload", "style", "srcset", "tracker", "192.168", "cid:", "file:", "javascript", "text/html", "svg", "relative", srv.URL, "100%"} {
		if strings.Contains(strings.ToLower(safe), bad) {
			t.Errorf("the safe text still has %q:\n%s", bad, safe)
		}
	}
	for _, good := range []string{`alt="Logo"`, `width="40"`, `height="20"`, "<p>Hello</p>", `href="https://example.org/"`} {
		if !strings.Contains(safe, good) {
			t.Errorf("the safe text lost %s:\n%s", good, safe)
		}
	}
	// not asked: the plain policy shows no picture at all, whatever the message carries
	if plain := safehtml.Sanitize(doc); strings.Contains(plain, "<img") || strings.Contains(plain, "data:") {
		t.Errorf("the plain view has a picture:\n%s", plain)
	}
	// the sanitiser on its own drops every img that is not a vetted data picture, should one ever reach it
	raw := `<img src="http://tracker.example/a.png"><img src="cid:x"><img src="data:image/svg+xml;base64,PHN2Zz4="><img src="data:text/html;base64,PGI+"><img src="` + data + `">`
	if got := safehtml.SanitizePictures(raw); strings.Count(got, "<img") != 1 || !strings.Contains(got, data) {
		t.Errorf("SanitizePictures kept more than the data picture: %s", got)
	}

	// without a fetcher only the message's own pictures are shown
	res = Inline(context.Background(), doc, embedded, nil)
	if res.Shown != 3 || res.Left != 8 {
		t.Errorf("no fetcher: shown %d left %d, want 3 and 8", res.Shown, res.Left)
	}
}

func TestInlineLimits(t *testing.T) {
	pic := pngBytes(t)
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { n++; w.Write(pic) }))
	defer srv.Close()
	f := NewFetcher()
	local(f, srv)
	var doc strings.Builder
	for i := 0; i < MaxRemote+5; i++ {
		doc.WriteString(`<img src="` + srv.URL + `/` + string(rune('a'+i)) + `.png">`)
	}
	res := Inline(context.Background(), doc.String(), nil, f)
	if n != MaxRemote || res.Shown != MaxRemote || res.Left != 5 {
		t.Errorf("fetched %d, shown %d, left %d; want %d, %d and 5", n, res.Shown, res.Left, MaxRemote, MaxRemote)
	}
	// the message's pictures in all: four of 1.9 MB are 7.6 MB, so the fourth is left out
	big := append(pic, make([]byte, MaxPicture-len(pic)-100<<10)...)
	res = Inline(context.Background(), `<img src="cid:a"><img src="cid:b"><img src="cid:c"><img src="cid:d">`, func(string) ([]byte, error) { return big, nil }, nil)
	if res.Shown != 3 || res.Left != 1 {
		t.Errorf("total size: shown %d left %d, want 3 and 1", res.Shown, res.Left)
	}
}
