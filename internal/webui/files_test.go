// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/store"
)

func TestFilesAPI(t *testing.T) {
	st := store.OpenTest(t)
	mux := newRouter(newAuth(st))
	newFilesAPI(newAuth(st), st, t.TempDir()).routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mk := func() *fakeDevice {
		id, key, err := st.NewDevice("d", withDevices())
		if err != nil {
			t.Fatal(err)
		}
		return &fakeDevice{id, key, srv}
	}
	pc, phone := mk(), mk()
	if code, _ := (&fakeDevice{"nobody", []byte("x"), srv}).call(t, "GET", "/phe/files", nil); code != 403 {
		t.Fatal("unpaired")
	}
	// upload two files into Music/A/B
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, n := range []string{"01 One.mp3", "notes.txt"} {
		w, _ := mw.CreateFormFile("file", n)
		w.Write([]byte("0123456789"))
	}
	mw.Close()
	req, _ := http.NewRequest("POST", srv.URL+"/phe/files/upload?path=Music/A/B", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	ts := fmt.Sprint(time.Now().Unix())
	m := hmac.New(sha256.New, pc.key)
	m.Write([]byte(pc.id + "." + ts + ".POST /phe/files/upload"))
	req.Header.Set("X-Phe-Auth", pc.id+"."+ts+"."+hex.EncodeToString(m.Sum(nil)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("upload: %v %v", err, resp.Status)
	}
	if code, j := phone.call(t, "GET", "/phe/files?path=Music/A/B", nil); code != 200 || len(j["entries"].([]any)) != 2 {
		t.Fatalf("list from another device: %d %v", code, j)
	}
	if code, _ := phone.call(t, "GET", "/phe/files?path=../../etc", nil); code != 400 {
		t.Fatal("out of the root")
	}
	// an upload cut short after its first file is not a success, and says what arrived
	var cut bytes.Buffer
	cmw := multipart.NewWriter(&cut)
	w1, _ := cmw.CreateFormFile("file", "first.txt")
	w1.Write([]byte("whole"))
	w2, _ := cmw.CreateFormFile("file", "second.txt")
	w2.Write([]byte("half"))
	req, _ = http.NewRequest("POST", srv.URL+"/phe/files/upload?path=Cut", bytes.NewReader(cut.Bytes())) // no closing boundary
	req.Header.Set("Content-Type", cmw.FormDataContentType())
	ts = fmt.Sprint(time.Now().Unix())
	m = hmac.New(sha256.New, pc.key)
	m.Write([]byte(pc.id + "." + ts + ".POST /phe/files/upload"))
	req.Header.Set("X-Phe-Auth", pc.id+"."+ts+"."+hex.EncodeToString(m.Sum(nil)))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var cj map[string]any
	json.NewDecoder(resp.Body).Decode(&cj)
	resp.Body.Close()
	if msg, _ := cj["error"].(string); resp.StatusCode != 400 || !strings.Contains(msg, "first.txt") || strings.Contains(msg, "second.txt") {
		t.Errorf("a cut-short upload: %d %v", resp.StatusCode, cj)
	}
	// stream with a ticket, with a Range
	_, j := pc.call(t, "POST", "/phe/files/ticket", map[string]any{"path": "Music/A/B/01 One.mp3"})
	rq, _ := http.NewRequest("GET", srv.URL+j["url"].(string), nil)
	rq.Header.Set("Range", "bytes=2-4")
	r2, _ := http.DefaultClient.Do(rq)
	b, _ := io.ReadAll(r2.Body)
	if r2.StatusCode != 206 || string(b) != "234" || r2.Header.Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("range: %d %q %s", r2.StatusCode, b, r2.Header.Get("Content-Type"))
	}
	if r3, _ := http.Get(srv.URL + "/phe/files/raw?t=bad"); r3.StatusCode != 403 {
		t.Error("bad ticket")
	}
	// share publicly, then stop sharing
	_, j = pc.call(t, "POST", "/phe/files/share", map[string]any{"path": "Music/A/B/notes.txt", "days": 7})
	u := j["url"].(string)
	r4, _ := http.Get(srv.URL + u)
	b, _ = io.ReadAll(r4.Body)
	if r4.StatusCode != 200 || string(b) != "0123456789" || r4.Header.Get("Content-Disposition") == "" {
		t.Fatalf("public link: %d %q", r4.StatusCode, b)
	}
	if code, j := phone.call(t, "GET", "/phe/files/shares", nil); code != 200 || len(j["shares"].([]any)) != 1 {
		t.Fatal("shares list")
	}
	pc.call(t, "POST", "/phe/files/unshare", map[string]any{"token": u[3:]})
	if r5, _ := http.Get(srv.URL + u); r5.StatusCode != 404 {
		t.Error("an unshared link stops working")
	}
	// music and play-on
	if code, j := phone.call(t, "GET", "/phe/music", nil); code != 200 || len(j["tracks"].([]any)) != 1 || j["tracks"].([]any)[0].(map[string]any)["artist"] != "A" {
		t.Fatalf("music: %v", j)
	}
	if code, _ := pc.call(t, "POST", "/phe/music/cast", map[string]any{"device": phone.id, "paths": []string{"nope.mp3"}, "index": 0}); code != 422 {
		t.Error("a missing song")
	}
	if code, _ := pc.call(t, "POST", "/phe/music/cast", map[string]any{"device": phone.id, "paths": []string{"Music/A/B/01 One.mp3"}, "index": 0}); code != 200 {
		t.Fatal("cast")
	}
	if _, j := phone.call(t, "GET", "/phe/music/remote", nil); j["cast"] == nil {
		t.Fatal("the phone picks it up")
	}
	if _, j := phone.call(t, "GET", "/phe/music/remote", nil); j["cast"] != nil {
		t.Error("only once")
	}
	if code, _ := pc.call(t, "POST", "/phe/files/delete", map[string]any{"path": "Music"}); code != 200 {
		t.Fatal("delete")
	}
}

type fakeLive struct {
	online map[string]bool
	sent   []string
}

func (f *fakeLive) Online(dev, cap string) bool { return cap == "media.play" && f.online[dev] }
func (f *fakeLive) Publish(dev, topic, kind string, data map[string]any) {
	b, _ := json.Marshal(data)
	f.sent = append(f.sent, dev+" "+topic+"/"+kind+" "+string(b))
}

// Music sent to a device that is connected and allows media.play reaches it at once, and can be paused or skipped from
// here; a device that is not connected picks it up later, and cannot be controlled.
func TestMusicLiveCastAndControl(t *testing.T) {
	st := store.OpenTest(t)
	mux := newRouter(newAuth(st))
	fa := newFilesAPI(newAuth(st), st, t.TempDir())
	live := &fakeLive{online: map[string]bool{}}
	fa.live = live
	fa.routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mk := func() *fakeDevice {
		id, key, err := st.NewDevice("d", withDevices())
		if err != nil {
			t.Fatal(err)
		}
		return &fakeDevice{id, key, srv}
	}
	web, phone, away := mk(), mk(), mk()
	if _, err := fa.fs.Save("Music", "a.mp3", strings.NewReader("x")); err != nil {
		t.Fatal(err)
	}
	live.online[phone.id] = true
	code, j := web.call(t, "POST", "/phe/music/cast", map[string]any{"device": phone.id, "paths": []string{"Music/a.mp3"}, "index": 0})
	if code != 200 || j["live"] != true || len(live.sent) != 1 || live.sent[0] != phone.id+` media.play/play {"from":"`+web.id+`","index":0,"name":"d","paths":["Music/a.mp3"]}` {
		t.Fatalf("live cast: %d %v %v", code, j, live.sent)
	}
	if _, j := phone.call(t, "GET", "/phe/music/remote", nil); j["cast"] != nil {
		t.Fatal("a live cast is not queued as well")
	}
	if code, _ := web.call(t, "POST", "/phe/music/control", map[string]any{"device": phone.id, "op": "pause"}); code != 200 ||
		live.sent[1] != phone.id+` media.play/control {"from":"`+web.id+`","op":"pause"}` {
		t.Fatalf("control: %d %v", code, live.sent)
	}
	if code, _ := web.call(t, "POST", "/phe/music/control", map[string]any{"device": phone.id, "op": "format"}); code != 400 {
		t.Fatal("an unknown op")
	}
	if code, _ := web.call(t, "POST", "/phe/music/control", map[string]any{"device": away.id, "op": "pause"}); code != 409 {
		t.Fatal("a device not connected cannot be controlled")
	}
	if code, j := web.call(t, "POST", "/phe/music/cast", map[string]any{"device": away.id, "paths": []string{"Music/a.mp3"}, "index": 0}); code != 200 || j["live"] == true {
		t.Fatalf("queued cast: %d %v", code, j)
	}
	// with the name of the device that sent it, for the one that plays it to say
	if _, j := away.call(t, "GET", "/phe/music/remote", nil); j["cast"] == nil || j["cast"].(map[string]any)["from"] != web.id || j["cast"].(map[string]any)["name"] != "d" {
		t.Fatalf("the device not connected picks it up later: %v", j)
	}
	if len(live.sent) != 2 {
		t.Fatalf("nothing more pushed: %v", live.sent)
	}
}
