// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/linkcheck"
)

func TestTheLinkCheckAPI(t *testing.T) {
	r := newAgentsRig(t)
	lists := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "evil.example\n") }))
	t.Cleanup(lists.Close)
	s := linkcheck.New(r.st, t.TempDir(), lists.URL, r.e.Log)
	mux := newRouter(r.a)
	linkcheckRoutes(mux, s)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	r.owner.srv = srv
	id, key, _ := r.st.NewDevice("nothing allowed", access.List{})
	d := &fakeDevice{id, key, srv}
	s.Renew(context.Background())

	code, j := d.call(t, "POST", "/phe/linkcheck/check", map[string]any{"site": "www.evil.example"})
	if l, _ := j["lists"].([]any); code != 200 || j["ready"] != true || len(l) != 2 {
		t.Errorf("%d %v", code, j)
	}
	if code, j := d.call(t, "GET", "/phe/linkcheck", nil); code != 200 || j["on"] != true {
		t.Errorf("%d %v", code, j)
	}
	if code, j := d.call(t, "PUT", "/phe/linkcheck", map[string]any{"on": false}); code != 403 || !s.On() {
		t.Errorf("%d %v", code, j)
	}
	if code, _ := r.owner.call(t, "PUT", "/phe/linkcheck", map[string]any{}); code != 400 || !s.On() {
		t.Errorf("%d", code)
	}
	if j := r.ok("PUT", "/phe/linkcheck", map[string]any{"on": false}); j["on"] != false {
		t.Errorf("%v", j)
	}
	if _, j := d.call(t, "POST", "/phe/linkcheck/check", map[string]any{"site": "evil.example"}); j["ready"] != false {
		t.Errorf("%v", j)
	}
}
