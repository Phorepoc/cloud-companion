// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/store"
	"github.com/phorepoc/cloud-companion/internal/tlsutil"
)

func TestPairCodeFromTheWebApp(t *testing.T) {
	st := store.OpenTest(t)
	dir := t.TempDir()
	t.Setenv("PHECLOUD_TLSDIR", dir)
	_, fp, err := tlsutil.LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := newAuth(st)
	mux := newRouter(a)
	a.pairRoutes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mk := func(manage bool) *fakeDevice {
		id, key, err := st.NewDevice("d", listOf(manage))
		if err != nil {
			t.Fatal(err)
		}
		return &fakeDevice{id, key, srv}
	}
	laptop, plain := mk(true), mk(false)

	// who may ask
	if code, _ := plain.call(t, "POST", "/phe/pair/code", map[string]any{"manage": false}); code != 403 {
		t.Fatalf("a device that can't manage must be refused: %d", code)
	}
	if code, _ := (&fakeDevice{id: "nobody", key: []byte("k"), srv: srv}).call(t, "POST", "/phe/pair/code", map[string]any{}); code != 403 {
		t.Fatalf("an unknown device must be refused: %d", code)
	}
	if code, _ := laptop.call(t, "GET", "/phe/pair/code", nil); code != 405 {
		t.Fatalf("only POST: %d", code)
	}
	resp, err := http.Post(srv.URL+"/phe/pair/code", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatalf("an unsigned request must be refused: %d", resp.StatusCode)
	}

	// a normal code: shape, expiry, fingerprint, and it works exactly once
	code, r := laptop.call(t, "POST", "/phe/pair/code", map[string]any{"manage": false})
	if code != 200 {
		t.Fatalf("asked: %d %v", code, r)
	}
	c, _ := r["code"].(string)
	exp, _ := r["expires"].(float64)
	if len(c) != 9 || c[4] != '-' || r["manage"] != false || r["ttl"].(float64) != 600 || r["fingerprint"] != fp {
		t.Fatalf("answer: %v (want fingerprint %s)", r, fp)
	}
	if d := time.Until(time.Unix(int64(exp), 0)); d < 9*time.Minute || d > 10*time.Minute+5*time.Second {
		t.Fatalf("expiry is %v away, want about 10 minutes", d)
	}
	id, _, l, err := st.Pair(c, "new phone")
	if err != nil || id == "" || !l.Same(access.Ordinary()) {
		t.Fatalf("pairing with the code: %v %+v", err, l)
	}
	if _, _, _, err := st.Pair(c, "again"); err == nil {
		t.Fatal("a pairing code must work only once")
	}

	// a code to manage makes a device that can; a second request makes a different code
	_, r2 := laptop.call(t, "POST", "/phe/pair/code", map[string]any{"manage": true})
	c2, _ := r2["code"].(string)
	if r2["manage"] != true || c2 == c {
		t.Fatalf("code to manage: %v", r2)
	}
	if _, _, l, err := st.Pair(c2, "second laptop"); err != nil || !l.Same(access.Everything()) {
		t.Fatalf("a code to manage: %v %+v", err, l)
	}

	// an app that doesn't know `manage` asks with `admin` and reads it in the answer; `manage` wins where both are sent
	for _, c := range []struct {
		body map[string]any
		want access.List
	}{
		{map[string]any{"admin": true}, access.Everything()}, {map[string]any{"admin": false}, access.Ordinary()},
		{map[string]any{"admin": true, "manage": false}, access.Ordinary()}, {map[string]any{"admin": false, "manage": true}, access.Everything()},
	} {
		_, r := laptop.call(t, "POST", "/phe/pair/code", c.body)
		code, _ := r["code"].(string)
		if _, _, l, err := st.Pair(code, "x"); err != nil || !l.Same(c.want) || r["admin"] != c.want.Manage || r["manage"] != c.want.Manage {
			t.Errorf("asked with %v: %v %+v %v", c.body, err, l, r)
		}
	}

	// a code carries the list it was made with, for the device it pairs
	_, r3 := laptop.call(t, "POST", "/phe/pair/code", map[string]any{"manage": false, "access": map[string]string{"files": "read", "music": "on", "mail": "off"}})
	c3, _ := r3["code"].(string)
	want := access.List{Kinds: map[access.Kind]access.Level{access.Files: access.Read, access.Music: access.On}}
	if _, _, l, err := st.Pair(c3, "tablet"); err != nil || !l.Same(want) {
		t.Fatalf("a code with a list: %v %+v (%v)", err, l, r3)
	}
	for _, bad := range []map[string]string{{"fles": "read"}, {"files": "on"}, {"music": "read"}, {"sms": "write"}} {
		if code, _ := laptop.call(t, "POST", "/phe/pair/code", map[string]any{"access": bad}); code != 400 {
			t.Errorf("a list with %v was taken: %d", bad, code)
		}
	}
}
