// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package news

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/feeds"
	"github.com/phorepoc/cloud-companion/internal/mailpics"
)

func TestNews(t *testing.T) {
	s := httptest.NewServer(New())
	defer s.Close()
	l := []feeds.Feed{{URL: s.URL + "/city.xml"}, {URL: s.URL + "/world.xml"}}
	r := feeds.New().All(t.Context(), l)
	if len(r.Posts) != 5 || len(r.Errors) != 0 || len(r.Posts[0].Pictures)+len(r.Posts[1].Pictures)+len(r.Posts[2].Pictures)+len(r.Posts[3].Pictures) != 3 {
		t.Errorf("%+v", r)
	}
	get := func(path string) string {
		res, err := http.Get(s.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	if typ := mailpics.Kind([]byte(get("/pics/tram.png"))); typ != "image/png" {
		t.Error(typ)
	}
	if a := get("/suite/asked"); !strings.Contains(a, "/pics/tram.png") || strings.Contains(a, "city.xml") {
		t.Error(a)
	}
}
