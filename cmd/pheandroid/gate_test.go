// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func mint(use, dev string, exp time.Time) string {
	e := strconv.FormatInt(exp.Unix(), 10) + "." + dev
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(use + "." + e))
	return e + "." + hex.EncodeToString(m.Sum(nil))
}

// A stream ends with its ticket unless the page renews it, and at once when phecloud says so; the tickets the device had until
// then open nothing any more, a new one does.
func TestAStreamEndsWithItsAccess(t *testing.T) {
	old := secret
	secret = "testsecret"
	defer func() { secret = old; clear(gate.cut) }()
	ended := func(c chan string) string {
		select {
		case s := <-c:
			return s
		case <-time.After(20 * time.Second):
			t.Fatal("the stream goes on")
			return ""
		}
	}
	look := func(dev string, exp time.Time) (*viewer, chan string) {
		c := make(chan string, 4)
		return admit(mint("android", dev, exp), func(s string) { c <- s }), c
	}
	now := time.Now()

	// not renewed, or with a ticket that is no good or another device's
	v, c := look("a", now.Add(time.Second))
	v.renew(mint("android", "b", now.Add(time.Hour)))
	v.renew(mint("androidcut", "a", now.Add(time.Hour)))
	v.renew("junk")
	if s := ended(c); s != ranOut {
		t.Errorf("ended with %q", s)
	}
	v.leave()

	// held while Android starts, past its ticket; then the page has a while to send the next one, and ends without
	was := renewWithin
	renewWithin = time.Second
	v, c = look("a", time.Now().Add(time.Second))
	v.hold()
	time.Sleep(2200 * time.Millisecond)
	if len(c) != 0 {
		t.Fatal("ended while Android started")
	}
	v.begin()
	if s := ended(c); s != ranOut {
		t.Errorf("ended with %q", s)
	}
	v.leave()
	renewWithin = was
	now = time.Now()

	// renewed, then cut off; another device's stream stays
	v, c = look("a", now.Add(2*time.Second))
	v.renew(mint("android", "a", now.Add(time.Hour)))
	other, oc := look("b", now.Add(time.Hour))
	time.Sleep(time.Until(now.Add(3500 * time.Millisecond)))
	if len(c) != 0 {
		t.Fatal("ended though it was renewed")
	}
	post := func(body string) int {
		w := httptest.NewRecorder()
		handleCut(w, httptest.NewRequest("POST", "/cut", strings.NewReader(body)))
		return w.Code
	}
	for _, bad := range []string{"", "junk", mint("android", "a", now.Add(time.Hour)), mint("androidcut", "a", now.Add(-time.Minute))} {
		if post(bad) != 403 {
			t.Errorf("an order that isn't phecloud's was taken: %q", bad)
		}
	}
	if post(mint("androidcut", "a", now.Add(2*time.Minute))) != 200 {
		t.Fatal("the order was refused")
	}
	ended(c)
	if len(oc) != 0 {
		t.Error("another device's stream ended")
	}
	v.leave()
	other.leave()
	if v, _ := look("a", now.Add(2*time.Minute)); v != nil {
		t.Error("a ticket from before opens the stream again")
	}
	if v, _ := look("a", now.Add(3*time.Minute)); v == nil {
		t.Error("a new ticket doesn't")
	} else {
		v.leave()
	}
}
