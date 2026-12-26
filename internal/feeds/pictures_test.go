// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package feeds

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func item(title, inner string) string {
	return `<item><title>` + title + `</title><link>https://x.test/a/` + title + `</link>` + inner + `</item>`
}

func rssOf(items ...string) string {
	return `<?xml version="1.0"?><rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:media="http://search.yahoo.com/mrss/"><channel><title>T</title>` + strings.Join(items, "") + `</channel></rss>`
}

func srcs(p Post) string {
	var l []string
	for _, x := range p.Pictures {
		l = append(l, x.src)
	}
	return strings.Join(l, " ")
}

func TestPicturesOfAPost(t *testing.T) {
	cdata := func(s string) string { return `<content:encoded><![CDATA[` + s + `]]></content:encoded>` }
	many := strings.Builder{}
	for i := range 30 {
		fmt.Fprintf(&many, `<img src="/%d.png">`, i)
	}
	for _, c := range []struct{ title, inner, want string }{
		{"text", cdata(`<p>One</p><img src="https://pics.test/a.jpg?w=1&amp;h=2" alt="A  tram" width="640" height="480"><p>Two <img src='b.png'></p>`), "https://pics.test/a.jpg?w=1&h=2 https://x.test/a/b.png"},
		{"tracking", cdata(`<img src="https://count.test/p.gif" width="1" height="1"><img src="https://count.test/q.gif" height=0><img src="https://pics.test/a.jpg">`), "https://pics.test/a.jpg"},
		{"odd", cdata(`<img src="data:image/png;base64,AAAA"><img src="cid:x"><img><img src="file:///etc/passwd"><img src="javascript:alert(1)"><img src="//pics.test/c.jpg">`), "https://pics.test/c.jpg"},
		{"lazy", cdata(`<img src="data:image/gif;base64,R0" data-src="https://pics.test/late.jpg">`), "https://pics.test/late.jpg"},
		{"twice", cdata(`<img src="https://pics.test/a.jpg"><img src="https://pics.test/a.jpg">`), "https://pics.test/a.jpg"},
		{"beside", `<description>Words</description><media:content url="https://pics.test/s.jpg" medium="image" width="140"/><media:content url="https://pics.test/m.jpg" type="image/jpeg" width="1200"/>` +
			`<media:content url="https://pics.test/l.jpg" medium="image" width="4000"/><media:content url="https://pics.test/film.mp4" type="video/mp4"/>`, "https://pics.test/m.jpg"},
		{"both", cdata(`<img src="https://pics.test/a.jpg">`) + `<media:thumbnail url="https://pics.test/a-small.jpg"/>`, "https://pics.test/a.jpg"},
		{"group", `<media:group><media:thumbnail url="https://pics.test/g.jpg" width="100%"/></media:group>`, "https://pics.test/g.jpg"},
		{"enclosure", `<enclosure url="https://pics.test/e.png" type="image/png" length="5"/><enclosure url="https://pics.test/e.mp3" type="audio/mpeg"/>`, "https://pics.test/e.png"},
		{"none", `<enclosure url="https://pics.test/e.mp3" type="audio/mpeg"/><description>Words</description>`, ""},
	} {
		_, posts, err := Parse(strings.NewReader(rssOf(item(c.title, c.inner))), "https://x.test/feed")
		if err != nil {
			t.Fatal(err)
		}
		if got := srcs(posts[0]); got != c.want {
			t.Errorf("%s: %s, not %s", c.title, got, c.want)
		}
	}
	_, posts, _ := Parse(strings.NewReader(rssOf(item("text", cdata(`<p>One</p><img src="https://pics.test/a.jpg" alt="A  tram" width="640" height="480"><p onclick="x()">Two</p>`)),
		item("many", cdata(many.String())), item("long", cdata(`<img src="/1.png"><img src="/2.png">`+strings.Repeat("<p>word</p>", 7000))))), "https://x.test/feed")
	p := posts[0]
	if len(p.Pictures) != 1 || p.Pictures[0].Alt != "A tram" || p.Pictures[0].Width != 640 || p.Pictures[0].Height != 480 || p.HTML != `<p>One</p><span data-picture="`+p.Pictures[0].ID+`"></span><p>Two</p>` {
		t.Errorf("%+v", p)
	}
	if n := len(posts[1].Pictures); n != maxPictures {
		t.Errorf("%d pictures of one post", n)
	}
	if posts[2].HTML != "" || len(posts[2].Pictures) != 1 {
		t.Errorf("a post that is too long: %d %+v", len(posts[2].HTML), posts[2].Pictures)
	}
	if b, _ := json.Marshal(p); strings.Contains(string(b), "pics.test") || !strings.Contains(string(b), `"pictures":[{"id":"`) {
		t.Errorf("a client gets %s", b)
	}
	if q := p.Plain(); q.HTML != "<p>One</p><p>Two</p>" || q.Pictures != nil || len(p.Pictures) != 1 {
		t.Errorf("without its pictures: %+v", q)
	}
}

func TestPicturesOfAnAtomEntry(t *testing.T) {
	const doc = `<feed xmlns="http://www.w3.org/2005/Atom" xmlns:media="http://search.yahoo.com/mrss/"><title>B</title>
<entry><title>One</title><link href="https://b.test/1"/><content type="html">&lt;p&gt;Words&lt;/p&gt;</content><media:content url="https://pics.test/m.jpg" medium="image"/></entry>
<entry><title>Two</title><link href="https://b.test/2"/><link rel="enclosure" type="image/jpeg" href="/e.jpg"/><summary>Words</summary></entry></feed>`
	_, posts, err := Parse(strings.NewReader(doc), "https://b.test/atom")
	if err != nil || len(posts) != 2 {
		t.Fatal(err, posts)
	}
	if posts[0].HTML != "<p>Words</p>" || srcs(posts[0]) != "https://pics.test/m.jpg" || srcs(posts[1]) != "https://b.test/e.jpg" {
		t.Errorf("%+v", posts)
	}
}

func pngOf(w, h int) []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)))
	return b.Bytes()
}

// site stands for the news sites: what it gives by address, and what it was asked for.
type site struct {
	mu    sync.Mutex
	has   map[string][]byte
	asked []string
	hold  chan struct{} // when set, an answer waits for it
}

func (s *site) get(_ context.Context, src string) ([]byte, string, error) {
	s.mu.Lock()
	s.asked = append(s.asked, src)
	b, hold := s.has[src], s.hold
	s.mu.Unlock()
	if hold != nil {
		<-hold
	}
	if b == nil {
		return nil, "", errors.New("HTTP 404")
	}
	return b, "image/png", nil
}

func (s *site) count() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.asked) }

func withSite(t *testing.T, doc string) (*Service, *site, []Feed) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(doc)) }))
	t.Cleanup(srv.Close)
	s, n := New(), &site{has: map[string][]byte{}}
	s.Fetch = n.get
	return s, n, []Feed{{URL: srv.URL}}
}

func TestAPictureIsFetchedOnceAndKept(t *testing.T) {
	s, n, list := withSite(t, rssOf(item("one", `<description>&lt;img src="https://pics.test/a.png"&gt;&lt;img src="https://pics.test/gone.png"&gt;&lt;img src="https://pics.test/dot.png"&gt;</description>`)))
	n.has["https://pics.test/a.png"], n.has["https://pics.test/dot.png"] = pngOf(40, 30), pngOf(1, 1)
	now := time.Now()
	s.pics.now = func() time.Time { return now } // read under the lock
	later := func(d time.Duration) { s.pics.mu.Lock(); now = now.Add(d); s.pics.mu.Unlock() }
	ctx := t.Context()
	p := s.All(ctx, list).Posts[0]
	if n.count() != 0 {
		t.Fatal("fetched before anybody asked")
	}
	a, gone, dot := p.Pictures[0].ID, p.Pictures[1].ID, p.Pictures[2].ID

	n.hold = make(chan struct{})
	short, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := s.Picture(short, list, p.ID, a); err == nil { // it left; the picture still comes, for the others
		t.Error("an answer for one that is gone")
	}
	got := make(chan error, 3)
	for range 3 {
		go func() {
			b, kind, err := s.Picture(ctx, list, p.ID, a)
			if err == nil && (kind != "image/png" || !bytes.Equal(b, pngOf(40, 30))) {
				err = errors.New("another picture")
			}
			got <- err
		}()
	}
	close(n.hold)
	for range 3 {
		if err := <-got; err != nil {
			t.Error(err)
		}
	}
	if n.count() != 1 {
		t.Errorf("asked %d times: %v", n.count(), n.asked)
	}
	for range 2 {
		if _, _, err := s.Picture(ctx, list, p.ID, gone); err != ErrPicture {
			t.Error(err)
		}
		if _, _, err := s.Picture(ctx, list, p.ID, dot); err != ErrNoPicture {
			t.Error("a dot that counts readers:", err)
		}
	}
	if n.count() != 3 {
		t.Errorf("asked %d times", n.count())
	}
	later(keepFailFor)
	s.Picture(ctx, list, p.ID, a)
	s.Picture(ctx, list, p.ID, gone)
	if n.count() != 4 {
		t.Errorf("one that failed is tried again later, one that is here isn't: %d", n.count())
	}
	later(keepPicFor)
	s.Picture(ctx, list, p.ID, a)
	if n.count() != 5 {
		t.Errorf("a day later: %d", n.count())
	}

	// only what a post of these feeds shows
	for _, no := range [][2]string{{p.ID, "0123456789abcdef"}, {"0123456789abcdef", a}, {p.ID, "https://pics.test/a.png"}, {"", ""}} {
		if _, _, err := s.Picture(ctx, list, no[0], no[1]); err != ErrNoPicture {
			t.Errorf("%v: %v", no, err)
		}
	}
	if _, _, err := s.Picture(ctx, nil, p.ID, a); err != ErrNoPicture {
		t.Error("the feed was removed:", err)
	}
	if n.count() != 5 {
		t.Errorf("asked for %v", n.asked)
	}
}

func TestPicturesAreKeptWithinALimit(t *testing.T) {
	s, n, list := withSite(t, rssOf(item("one", `<description>&lt;img src="https://pics.test/1"&gt;&lt;img src="https://pics.test/2"&gt;&lt;img src="https://pics.test/3"&gt;</description>`)))
	for _, k := range "123" {
		n.has["https://pics.test/"+string(k)] = pngOf(50, 50)
	}
	now := time.Now()
	s.pics.now = func() time.Time { now = now.Add(time.Second); return now }
	s.pics.most = 2*len(pngOf(50, 50)) + 5
	p := s.All(t.Context(), list).Posts[0]
	for _, i := range []int{0, 1, 0, 2, 0, 1} { // the third takes the place of the second, which was not used for longest
		if _, _, err := s.Picture(t.Context(), list, p.ID, p.Pictures[i].ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(n.asked, " "); got != "https://pics.test/1 https://pics.test/2 https://pics.test/3 https://pics.test/2" {
		t.Error(got)
	}
	s.pics.mu.Lock()
	defer s.pics.mu.Unlock()
	if s.pics.size > s.pics.most || len(s.pics.kept) != 2 {
		t.Errorf("%d bytes in %d", s.pics.size, len(s.pics.kept))
	}
}

// The fetcher is the one for mail, with its rules: nothing on this network, whatever a feed says.
func TestAFeedCantReachThisNetwork(t *testing.T) {
	hit := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { t.Error("connected"); w.Write(pngOf(9, 9)) }))
	defer hit.Close()
	s, _, list := withSite(t, rssOf(item("one", `<description>&lt;img src="`+hit.URL+`/a.png"&gt;&lt;img src="http://localhost/a.png"&gt;&lt;img src="http://169.254.169.254/latest"&gt;</description>`)))
	s.Fetch = New().Fetch
	p := s.All(t.Context(), list).Posts[0]
	for _, x := range p.Pictures {
		if _, _, err := s.Picture(t.Context(), list, p.ID, x.ID); err != ErrPicture {
			t.Errorf("%s: %v", x.src, err)
		}
	}
}
