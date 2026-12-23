// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package safehtml makes HTML from outside (mail bodies, feed posts) safe to show in the web app.
package safehtml

import (
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
)

// policy: formatting and structure only. No images, no styles, no scripts, no forms, no frames, no remote loads of any kind;
// links stay as links (nothing is fetched until the person follows one) and open in a new context without a referrer.
var policy = func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "div", "span", "b", "i", "u", "strong", "em", "ul", "ol", "li", "blockquote", "pre", "code", "hr",
		"h1", "h2", "h3", "h4", "h5", "h6", "table", "thead", "tbody", "tr", "td", "th", "sub", "sup", "small", "s")
	p.AllowAttrs("href").OnElements("a")
	p.AllowURLSchemes("http", "https", "mailto")
	p.RequireNoFollowOnLinks(true)
	p.RequireNoReferrerOnLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	return p
}()

// picturePolicy is policy plus pictures that are already in the text itself: an img whose address is a data: PNG, JPEG, GIF or
// WebP, and nothing else. An img with any other address (http, https, cid, a relative path) is dropped, so this never makes a
// reader load anything: the pictures were put in by the server under internal/mailpics' rules.
var picturePolicy = func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "div", "span", "b", "i", "u", "strong", "em", "ul", "ol", "li", "blockquote", "pre", "code", "hr",
		"h1", "h2", "h3", "h4", "h5", "h6", "table", "thead", "tbody", "tr", "td", "th", "sub", "sup", "small", "s")
	p.AllowAttrs("href").OnElements("a")
	p.AllowURLSchemes("http", "https", "mailto")
	p.RequireNoFollowOnLinks(true)
	p.RequireNoReferrerOnLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	p.AllowAttrs("src").Matching(dataPicture).OnElements("img")
	p.AllowAttrs("alt").OnElements("img")
	p.AllowAttrs("width", "height").Matching(bluemonday.Integer).OnElements("img")
	p.AllowDataURIImages()
	return p
}()

var dataPicture = regexp.MustCompile(`^data:image/(png|jpeg|gif|webp);base64,[A-Za-z0-9+/]+=*$`)

// SanitizePictures returns a safe fragment of s that keeps the pictures carried in s itself (data: addresses).
func SanitizePictures(s string) string { return strings.TrimSpace(picturePolicy.Sanitize(s)) }

// Sanitize returns a safe fragment of s.
func Sanitize(s string) string { return strings.TrimSpace(policy.Sanitize(s)) }
