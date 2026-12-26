// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package mailpics puts the pictures of a mail message into its HTML, for the one time its reader asks for them.
//
// A picture in a message is a way for its sender to learn things, so the rules are narrow:
//
//   - Nothing is loaded until the reader asks, and then for that message only: the choice is not remembered.
//   - The reader's own device loads nothing. This server gets every picture and hands it over inside the message
//     (a data: address), so a sender never sees the device's address, browser, language, cookies or the time it looked.
//   - A remote picture is asked for with a bare request: no cookies, no referrer, no credentials, one fixed User-Agent.
//     An address with a user name or password in it is refused.
//   - Only http and https, on their own ports (80 and 443). The address a name resolves to is checked when the
//     connection is made, so a name that answers differently the second time gains nothing: this server's own
//     addresses, private and link-local networks, shared and reserved ranges are refused. So is every redirect that
//     leads to one; at most three redirects are followed. No proxy is used.
//   - A picture is at most 2 MB, a message's pictures 6 MB in all and 20 remote ones; a request has ten seconds.
//   - What comes back is looked at, never believed: it must be a PNG, JPEG, GIF or WebP by its own bytes. The type the
//     sender's server names is ignored. SVG is refused: it can carry scripts and loads of its own.
//   - A picture of the message itself (cid:) comes from the message, under the same size and type rules.
//   - Whatever cannot be had under these rules is left out; the reader is told how many were.
//
// The pictures of feed posts (internal/feeds) are fetched with the same Fetcher.
package mailpics

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	MaxPicture   = 2 << 20 // bytes of one picture
	MaxTotal     = 6 << 20 // bytes of a message's pictures
	MaxRemote    = 20      // remote pictures fetched for one message
	MaxRedirects = 3
	userAgent    = "Mozilla/5.0 (compatible; mail pictures)"
)

// Kind is the picture type b is by its own bytes: image/png, image/jpeg, image/gif or image/webp; "" for anything else.
func Kind(b []byte) string {
	switch t := http.DetectContentType(b); t {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return t
	}
	return ""
}

var refusedNets = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"64:ff9b::/96", "64:ff9b:1::/48", "2001:db8::/32", "2002::/16", "2001::/32", "100::/64",
	} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// Refused tells whether ip is an address no picture is fetched from: this machine, a private or link-local network, or
// a range that is shared, reserved or a way into one of those (NAT64, 6to4, Teredo).
func Refused(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() {
		return true
	}
	for _, n := range refusedNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// checkURL refuses an address before anything is sent to it.
func checkURL(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("not a web address")
	}
	if u.User != nil {
		return errors.New("an address with a user name is refused")
	}
	if u.Hostname() == "" {
		return errors.New("no host")
	}
	if p := u.Port(); p != "" && !(u.Scheme == "http" && p == "80") && !(u.Scheme == "https" && p == "443") {
		return errors.New("only the web's own ports")
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && Refused(ip) {
		return errors.New("a private address is refused")
	}
	return nil
}

// Fetcher gets remote pictures under the package's rules.
type Fetcher struct {
	c *http.Client
	// Agent is the User-Agent it asks with
	Agent string
	// allowed decides at connect time; the tests swap it to reach their own local servers and nothing else
	allowed func(netip.AddrPort) bool
	// check decides before a request and at each redirect; swapped with allowed
	check func(*url.URL) error
}

func NewFetcher() *Fetcher {
	f := &Fetcher{check: checkURL, Agent: userAgent}
	f.allowed = func(ap netip.AddrPort) bool { return !Refused(ap.Addr()) && (ap.Port() == 80 || ap.Port() == 443) }
	d := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !f.allowed(ap) {
			return fmt.Errorf("pictures: %s is refused", address)
		}
		return nil
	}}
	f.c = &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			Proxy: nil, DialContext: d.DialContext, DisableKeepAlives: true, TLSHandshakeTimeout: 5 * time.Second,
			ResponseHeaderTimeout: 8 * time.Second, MaxResponseHeaderBytes: 64 << 10,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > MaxRedirects {
				return errors.New("too many redirects")
			}
			req.Header.Del("Referer") // the client adds one on a redirect: where the picture was asked for first is nobody's business
			return f.check(req.URL)
		},
	}
	return f
}

// Get returns the picture at raw and its type, or why it is refused.
func (f *Fetcher) Get(ctx context.Context, raw string) ([]byte, string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, "", err
	}
	if err := f.check(u); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", f.Agent)
	req.Header.Set("Accept", "image/png,image/jpeg,image/gif,image/webp")
	res, err := f.c.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, "", fmt.Errorf("HTTP %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, MaxPicture+1))
	if err != nil {
		return nil, "", err
	}
	return vet(b)
}

// vet applies the size and type rules to a picture's bytes.
func vet(b []byte) ([]byte, string, error) {
	if len(b) > MaxPicture {
		return nil, "", errors.New("the picture is too large")
	}
	k := Kind(b)
	if k == "" {
		return nil, "", errors.New("not a picture")
	}
	return b, k, nil
}

// Result is a message's HTML with its pictures in it, and how many are there and how many were left out.
type Result struct {
	HTML        string
	Shown, Left int
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func images(n *html.Node, each func(*html.Node)) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode && c.DataAtom == atom.Img {
			each(c)
		} else {
			images(c, each)
		}
		c = next
	}
}

// source says what an img's address is: "cid", "data", "remote" or "" (nothing that is ever shown).
func source(src string) string {
	s := strings.ToLower(strings.TrimSpace(src))
	switch {
	case strings.HasPrefix(s, "cid:"):
		return "cid"
	case strings.HasPrefix(s, "data:"):
		return "data"
	case strings.HasPrefix(s, "http://"), strings.HasPrefix(s, "https://"):
		return "remote"
	}
	return ""
}

// Count is how many pictures a message's HTML asks for: what Inline would try.
func Count(doc string) int {
	root, err := html.Parse(strings.NewReader(doc))
	if err != nil {
		return 0
	}
	n := 0
	images(root, func(i *html.Node) {
		if source(attr(i, "src")) != "" {
			n++
		}
	})
	return n
}

// Cids lists the pictures of the message itself that its HTML shows (cid: addresses, without the scheme).
func Cids(doc string) map[string]bool {
	out := map[string]bool{}
	root, err := html.Parse(strings.NewReader(doc))
	if err != nil {
		return out
	}
	images(root, func(i *html.Node) {
		if src := strings.TrimSpace(attr(i, "src")); source(src) == "cid" {
			out[strings.Trim(src[4:], "<>")] = true
		}
	})
	return out
}

func digits(s string) bool {
	if s == "" || len(s) > 5 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Inline returns doc with every picture that the rules allow as a data: address, and every other img taken out.
// embedded gives a picture of the message itself by its content id; f gets the remote ones (nil: none are fetched).
// The result is not yet safe to show: it goes through the sanitiser next (safehtml.SanitizePictures).
func Inline(ctx context.Context, doc string, embedded func(cid string) ([]byte, error), f *Fetcher) Result {
	root, err := html.Parse(strings.NewReader(doc))
	if err != nil {
		return Result{HTML: doc}
	}
	var res Result
	total, remote := 0, 0
	seen := map[string]string{} // an address -> its data: form ("" when refused), so one picture is fetched once
	images(root, func(i *html.Node) {
		src := strings.TrimSpace(attr(i, "src"))
		kind := source(src)
		if kind == "" {
			i.Parent.RemoveChild(i)
			return
		}
		data, known := seen[src]
		if !known {
			var b []byte
			var err error
			switch kind {
			case "cid":
				if embedded == nil {
					err = errors.New("no such part")
				} else {
					b, err = embedded(strings.Trim(src[4:], "<>"))
				}
			case "data":
				head, body, ok := strings.Cut(src[5:], ",")
				if !ok || !strings.HasSuffix(strings.ToLower(head), ";base64") || len(body) > MaxPicture*2 {
					err = errors.New("not a picture")
				} else {
					b, err = base64.StdEncoding.DecodeString(strings.Join(strings.Fields(body), ""))
				}
			case "remote":
				if remote++; f == nil || remote > MaxRemote {
					err = errors.New("not fetched")
				} else {
					b, _, err = f.Get(ctx, src)
				}
			}
			var k string
			if err == nil {
				b, k, err = vet(b)
			}
			if err == nil && total+len(b) > MaxTotal {
				err = errors.New("too many pictures")
			}
			if err == nil {
				total += len(b)
				data = "data:" + k + ";base64," + base64.StdEncoding.EncodeToString(b)
			}
			seen[src] = data
		}
		if data == "" {
			res.Left++
			i.Parent.RemoveChild(i)
			return
		}
		res.Shown++
		keep := []html.Attribute{{Key: "src", Val: data}}
		for _, a := range i.Attr {
			if a.Key == "alt" || ((a.Key == "width" || a.Key == "height") && digits(a.Val)) {
				keep = append(keep, a)
			}
		}
		i.Attr = keep
	})
	var out bytes.Buffer
	if err := html.Render(&out, root); err != nil {
		return Result{HTML: doc, Left: res.Shown + res.Left}
	}
	res.HTML = out.String()
	return res
}
