// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestTicketAndMessages(t *testing.T) {
	secret = "testsecret"
	// the same vector as internal/webui/android_test.go (the minting side), expiry in 2100
	const good = "4102444800.dev1.4a679a441ad63770d91fec16a1c93348e41c7bcd854ddd57271aac26012c2ce1"
	if dev, exp, ok := ticketOK("android", good); !ok || dev != "dev1" || exp.Unix() != 4102444800 {
		t.Fatal("a ticket minted by phecloud must verify")
	}
	for _, bad := range []string{"", "4102444800", "4102444800.dev1", "4102444800.dev1.00", "4102444800.dev2.4a679a441ad63770d91fec16a1c93348e41c7bcd854ddd57271aac26012c2ce1", "1.dev1.4a679a441ad63770d91fec16a1c93348e41c7bcd854ddd57271aac26012c2ce1", "4102444801.dev1.4a679a441ad63770d91fec16a1c93348e41c7bcd854ddd57271aac26012c2ce1", "4102444800..4a679a441ad63770d91fec16a1c93348e41c7bcd854ddd57271aac26012c2ce1"} {
		if _, _, ok := ticketOK("android", bad); ok {
			t.Fatalf("ticket %q must not verify", bad)
		}
	}
	if _, _, ok := ticketOK("androidcut", good); ok {
		t.Fatal("a ticket for the stream is not an order to end one")
	}
	secret = ""
	if _, _, ok := ticketOK("android", good); ok {
		t.Fatal("without a secret nothing verifies")
	}
	// scrcpy control messages, byte layouts from scrcpy's own serialization tests
	m := touchMsg(0, 100.0/1079, 200.0/1919, 1080, 1920)
	if len(m) != 32 || m[0] != 2 || m[1] != 0 || binary.BigEndian.Uint32(m[10:]) != 100 || binary.BigEndian.Uint32(m[14:]) != 200 ||
		binary.BigEndian.Uint16(m[18:]) != 1080 || binary.BigEndian.Uint16(m[20:]) != 1920 || binary.BigEndian.Uint16(m[22:]) != 0xffff || binary.BigEndian.Uint32(m[24:]) != 1 {
		t.Fatalf("touch down: %x", m)
	}
	if u := touchMsg(1, 0, 0, 10, 10); binary.BigEndian.Uint16(u[22:]) != 0 {
		t.Fatalf("touch up has no pressure: %x", u)
	}
	k := keyMsg(1, 66, 0)
	if len(k) != 14 || k[0] != 0 || k[1] != 1 || binary.BigEndian.Uint32(k[2:]) != 66 {
		t.Fatalf("key: %x", k)
	}
	if c := codecString([]byte{0, 0, 0, 1, 0x67, 0x42, 0xc0, 0x29, 0x8d}); c != "avc1.42c029" {
		t.Fatalf("codec string %q", c)
	}
}

func TestScrollClipboardMessages(t *testing.T) {
	// scrcpy's own test vector: position (260,1026) on 1080x1920, hscroll 16, vscroll -16, buttons 1 (here buttons stay 0)
	m := scrollMsg(260.0/1079, 1026.0/1919, 16, -16, 1080, 1920)
	want := []byte{3, 0, 0, 1, 4, 0, 0, 4, 2, 4, 0x38, 7, 0x80, 0x7f, 0xff, 0x80, 0, 0, 0, 0, 0}
	if len(m) != len(want) {
		t.Fatalf("scroll length %d", len(m))
	}
	for i := range want {
		if m[i] != want[i] {
			t.Fatalf("scroll byte %d: got %x want %x\n%x", i, m[i], want[i], m)
		}
	}
	c := clipSetMsg("hello, world!", true)
	if len(c) != 27 || c[0] != 9 || c[9] != 1 || binary.BigEndian.Uint32(c[10:]) != 13 || string(c[14:]) != "hello, world!" {
		t.Fatalf("set clipboard: %x", c)
	}
	if fixed16(0) != 0 || fixed16(-1) >= 0 || fixed16(100) != 0x7fff || fixed16(-100) != -0x8000 {
		t.Fatal("fixed16")
	}
}

// The bridge serves the stream module compiled from web/src/android/stream.ts (npm run emit; npm run check fails when it is out
// of date): plain JavaScript a browser runs as it is.
func TestStreamModule(t *testing.T) {
	js := string(streamJS)
	if !strings.Contains(js, "export class AndroidStream") || !strings.Contains(js, "compiled from this file") {
		t.Fatal("cmd/pheandroid/stream.js is not the compiled stream module: run npm run emit in web/")
	}
	for _, ts := range []string{"interface StreamOptions", ": HTMLCanvasElement", "declare global"} {
		if strings.Contains(js, ts) {
			t.Fatalf("TypeScript left in the compiled module: %q", ts)
		}
	}
}

func TestDisplayForAndIME(t *testing.T) {
	cases := []struct {
		vw, vh float64
		kind   string
		w, h   int
		dpi    int
	}{
		{390, 844, "phone", 720, 1552, 320}, // an iPhone-shaped window: 2.16
		{360, 640, "phone", 720, 1280, 320},
		{640, 360, "phone", 1280, 720, 320},   // a phone held sideways
		{1280, 800, "large", 1600, 1008, 213}, // 1.6
		{1920, 1080, "large", 1600, 896, 213}, // 1.78
		{2560, 1080, "large", 1600, 672, 213}, // ultrawide: the window's own shape
		{900, 900, "large", 1600, 1600, 213},  // a square window gets a square display
		{800, 1000, "large", 1280, 1600, 213}, // a tablet upright: 1.25
	}
	for _, c := range cases {
		w, h, d := displayFor(c.vw, c.vh, c.kind)
		if w != c.w || h != c.h || d != c.dpi {
			t.Errorf("%v %s: got %dx%d@%d, want %dx%d@%d", [2]float64{c.vw, c.vh}, c.kind, w, h, d, c.w, c.h, c.dpi)
		}
	}
	// the real `dumpsys input_method` lines (Android 13, Redroid): a focused text field with 5 characters selected, then one with the caret only, then no editor
	edit := `  mServedInputConnection=RemoteInputConnectionImpl{connection=com.android.internal.inputmethod.EditableInputConnection@1846c94 finished=false}
  mCursorSelStart=0 mCursorSelEnd=5 mCursorCandStart=-1 mCursorCandEnd=-1
`
	if e, s := parseIME(edit); !e || !s {
		t.Fatalf("selection: %v %v", e, s)
	}
	if e, s := parseIME(strings.Replace(edit, "mCursorSelEnd=5", "mCursorSelEnd=0", 1)); !e || s {
		t.Fatalf("caret only: %v %v", e, s)
	}
	if e, s := parseIME(`  mFallbackInputConnection=RemoteInputConnectionImpl{connection=android.view.inputmethod.BaseInputConnection@6ca20}
  mCursorSelStart=0 mCursorSelEnd=5
`); e || s {
		t.Fatalf("no editor: %v %v", e, s)
	}
}

// The page loads the Etesian styles from the bridge itself (./page.css): the page links it, and the bridge always has a
// stylesheet to serve (the generated one in an image, the fallback in a plain checkout).
func TestPageStyles(t *testing.T) {
	if !strings.Contains(string(page), `href="./page.css"`) {
		t.Fatal("index.html does not link ./page.css")
	}
	if len(pageCSS()) == 0 {
		t.Fatal("no stylesheet to serve at /page.css")
	}
}

func TestParkNowWaitsForAFreshStart(t *testing.T) {
	now := time.Date(2026, 12, 20, 1, 46, 0, 0, time.UTC)
	run := func(ago time.Duration) ctState { return ctState{Running: true, StartedAt: now.Add(-ago)} }
	if parkNow(run(5*time.Second), now, 0) {
		t.Error("a container compose started seconds ago was parked")
	}
	if !parkNow(run(parkAfter+time.Second), now, 0) {
		t.Error("a container running parkAfter without a viewer was not parked")
	}
	if parkNow(run(time.Hour), now, 1) {
		t.Error("a container with a viewer was parked")
	}
	if parkNow(ctState{Running: true, Paused: true, StartedAt: now.Add(-time.Hour)}, now, 0) {
		t.Error("a paused container was parked again")
	}
	var st struct{ State ctState }
	if err := json.Unmarshal([]byte(`{"State":{"Running":true,"Paused":false,"StartedAt":"2026-12-20T01:45:55.123456789Z"}}`), &st); err != nil || st.State.StartedAt.IsZero() {
		t.Fatalf("Docker's StartedAt not read: %v %+v", err, st)
	}
}
