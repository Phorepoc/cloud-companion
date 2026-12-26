// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package feeds

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif" // for DecodeConfig
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"

	"github.com/phorepoc/cloud-companion/internal/mailpics"
)

// The pictures of posts. A reader asks this server for them, by post and picture and never by an address, so the site they are on
// learns nothing of the reader, and the server fetches nothing but what a post of the owner's feeds shows. They are fetched when
// somebody asks, under the rules for the pictures of mail (internal/mailpics), and kept for a while for the other devices.

// Picture is one that a post has. Its address stays here.
type Picture struct {
	ID     string `json:"id"` // of its address: the same as long as the post shows the same picture
	Alt    string `json:"alt,omitempty"`
	Width  int    `json:"width,omitempty"` // as the post gives them
	Height int    `json:"height,omitempty"`
	src    string
}

const (
	maxPictures = 20       // of a post
	maxAlt      = 300      // characters
	leadWidth   = 1600     // a picture the feed offers in several sizes is taken no wider than this
	keepPics    = 32 << 20 // bytes of pictures that are kept
	keepPicFor  = 24 * time.Hour
	keepFailFor = 5 * time.Minute // a picture that can't be had is not asked for again at once
	picsAtOnce  = 6
)

var (
	ErrNoPicture = errors.New("This picture is not there.")
	ErrPicture   = errors.New("This picture can't be fetched from its page.")
)

// media is a picture as a feed offers it beside a post's text: an enclosure, or Media RSS. Body is the text of an Atom content.
type media struct {
	URL    string `xml:"url,attr"`
	Type   string `xml:"type,attr"`
	Medium string `xml:"medium,attr"`
	Width  string `xml:"width,attr"`
	Height string `xml:"height,attr"`
	Body   string `xml:",chardata"`
}

type mediaRSS struct {
	Media  []media `xml:"content"`
	Thumbs []media `xml:"thumbnail"`
	Groups []struct {
		Media  []media `xml:"content"`
		Thumbs []media `xml:"thumbnail"`
	} `xml:"group"`
}

func (m mediaRSS) pictures() []media {
	l, thumbs := m.Media, m.Thumbs
	for _, g := range m.Groups {
		l, thumbs = append(l, g.Media...), append(thumbs, g.Thumbs...)
	}
	return append(only(l), thumbs...)
}

// only are those that say they are pictures.
func only(l []media) (out []media) {
	for _, m := range l {
		if m.Medium == "image" || strings.HasPrefix(m.Type, "image/") {
			out = append(out, m)
		}
	}
	return out
}

func (it rssItem) pictures() []media { return append(it.mediaRSS.pictures(), only(it.Enclosures)...) }

func (e atomEntry) pictures() []media {
	l := e.mediaRSS.pictures()
	for _, k := range e.Links {
		if k.Rel == "enclosure" {
			l = append(l, only([]media{{URL: k.Href, Type: k.Type}})...)
		}
	}
	return l
}

// text is an entry's own content, not one of Media RSS.
func (e atomEntry) text() string {
	for _, m := range e.Media {
		if m.URL == "" && strings.TrimSpace(m.Body) != "" {
			return m.Body
		}
	}
	return ""
}

// best is the widest of a post's pictures, which are mostly one in several sizes; none that is far wider than a page.
func best(l []media, link string) []Picture {
	var out []Picture
	for _, m := range l {
		p, ok := picture(m.URL, "", m.Width, m.Height, link)
		if ok && (len(out) == 0 || p.Width <= leadWidth && (p.Width > out[0].Width || out[0].Width > leadWidth)) {
			out = []Picture{p}
		}
	}
	return out
}

// picture is one a post shows; not ok for what is no web address, or so small that it only counts readers.
func picture(src, alt, width, height, link string) (Picture, bool) {
	u, err := url.Parse(strings.TrimSpace(src))
	if err != nil || strings.TrimSpace(src) == "" {
		return Picture{}, false
	}
	if base, err := url.Parse(link); err == nil {
		u = base.ResolveReference(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return Picture{}, false
	}
	w, h := pixels(width), pixels(height)
	if w >= 0 && tiny(w) || h >= 0 && tiny(h) {
		return Picture{}, false
	}
	if r := []rune(clean(alt)); len(r) > maxAlt {
		alt = string(r[:maxAlt-1]) + "…"
	} else {
		alt = string(r)
	}
	sum := sha256.Sum256([]byte(u.String()))
	return Picture{ID: hex.EncodeToString(sum[:8]), Alt: alt, Width: max(w, 0), Height: max(h, 0), src: u.String()}, true
}

// pixels is a size as HTML gives it, -1 when it doesn't say.
func pixels(s string) int {
	n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(s), "px"))
	if err != nil || n < 0 || n > 20000 {
		return -1
	}
	return n
}

func tiny(side int) bool { return side < 3 }

// illustrate takes the pictures out of a post's HTML and leaves a mark where each stood. The rest of the text stays as it was.
func illustrate(text, link string) (string, []Picture) {
	if !strings.Contains(strings.ToLower(text), "<img") {
		return text, nil
	}
	var b strings.Builder
	var pics []Picture
	seen := map[string]bool{}
	z := html.NewTokenizer(strings.NewReader(text))
	for {
		t := z.Next()
		if t == html.ErrorToken {
			break
		}
		raw := string(z.Raw()) // before Token, which reads on in it
		k := z.Token()
		if t != html.StartTagToken && t != html.SelfClosingTagToken || k.Data != "img" {
			b.WriteString(raw)
			continue
		}
		at := map[string]string{}
		for _, a := range k.Attr {
			at[a.Key] = a.Val
		}
		p, ok := picture(at["src"], at["alt"], at["width"], at["height"], link)
		if !ok && !strings.HasPrefix(at["src"], "http") { // it is put in by a script, from here
			p, ok = picture(at["data-src"], at["alt"], at["width"], at["height"], link)
		}
		if ok && !seen[p.ID] && len(pics) < maxPictures {
			seen[p.ID] = true
			pics = append(pics, p)
			b.WriteString(`<span data-picture="` + p.ID + `"></span>`)
		}
	}
	return b.String(), pics
}

// Plain is a post without its pictures, for readers that can't have them from here.
func (p Post) Plain() Post {
	for _, x := range p.Pictures {
		p.HTML = strings.Replace(p.HTML, `<span data-picture="`+x.ID+`"></span>`, "", 1)
	}
	p.Pictures = nil
	return p
}

// fetch gets a picture from its site, and its type.
type fetch func(ctx context.Context, src string) ([]byte, string, error)

func fetchPicture() fetch {
	f := mailpics.NewFetcher()
	f.Agent = "Mozilla/5.0 (compatible; feed pictures)"
	return f.Get
}

// pictures is what is kept of them, by address.
type pictures struct {
	most  int // bytes
	now   func() time.Time
	slots chan struct{}

	mu   sync.Mutex
	kept map[string]*kept
	size int
}

type kept struct {
	done     chan struct{} // closed when it is here, or failed
	b        []byte
	kind     string
	err      error
	at, used time.Time
}

func newPictures() pictures {
	return pictures{most: keepPics, now: time.Now, slots: make(chan struct{}, picsAtOnce), kept: map[string]*kept{}}
}

// Picture is a picture of a post of these feeds, and its type.
func (s *Service) Picture(ctx context.Context, list []Feed, post, id string) ([]byte, string, error) {
	src := s.source(list, post, id)
	if src == "" { // the feed may not have been read since the server started
		s.All(ctx, list)
		if src = s.source(list, post, id); src == "" {
			return nil, "", ErrNoPicture
		}
	}
	return s.pics.get(ctx, src, s.Fetch)
}

// source is the address of a picture of a post that is here.
func (s *Service) source(list []Feed, post, id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range list {
		for _, p := range s.got[f.URL].posts {
			if p.ID != post {
				continue
			}
			for _, x := range p.Pictures {
				if x.ID == id {
					return x.src
				}
			}
		}
	}
	return ""
}

func (p *pictures) get(ctx context.Context, src string, fetch fetch) ([]byte, string, error) {
	p.mu.Lock()
	p.drop()
	k := p.kept[src]
	if k == nil {
		k = &kept{done: make(chan struct{}), at: p.now()}
		p.kept[src] = k
		go p.load(src, k, fetch) // it goes on when the one that asked first is gone: another may wait for it
	}
	k.used = p.now()
	p.mu.Unlock()
	select {
	case <-k.done:
		return k.b, k.kind, k.err
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
}

func (p *pictures) load(src string, k *kept, fetch fetch) {
	p.slots <- struct{}{}
	b, kind, err := fetch(context.Background(), src) // the fetcher has its own time limit
	<-p.slots
	if err != nil {
		b, err = nil, ErrPicture
	} else if c, _, no := image.DecodeConfig(bytes.NewReader(b)); no == nil && (tiny(c.Width) || tiny(c.Height)) {
		b, err = nil, ErrNoPicture
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	k.b, k.kind, k.err, k.at = b, kind, err, p.now()
	p.size += len(b)
	close(k.done)
	p.drop()
}

// drop forgets what is old, and what was used longest ago when there is too much. The lock is held.
func (p *pictures) drop() {
	for {
		var oldest string
		for src, k := range p.kept {
			select {
			case <-k.done:
			default:
				continue
			}
			keep := keepPicFor
			if k.err != nil {
				keep = keepFailFor
			}
			if p.now().Sub(k.at) >= keep {
				p.size -= len(k.b)
				delete(p.kept, src)
			} else if len(k.b) > 0 && (oldest == "" || k.used.Before(p.kept[oldest].used)) {
				oldest = src
			}
		}
		if p.size <= p.most || oldest == "" {
			return
		}
		p.size -= len(p.kept[oldest].b)
		delete(p.kept, oldest)
	}
}
