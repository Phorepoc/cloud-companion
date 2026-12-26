// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/store"
)

func TestAndroidTicket(t *testing.T) {
	for _, secret := range []string{"", "testsecret"} {
		t.Setenv("PHECLOUD_ANDROID_SECRET", secret)
		androidTicketWith(t, secret)
	}
	// the bridge (cmd/pheandroid) verifies this exact format; the vector below is checked there too
	if got := androidTicket("testsecret", "dev1", time.Unix(4102444800, 0)); got != "4102444800.dev1.4a679a441ad63770d91fec16a1c93348e41c7bcd854ddd57271aac26012c2ce1" {
		t.Fatalf("ticket format changed: %s", got)
	}
}

func androidTicketWith(t *testing.T, secret string) {
	st := store.OpenTest(t)
	a := newAuth(st)
	mux := newRouter(a)
	a.androidRoutes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mk := func(manage bool) *fakeDevice {
		id, key, err := st.NewDevice("d", listOf(manage))
		if err != nil {
			t.Fatal(err)
		}
		return &fakeDevice{id, key, srv}
	}
	laptop, phone := mk(true), mk(false)
	if code, _ := phone.call(t, "GET", "/phe/android/ticket", nil); code != 403 {
		t.Fatalf("a device without Android must be refused: %d", code)
	}
	code, r := laptop.call(t, "GET", "/phe/android/ticket", nil)
	if secret == "" {
		if code != 200 || r["configured"] != false {
			t.Fatalf("unconfigured: %d %v", code, r)
		}
		return
	}
	tk, _ := r["ticket"].(string)
	if code != 200 || r["configured"] != true || r["path"] != "/android/" || deviceTicketDev(secret, "android", tk, time.Now()) != laptop.id {
		t.Fatalf("ticket: %d %v", code, r)
	}
}
