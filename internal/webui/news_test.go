// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/feeds"
	"github.com/phorepoc/cloud-companion/internal/news"
)

func TestTheSummaryAPI(t *testing.T) {
	r := newAgentsRig(t)
	r.ask = func(w http.ResponseWriter, body string) bool {
		if strings.Contains(body, "news stories") {
			io.WriteString(w, `data: {"choices":[{"delta":{"content":"- The tram runs to the harbour now [2]"},"finish_reason":"stop"}]}`+"\n\n")
			return true
		}
		return false
	}
	var ps []feeds.Post
	for i := range 3 {
		ps = append(ps, feeds.Post{ID: fmt.Sprint("p", i+1), Feed: "City", FeedURL: "https://c.test", Title: fmt.Sprint("Story ", i+1), Summary: strings.Repeat("Many words. ", 20)})
	}
	done := make(chan struct{}, 9)
	n := news.New(r.st, r.e, func(context.Context) []feeds.Post { return ps }, func() { done <- struct{}{} }, r.e.Log)
	mux := newRouter(r.a)
	r.api.gone = n.AgentGone
	r.api.routes(mux)
	(&newsAPI{st: r.st, n: n}).routes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	r.owner.srv = srv
	mk := func(l access.List) *fakeDevice {
		id, key, _ := r.st.NewDevice("d", l)
		return &fakeDevice{id, key, srv}
	}
	changes, reads := mk(may(false, "feeds", "change", "ai", "on")), mk(may(false, "feeds", "read", "ai", "on"))
	a := r.ok("POST", "/phe/agents", map[string]any{"name": "Ada", "model": "local/small"})

	if j := r.ok("GET", "/phe/feeds/summary", nil); fmt.Sprint(j) != "map[agent: busy:false hour:<nil> summary:<nil> zone:]" {
		t.Errorf("%v", j)
	}
	if code, j := changes.call(t, "POST", "/phe/feeds/summary/make", nil); code != 400 || j["error"] != news.ErrNone.Error() {
		t.Errorf("%d %v", code, j)
	}
	choice := map[string]any{"agent": a["id"], "hour": 7, "zone": "Europe/Berlin"}
	for what, c := range map[string]struct {
		d            *fakeDevice
		method, path string
		body         any
	}{"choose": {reads, "PUT", "", choice}, "make": {reads, "POST", "/make", nil}, "stop": {reads, "POST", "/stop", nil},
		"choose without ai":   {mk(may(true, "feeds", "change")), "PUT", "", choice},
		"read without ai":     {mk(may(true, "feeds", "change")), "GET", "", nil},
		"read without feeds":  {mk(may(true, "ai", "on")), "GET", "", nil},
		"choose with an hour": {changes, "PUT", "", nil}} {
		code, j := c.d.call(t, c.method, "/phe/feeds/summary"+c.path, c.body)
		if c.d == changes { // no body
			if code != 400 {
				t.Errorf("%s: %d %v", what, code, j)
			}
		} else if code != 403 || j["code"] != access.Code {
			t.Errorf("%s: %d %v", what, code, j)
		}
	}
	if code, j := changes.call(t, "PUT", "/phe/feeds/summary", choice); code != 200 || j["agent"] != a["id"] || j["hour"] != 7.0 || j["zone"] != "Europe/Berlin" {
		t.Fatalf("%d %v", code, j)
	}
	<-done
	if code, j := changes.call(t, "POST", "/phe/feeds/summary/make", nil); code != 200 || j["busy"] != true {
		t.Fatalf("%d %v", code, j)
	}
	for range 3 { // it begins, the agent has it, it is there
		<-done
	}
	_, j := reads.call(t, "GET", "/phe/feeds/summary", nil)
	b, _ := json.Marshal(j["summary"].(map[string]any)["points"])
	if string(b) != `[{"stories":[{"id":"p2","source":"City","title":"Story 2"}],"text":"The tram runs to the harbour now"}]` || j["busy"] != false || j["error"] != nil {
		t.Errorf("%s %v", b, j)
	}
	if code, _ := changes.call(t, "POST", "/phe/feeds/summary/sing", nil); code != 404 {
		t.Errorf("%d", code)
	}
	r.ok("DELETE", "/phe/agents/"+a["id"].(string), nil)
	if j := r.ok("GET", "/phe/feeds/summary", nil); j["agent"] != "" || j["summary"] != nil {
		t.Errorf("its agent is gone: %v", j)
	}
}
