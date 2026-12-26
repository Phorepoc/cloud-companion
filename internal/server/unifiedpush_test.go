// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/proto"
)

var b64 = base64.RawURLEncoding

// An app on the phone, as far as push goes: the keys it made (RFC 8291) and gave its own server.
type pushApp struct {
	key  *ecdh.PrivateKey
	auth []byte
}

func newPushApp(t *testing.T) *pushApp {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	a := &pushApp{key: k, auth: make([]byte, 16)}
	rand.Read(a.auth)
	return a
}

func hk(t *testing.T, secret, salt []byte, info string, n int) []byte {
	b, err := hkdf.Key(sha256.New, secret, salt, info, n)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// keys derives the content key and nonce of a message (RFC 8291 section 3.4) from the two public keys and the shared secret.
func (a *pushApp) keys(t *testing.T, shared, sender, salt []byte) (cipher.AEAD, []byte) {
	ikm := hk(t, shared, a.auth, "WebPush: info\x00"+string(a.key.PublicKey().Bytes())+string(sender), 32)
	block, _ := aes.NewCipher(hk(t, ikm, salt, "Content-Encoding: aes128gcm\x00", 16))
	gcm, _ := cipher.NewGCM(block)
	return gcm, hk(t, ikm, salt, "Content-Encoding: nonce\x00", 12)
}

// encrypt is what the app's server does with a message for the app: aes128gcm, one record (RFC 8188, RFC 8291).
func (a *pushApp) encrypt(t *testing.T, text string) []byte {
	eph, _ := ecdh.P256().GenerateKey(rand.Reader)
	shared, err := eph.ECDH(a.key.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	gcm, nonce := a.keys(t, shared, eph.PublicKey().Bytes(), salt)
	out := append([]byte{}, salt...)
	out = binary.BigEndian.AppendUint32(out, 4096)
	out = append(out, 65)
	out = append(out, eph.PublicKey().Bytes()...)
	return gcm.Seal(out, nonce, append([]byte(text), 2), nil)
}

// decrypt is what the app does with what the distributor handed it.
func (a *pushApp) decrypt(t *testing.T, body []byte) string {
	t.Helper()
	if len(body) < 21+65 || body[20] != 65 {
		t.Fatalf("not an aes128gcm message: %d bytes", len(body))
	}
	sender, err := ecdh.P256().NewPublicKey(body[21 : 21+65])
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := a.key.ECDH(sender)
	gcm, nonce := a.keys(t, shared, sender.Bytes(), body[:16])
	plain, err := gcm.Open(nil, nonce, body[21+65:], nil)
	if err != nil {
		t.Fatalf("the message did not arrive as it was sent: %v", err)
	}
	return string(bytes.TrimRight(plain, "\x00")[:len(bytes.TrimRight(plain, "\x00"))-1])
}

// A server of an app that signs what it sends (RFC 8292).
type vapidKey struct{ k *ecdsa.PrivateKey }

func newVapid(t *testing.T) vapidKey {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return vapidKey{k}
}

func (v vapidKey) public() string {
	b, _ := v.k.PublicKey.Bytes()
	return b64.EncodeToString(b)
}

func (v vapidKey) header(aud string, exp time.Time) string {
	head := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, _ := json.Marshal(map[string]any{"aud": aud, "exp": exp.Unix(), "sub": "mailto:push@example.org"})
	signed := head + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signed))
	r, s, _ := ecdsa.Sign(rand.Reader, v.k, sum[:])
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return "vapid t=" + signed + "." + b64.EncodeToString(sig) + ", k=" + v.public()
}

type pushRig struct {
	*nodeRig
	web *httptest.Server
	log *bytes.Buffer
}

func newPushRig(t *testing.T) *pushRig {
	r := &pushRig{nodeRig: newNodeRig(t), log: &bytes.Buffer{}}
	r.srv.Log = slog.New(slog.NewTextHandler(r.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	old := slog.Default()
	slog.SetDefault(r.srv.Log)
	mux := http.NewServeMux()
	mux.Handle("/push/", r.srv.PushHandler(func(q *http.Request) string { return q.Host }, func(q *http.Request) string { return q.Header.Get("X-Test-Client") }))
	r.web = httptest.NewServer(mux)
	t.Cleanup(func() { r.web.Close(); slog.SetDefault(old) })
	return r
}

// post sends a message to a registration's address as an app's server does, and returns the status and the answer's headers.
func (r *pushRig) post(reg string, body []byte, headers ...string) (int, http.Header) {
	req, _ := http.NewRequest("POST", r.web.URL+"/push/"+reg, bytes.NewReader(body))
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "60")
	req.Header.Set("X-Test-Client", "sender")
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i+1] == "" {
			req.Header.Del(headers[i])
		} else {
			req.Header.Set(headers[i], headers[i+1])
		}
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode, res.Header
}

func (r *pushRig) add(s *session, f *syncIO, vapid string) string {
	send(r.t, s, proto.TAppPush, proto.AppPush{T: proto.TAppPush, ID: 1, Op: "add", Vapid: vapid})
	res := last[proto.AppPushRes](r.t, f)
	if res.Err != "" || len(res.Reg) != 43 {
		r.t.Fatalf("a registration: %+v", res)
	}
	return res.Reg
}

func msgs(f *syncIO) []proto.AppPushMsg {
	var out []proto.AppPushMsg
	for _, v := range f.frames() {
		if m, ok := v.(proto.AppPushMsg); ok {
			out = append(out, m)
		}
	}
	return out
}

func TestAMessageForAnAppReachesThePhoneAsItWasSentOnceAndIsNotRead(t *testing.T) {
	r := newPushRig(t)
	phone, pIO := r.device("Phone", false)
	other, oIO := r.device("Tablet", false)
	app := newPushApp(t)
	reg := r.add(phone, pIO, "")
	if again := r.add(phone, pIO, ""); again == reg {
		t.Fatal("two registrations with one address")
	}
	send(t, phone, proto.TAppPush, proto.AppPush{T: proto.TAppPush, ID: 2, Op: "list"})
	send(t, other, proto.TAppPush, proto.AppPush{T: proto.TAppPush, ID: 2, Op: "list"})
	if got := last[proto.AppPushRes](t, pIO).Regs; len(got) != 2 || !slices.Contains(got, reg) {
		t.Fatalf("the phone's registrations: %v", got)
	}
	if got := last[proto.AppPushRes](t, oIO).Regs; len(got) != 0 {
		t.Fatalf("another device sees them: %v", got)
	}

	// senders ask the address what it is
	res, err := http.Get(r.web.URL + "/push/" + reg)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("asking the address: %v %v", res, err)
	}
	var what struct{ Unifiedpush struct{ Version int } }
	json.NewDecoder(res.Body).Decode(&what)
	res.Body.Close()
	if what.Unifiedpush.Version != 1 {
		t.Fatalf("what the address says it is: %+v", what)
	}

	secret := "Meet me at the old harbour at nine."
	code, hd := r.post(reg, app.encrypt(t, secret), "TTL", "3600")
	if code != 201 || hd.Get("Location") == "" || hd.Get("TTL") != "3600" {
		t.Fatalf("a message: %d %v", code, hd)
	}
	got := msgs(pIO)
	if len(got) != 1 || got[0].Reg != reg || got[0].MID == 0 {
		t.Fatalf("what the phone got: %+v", got)
	}
	if text := app.decrypt(t, got[0].Body); text != secret {
		t.Fatalf("the app read %q", text)
	}
	if len(msgs(oIO)) != 0 {
		t.Fatal("another device got the message")
	}
	if strings.Contains(r.log.String(), reg) || strings.Contains(r.log.String(), "harbour") || r.log.Len() != 0 {
		t.Fatalf("the server wrote about the message: %s", r.log.String())
	}

	// not acknowledged: not sent twice on the same connection, but again on the next one, until it is
	r.post(reg, app.encrypt(t, "two"))
	if n := len(msgs(pIO)); n != 2 {
		t.Fatalf("%d messages on the connection, want 2", n)
	}
	again, aIO := r.session(phone.dev)
	send(t, again, proto.TAppPush, proto.AppPush{T: proto.TAppPush, ID: 3, Op: "list"})
	if n := len(msgs(aIO)); n != 2 {
		t.Fatalf("%d messages on the next connection, want the 2 not acknowledged", n)
	}
	send(t, again, proto.TAppPushAck, proto.AppPushAck{T: proto.TAppPushAck, MIDs: []int64{msgs(aIO)[0].MID, msgs(aIO)[1].MID}})
	third, tIO := r.session(phone.dev)
	send(t, third, proto.TAppPush, proto.AppPush{T: proto.TAppPush, ID: 4, Op: "list"})
	if n := len(msgs(tIO)); n != 0 {
		t.Fatalf("%d messages sent again after they were acknowledged", n)
	}
	// another device cannot acknowledge, or remove, what is not its own
	r.post(reg, app.encrypt(t, "three"))
	mid := msgs(tIO)[0].MID
	send(t, other, proto.TAppPushAck, proto.AppPushAck{T: proto.TAppPushAck, MIDs: []int64{mid}})
	send(t, other, proto.TAppPush, proto.AppPush{T: proto.TAppPush, ID: 5, Op: "remove", Reg: reg})
	if kept := r.st.PushKept(phone.dev, time.Now().Unix()); len(kept) != 1 || kept[0].ID != mid {
		t.Fatalf("after another device's tries: %+v", kept)
	}
}

// session is one more connection of a device that is paired already.
func (r *nodeRig) session(dev string) (*session, *syncIO) {
	fio := &syncIO{}
	ses := &session{srv: r.srv, c: &conn{io: fio}, log: slog.Default(), dev: dev}
	ses.with(access.Ordinary())
	r.srv.register(ses)
	r.t.Cleanup(func() { r.srv.unregister(ses) })
	return ses, fio
}

func TestMessagesForAPhoneThatIsAwayAreKeptWithinBounds(t *testing.T) {
	r := newPushRig(t)
	phone, pIO := r.device("Phone", false)
	reg, chatty := r.add(phone, pIO, ""), r.add(phone, pIO, "")
	now := time.Now().Unix()
	kept := func() []string {
		var out []string
		for _, m := range r.st.PushKept(phone.dev, time.Now().Unix()) {
			out = append(out, string(m.Body))
		}
		return out
	}

	// the phone did not ask for messages on this connection: as good as away
	if code, _ := r.post(reg, []byte("now or never"), "TTL", "0"); code != 201 || len(kept()) != 0 {
		t.Fatalf("a message that was not to wait was kept: %d %v", code, kept())
	}
	r.post(reg, []byte("mail: 1 new"), "Topic", "mail")
	r.post(reg, []byte("mail: 2 new"), "Topic", "mail")
	r.post(reg, []byte("other"))
	if got := kept(); fmt.Sprint(got) != "[mail: 2 new other]" {
		t.Fatalf("a newer message of a topic takes the older one's place: %v", got)
	}
	if code, hd := r.post(reg, []byte("long"), "TTL", "99999999999999999999999"); code != 201 || hd.Get("TTL") != fmt.Sprint(int(PushKeepFor/time.Second)) {
		t.Fatalf("kept no longer than the server's longest: %d %v", code, hd)
	}
	// past its time: gone, and never sent
	id, _ := r.st.PushKeep(reg, phone.dev, []byte("stale"), "", 2, now-1, PushKeepReg, PushKeepDev)
	for _, m := range r.st.PushKept(phone.dev, now) {
		if m.ID == id {
			t.Fatal("a message past its time is still kept")
		}
	}
	// a registration keeps its newest; the phone's other registrations lose nothing by it
	for i := 0; i < PushKeepReg+5; i++ {
		if _, err := r.st.PushKeep(chatty, phone.dev, []byte(fmt.Sprint("c", i)), "", 2, now+60, PushKeepReg, PushKeepDev); err != nil {
			t.Fatal(err)
		}
	}
	got := kept()
	if len(got) != 3+PushKeepReg || got[0] != "mail: 2 new" || got[3] != "c5" || got[len(got)-1] != fmt.Sprint("c", PushKeepReg+4) {
		t.Fatalf("%d kept, first %v, last %v", len(got), got[:4], got[len(got)-1])
	}
	// and a phone no more than its bound altogether
	for i := 0; i < 20; i++ {
		r.st.PushKeep(reg, phone.dev, []byte(fmt.Sprint("r", i)), "", 2, now+60, PushKeepReg, 60)
	}
	if got := kept(); len(got) != 60 || got[len(got)-1] != "r19" {
		t.Fatalf("%d kept for the phone, want 60 ending in the newest", len(got))
	}

	// back: everything kept arrives, oldest first
	send(t, phone, proto.TAppPush, proto.AppPush{T: proto.TAppPush, ID: 9, Op: "list"})
	if n := len(msgs(pIO)); n != 60 {
		t.Fatalf("%d arrived, want 60", n)
	}
}

func TestUrgencyHoldsBackWhatThePhoneDoesNotWantNow(t *testing.T) {
	r := newPushRig(t)
	phone, pIO := r.device("Phone", false)
	reg := r.add(phone, pIO, "")
	send(t, phone, proto.TAppPush, proto.AppPush{T: proto.TAppPush, ID: 2, Op: "list"})
	send(t, phone, proto.TAppPush, proto.AppPush{T: proto.TAppPush, ID: 3, Op: "min", Min: "high"}) // the battery is low
	r.post(reg, []byte("advert"), "Urgency", "very-low")
	r.post(reg, []byte("chat")) // no header: normal
	r.post(reg, []byte("call"), "Urgency", "high")
	r.post(reg, []byte("call now or never"), "Urgency", "high", "TTL", "0")
	r.post(reg, []byte("chat now or never"), "TTL", "0")
	bodies := func() string {
		var out []string
		for _, m := range msgs(pIO) {
			out = append(out, string(m.Body))
		}
		return strings.Join(out, ", ")
	}
	if got := bodies(); got != "call, call now or never" {
		t.Fatalf("with a low battery the phone got: %s", got)
	}
	send(t, phone, proto.TAppPush, proto.AppPush{T: proto.TAppPush, ID: 4, Op: "min", Min: "normal"})
	if got := bodies(); got != "call, call now or never, chat" {
		t.Fatalf("on battery the phone got: %s", got)
	}
	send(t, phone, proto.TAppPush, proto.AppPush{T: proto.TAppPush, ID: 5, Op: "min", Min: "very-low"})
	if got := bodies(); got != "call, call now or never, chat, advert" {
		t.Fatalf("on power and Wi-Fi the phone got: %s", got)
	}
	if code, _ := r.post(reg, []byte("x"), "Urgency", "urgent"); code != 400 {
		t.Fatalf("an urgency that does not exist: %d", code)
	}
}

func TestWhatAnAddressRefuses(t *testing.T) {
	r := newPushRig(t)
	phone, pIO := r.device("Phone", false)
	reg := r.add(phone, pIO, "")
	for _, c := range []struct {
		what    string
		want    int
		body    []byte
		headers []string
	}{
		{"the largest message", 201, make([]byte, PushMaxBody), nil},
		{"a message that is too large", 413, make([]byte, PushMaxBody+1), nil},
		{"an empty message", 400, nil, nil},
		{"a TTL that is no number", 400, []byte("x"), []string{"TTL", "soon"}},
		{"a negative TTL", 400, []byte("x"), []string{"TTL", "-1"}},
		{"a topic that is too long", 400, []byte("x"), []string{"Topic", strings.Repeat("a", 33)}},
		{"a topic with other characters", 400, []byte("x"), []string{"Topic", "a b"}},
	} {
		if code, _ := r.post(reg, c.body, c.headers...); code != c.want {
			t.Errorf("%s: %d, want %d", c.what, code, c.want)
		}
	}
	// a sender from before Web Push says nothing about how long: its message is kept for a day
	if code, hd := r.post(reg, []byte("title=Test&message=plain"), "TTL", "", "Content-Encoding", ""); code != 201 || hd.Get("TTL") != "86400" {
		t.Errorf("no TTL: %d with TTL %q, want 201 and a day", code, hd.Get("TTL"))
	}
	for _, m := range []string{"PUT", "DELETE", "PATCH"} {
		req, _ := http.NewRequest(m, r.web.URL+"/push/"+reg, strings.NewReader("x"))
		res, _ := http.DefaultClient.Do(req)
		if res.StatusCode != 405 {
			t.Errorf("%s: %d, want 405", m, res.StatusCode)
		}
		res.Body.Close()
	}
	// nothing else is under /push/
	for _, p := range []string{"", reg + "/", reg + "/1", "../ws", strings.Repeat("A", 43), reg[:42]} {
		req, _ := http.NewRequest("GET", r.web.URL+"/push/"+p, nil)
		req.Header.Set("X-Test-Client", "curious "+p)
		res, _ := http.DefaultClient.Do(req)
		if res.StatusCode != 404 {
			t.Errorf("GET /push/%s: %d, want 404", p, res.StatusCode)
		}
		res.Body.Close()
	}

	// removed: the address is as if it never was, at once, and what was kept for it is gone
	if n := len(r.st.PushKept(phone.dev, time.Now().Unix())); n != 2 {
		t.Fatalf("%d kept before the removal", n)
	}
	send(t, phone, proto.TAppPush, proto.AppPush{T: proto.TAppPush, ID: 2, Op: "remove", Reg: reg})
	if code, _ := r.post(reg, []byte("x")); code != 404 {
		t.Fatalf("a message to a removed registration: %d", code)
	}
	if res, _ := http.Get(r.web.URL + "/push/" + reg); res.StatusCode != 404 {
		t.Fatalf("asking a removed address: %d", res.StatusCode)
	}
	if n := len(r.st.PushKept(phone.dev, time.Now().Unix())); n != 0 {
		t.Fatalf("%d still kept for a removed registration", n)
	}
	// a device that is removed from the server takes its registrations with it
	gone := r.add(phone, pIO, "")
	r.st.Revoke(phone.dev)
	if code, _ := r.post(gone, []byte("x")); code != 404 {
		t.Fatalf("a message for a removed device: %d", code)
	}
}

func TestAnAddressTakesOnlySoManyMessagesAMinuteAndGuessingIsSlowedDown(t *testing.T) {
	r := newPushRig(t)
	phone, pIO := r.device("Phone", false)
	reg, quiet := r.add(phone, pIO, ""), r.add(phone, pIO, "")
	for i := 0; i < PushPerMin; i++ {
		if code, _ := r.post(reg, []byte("x")); code != 201 {
			t.Fatalf("message %d: %d", i+1, code)
		}
	}
	code, hd := r.post(reg, []byte("x"))
	if code != 429 || hd.Get("Retry-After") == "" {
		t.Fatalf("one more than the bound: %d %v", code, hd)
	}
	if code, _ := r.post(quiet, []byte("x")); code != 201 {
		t.Fatalf("another registration pays for it: %d", code)
	}
	for i := 0; i < PushMisses; i++ {
		if code, _ := r.post(fmt.Sprintf("%043d", i), []byte("x"), "X-Test-Client", "guesser"); code != 404 {
			t.Fatalf("guess %d: %d", i+1, code)
		}
	}
	if code, _ := r.post(quiet, []byte("x"), "X-Test-Client", "guesser"); code != 429 {
		t.Fatalf("after %d wrong addresses a right one still answers: %d", PushMisses, code)
	}
	if code, _ := r.post(quiet, []byte("x")); code != 201 {
		t.Fatalf("another sender pays for the guesser: %d", code)
	}
}

func TestARegistrationThatNamesItsSenderTakesOnlyWhatThatSenderSigned(t *testing.T) {
	r := newPushRig(t)
	phone, pIO := r.device("Phone", false)
	own, stranger := newVapid(t), newVapid(t)
	send(t, phone, proto.TAppPush, proto.AppPush{T: proto.TAppPush, ID: 1, Op: "add", Vapid: "not-a-key"})
	if res := last[proto.AppPushRes](t, pIO); res.Err == "" || res.Reg != "" {
		t.Fatalf("a key that is none was taken: %+v", res)
	}
	reg := r.add(phone, pIO, own.public())
	aud := r.web.URL
	soon := time.Now().Add(time.Hour)
	forged := own.header(aud, soon)
	other := "A"
	if forged[len(forged)-100] == 'A' {
		other = "B"
	}
	forged = forged[:len(forged)-100] + other + forged[len(forged)-99:]
	for _, c := range []struct {
		what   string
		want   int
		header string
	}{
		{"signed by the app's server", 201, own.header(aud, soon)},
		{"not signed", 401, ""},
		{"another kind of sign-in", 401, "Bearer abc"},
		{"signed by a stranger", 403, stranger.header(aud, soon)},
		{"a stranger's signature under the app's key", 403, strings.Replace(stranger.header(aud, soon), stranger.public(), own.public(), 1)},
		{"a signature that was changed", 403, forged},
		{"signed for another server", 403, own.header("https://push.example.net", soon)},
		{"a signature whose time is over", 403, own.header(aud, time.Now().Add(-time.Minute))},
		{"a signature for longer than a day", 403, own.header(aud, time.Now().Add(25*time.Hour))},
	} {
		if code, _ := r.post(reg, []byte("x"), "Authorization", c.header); code != c.want {
			t.Errorf("%s: %d, want %d", c.what, code, c.want)
		}
	}
	// a registration that names nobody takes a message from anybody, signed or not
	open := r.add(phone, pIO, "")
	if code, _ := r.post(open, []byte("x"), "Authorization", stranger.header(aud, soon)); code != 201 {
		t.Fatalf("a signed message to a registration that names nobody: %d", code)
	}
}
