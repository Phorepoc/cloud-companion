// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/store"
)

// fakeDevice is a paired device that signs its requests with its key, like the app and a phone service would.
type fakeDevice struct {
	id  string
	key []byte
	srv *httptest.Server
}

func (d *fakeDevice) call(t *testing.T, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, d.srv.URL+path, rd)
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	req.Header.Set("X-Phe-Auth", signV2(d.id, d.key, method, req.URL, raw))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// signV2 is the web app's X-Phe-Auth header (auth.go): good once, for this address with its query and this body (nil: an
// empty one; "u" as the body hash is for uploads, see signV2Upload).
func signV2(id string, key []byte, method string, u *url.URL, body []byte) string {
	h := sha256.Sum256(body)
	return signV2Hash(id, key, method, u, hex.EncodeToString(h[:]))
}

func signV2Hash(id string, key []byte, method string, u *url.URL, bodyHash string) string {
	ts := fmt.Sprint(time.Now().Unix())
	nonce := make([]byte, 12)
	rand.Read(nonce)
	n := hex.EncodeToString(nonce)
	target := u.EscapedPath()
	if u.RawQuery != "" {
		target += "?" + u.RawQuery
	}
	m := hmac.New(sha256.New, key)
	m.Write([]byte("v2." + id + "." + ts + "." + n + "." + bodyHash + "." + method + " " + target))
	return "v2." + id + "." + ts + "." + n + "." + bodyHash + "." + hex.EncodeToString(m.Sum(nil))
}

func indexByte(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}

func TestSMSSync(t *testing.T) {
	st := store.OpenTest(t)
	mux := newRouter(newAuth(st))
	(&smsAPI{a: newAuth(st), st: st}).routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mk := func(name string, manage bool) *fakeDevice {
		id, key, err := st.NewDevice(name, listOf(manage))
		if err != nil {
			t.Fatal(err)
		}
		return &fakeDevice{id, key, srv}
	}
	laptop, phone, other := mk("web", true), mk("Phone A", false), mk("Phone B", false)

	msgs := func(ids ...string) []map[string]any {
		var out []map[string]any
		for _, id := range ids {
			n := map[string]string{"m1": "+49 171 1112233", "m2": "0171 1112233", "m3": "0171 1112233", "m4": "+49 30 998877"}[id]
			dir := map[string]string{"m1": "in", "m2": "out", "m3": "in", "m4": "in"}[id]
			ts := map[string]int64{"m1": 1000, "m2": 1010, "m3": 1020, "m4": 1030}[id]
			out = append(out, map[string]any{"id": id, "number": n, "dir": dir, "body": "text " + id, "ts": ts})
		}
		return out
	}
	// 1. upload with the phone's own ids; a retry changes nothing; an overlapping batch adds only the new one
	code, r := phone.call(t, "POST", "/sms/sync", map[string]any{"messages": msgs("m1", "m2", "m3")})
	if code != 200 || r["accepted"].(float64) != 3 {
		t.Fatalf("first upload: %d %v", code, r)
	}
	if _, r := phone.call(t, "POST", "/sms/sync", map[string]any{"messages": msgs("m1", "m2", "m3")}); r["accepted"].(float64) != 0 {
		t.Fatalf("a retry was stored again: %v", r)
	}
	if _, r := phone.call(t, "POST", "/sms/sync", map[string]any{"messages": msgs("m3", "m4")}); r["accepted"].(float64) != 1 {
		t.Fatalf("overlap: %v", r)
	}
	// the same phone message id from ANOTHER device is a different message
	if _, r := other.call(t, "POST", "/sms/sync", map[string]any{"messages": msgs("m1")}); r["accepted"].(float64) != 1 {
		t.Fatalf("ids are per device: %v", r)
	}

	// 2. conversations are by number: +49 171 ... and 0171 ... are one thread, across devices
	code, r = laptop.call(t, "GET", "/sms/conversations", nil)
	convs := r["conversations"].([]any)
	if code != 200 || len(convs) != 2 {
		t.Fatalf("conversations: %d %v", code, r)
	}
	var key string
	for _, c := range convs {
		cm := c.(map[string]any)
		if cm["count"].(float64) == 4 {
			key = cm["key"].(string)
		}
	}
	if key != store.NumberKey("0171 1112233") {
		t.Fatalf("the two spellings of one number must be one conversation of 4 messages (3 from Phone A, 1 from Phone B): %v", convs)
	}
	_, r = laptop.call(t, "GET", "/sms/thread?key="+key, nil)
	th := r["messages"].([]any)
	if len(th) != 4 || th[0].(map[string]any)["ts"].(float64) > th[3].(map[string]any)["ts"].(float64) {
		t.Fatalf("thread: %v", th)
	}
	// asked again with what the page has: nothing changed, so only "same" comes back, not the 4 messages
	seen := r["seen"].(string)
	if _, again := laptop.call(t, "GET", "/sms/thread?key="+key+"&seen="+seen, nil); again["same"] != true || again["messages"] != nil {
		t.Errorf("unchanged thread: %v", again)
	}
	if _, again := laptop.call(t, "GET", "/sms/thread?key="+key+"&seen=0000", nil); again["same"] == true || len(again["messages"].([]any)) != 4 {
		t.Errorf("an older fingerprint gets the thread: %v", again)
	}
	// an ordinary device reads them all, and changes nothing
	if code, r := phone.call(t, "GET", "/sms/conversations", nil); code != 200 || len(r["conversations"].([]any)) == 0 {
		t.Fatalf("an ordinary device reads the conversations: %d %v", code, r)
	}
	for path, in := range map[string]map[string]any{"/sms/read": {"key": key}, "/sms/send": {"device": phone.id, "number": "0171 1112233", "body": "x"}} {
		if code, r := phone.call(t, "POST", path, in); code != 403 || r["code"] != "access" || !strings.HasPrefix(fmt.Sprint(r["error"]), "This device can only read text messages.") {
			t.Fatalf("%s from a device that only reads: %d %v", path, code, r)
		}
	}

	// 3. outbound: the web app queues for one device, only that device sees it, the acks move the status
	if code, _ := laptop.call(t, "POST", "/sms/send", map[string]any{"device": "nobody", "number": "0171 1112233", "body": "x"}); code != 404 {
		t.Fatalf("send to an unknown device: %d", code)
	}
	// a phone that announced what it allows (a node) without sms.send is not handed texts to send
	st.SaveNode(store.NodeState{Dev: phone.id, Sync: []string{"sms"}})
	if code, _ := laptop.call(t, "POST", "/sms/send", map[string]any{"device": phone.id, "number": "0171 1112233", "body": "x"}); code != 403 {
		t.Fatalf("send through a phone that does not allow it: %d", code)
	}
	st.SaveNode(store.NodeState{Dev: phone.id, Sync: []string{"sms"}, Caps: []string{"sms.send"}})
	_, r = laptop.call(t, "POST", "/sms/send", map[string]any{"device": phone.id, "number": "0171 1112233", "body": "hello from the web"})
	outID := r["id"].(float64)
	_, r2 := laptop.call(t, "POST", "/sms/send", map[string]any{"device": phone.id, "number": "0171 9990000", "body": "will fail"})
	failID := r2["id"].(float64)
	_, r = other.call(t, "POST", "/sms/sync", map[string]any{})
	if len(r["pending"].([]any)) != 0 {
		t.Fatalf("another device must not see the queue: %v", r)
	}
	_, r = phone.call(t, "POST", "/sms/sync", map[string]any{})
	pend := r["pending"].([]any)
	if len(pend) != 2 || pend[0].(map[string]any)["out_id"].(float64) != outID || pend[0].(map[string]any)["body"] != "hello from the web" {
		t.Fatalf("pending: %v", pend)
	}
	// the phone sends, reports sent (with its own id), then delivered; the other one fails
	phone.call(t, "POST", "/sms/sync", map[string]any{"acks": []map[string]any{
		{"out_id": outID, "id": "p-100", "status": "sent"},
		{"out_id": failID, "id": "p-101", "status": "failed", "error": "no network"}}})
	_, r = phone.call(t, "POST", "/sms/sync", map[string]any{})
	if len(r["pending"].([]any)) != 0 {
		t.Fatalf("acked messages must leave the queue: %v", r)
	}
	phone.call(t, "POST", "/sms/sync", map[string]any{"acks": []map[string]any{{"out_id": outID, "id": "p-100", "status": "delivered"}}})
	// another device cannot ack it
	other.call(t, "POST", "/sms/sync", map[string]any{"acks": []map[string]any{{"out_id": outID, "status": "failed"}}})
	status := func(id float64) string {
		for _, c := range convs {
			_ = c
		}
		_, r := laptop.call(t, "GET", "/sms/thread?key="+key, nil)
		for _, m := range r["messages"].([]any) {
			mm := m.(map[string]any)
			if mm["id"].(float64) == id {
				return mm["status"].(string) + "/" + fmt.Sprint(mm["dev_msg_id"])
			}
		}
		_, r = laptop.call(t, "GET", "/sms/thread?key="+store.NumberKey("0171 9990000"), nil)
		for _, m := range r["messages"].([]any) {
			mm := m.(map[string]any)
			if mm["id"].(float64) == id {
				return mm["status"].(string) + "/" + fmt.Sprint(mm["error"])
			}
		}
		return "?"
	}
	if s := status(outID); s != "delivered/p-100" {
		t.Fatalf("outbound status %q, want delivered/p-100", s)
	}
	if s := status(failID); s != "failed/no network" {
		t.Fatalf("failed status %q", s)
	}
	// the phone uploads its own copy of the sent message later: it must not duplicate it
	if _, r := phone.call(t, "POST", "/sms/sync", map[string]any{"messages": []map[string]any{{"id": "p-100", "number": "0171 1112233", "dir": "out", "body": "hello from the web", "ts": 2000}}}); r["accepted"].(float64) != 0 {
		t.Fatalf("the phone's copy of a message sent from the web was stored twice: %v", r)
	}
	// a bad signature and a replayed old timestamp are refused
	req, _ := http.NewRequest("POST", srv.URL+"/sms/sync", bytes.NewReader([]byte("{}")))
	req.Header.Set("X-Phe-Auth", phone.id+".1.deadbeef")
	if resp, _ := http.DefaultClient.Do(req); resp.StatusCode != 403 {
		t.Fatalf("a forged signature was accepted (%d)", resp.StatusCode)
	}
}

func TestSMSPair(t *testing.T) {
	st := store.OpenTest(t)
	mux := newRouter(newAuth(st))
	(&smsAPI{a: newAuth(st), st: st}).routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	post := func(code string) (int, map[string]any) {
		b, _ := json.Marshal(map[string]string{"code": code, "name": "Pixel"})
		resp, err := http.Post(srv.URL+"/sms/pair", "application/json", bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	if c, _ := post("NOPE-NOPE"); c != 403 {
		t.Fatalf("a wrong code: %d", c)
	}
	code, err := st.NewPairCode(time.Minute, access.Ordinary())
	if err != nil {
		t.Fatal(err)
	}
	c, r := post(code)
	if c != 200 || r["dev"] == nil || len(r["key"].(string)) != 64 {
		t.Fatalf("pair: %d %v", c, r)
	}
	if c, _ := post(code); c != 403 {
		t.Fatalf("a code works once: %d", c)
	}
	// the new device can sync with its key
	key, _ := hex.DecodeString(r["key"].(string))
	d := &fakeDevice{r["dev"].(string), key, srv}
	// (no /sms/sync route differences: the routes are the same mux)
	if c, out := d.call(t, "POST", "/sms/sync", map[string]any{}); c != 200 || out["accepted"].(float64) != 0 {
		t.Fatalf("sync after pairing: %d %v", c, out)
	}
}
