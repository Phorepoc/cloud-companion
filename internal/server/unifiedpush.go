// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/phorepoc/cloud-companion/internal/proto"
)

// Push for other apps (UnifiedPush). The phone's app is a distributor: the apps on the phone register with it, it asks the
// server for an address for each (a registration), and what the apps' own servers send there (Web Push, RFC 8030) reaches
// the phone over the connection it already keeps.
//
// The address is the whole right to send: it is 32 random bytes, and whoever has it may send, as RFC 8030 has it. It
// opens nothing else: a sender gets no answer but a status, and cannot read anything of the server or the phone. What is
// sent is encrypted by its sender for the app (RFC 8291); the server keeps it as it came, cannot read it, and writes
// nothing of it to its log, not even that it came.
//
// The bounds, so that an address that leaked cannot fill the server or drain the phone:
const (
	PushMaxBody = 4096               // bytes of a message: what RFC 8030 obliges a push service to take, and no more
	PushPerMin  = 60                 // messages a minute for one address; more are refused (429) until the minute is over
	PushMisses  = 30                 // requests a minute from one client to addresses that do not exist, then 429
	PushKeepReg = 50                 // messages kept for one registration while the phone is away; the oldest go
	PushKeepDev = 500                // and for one phone altogether
	PushKeepFor = 7 * 24 * time.Hour // the longest a message is kept, whatever TTL its sender asked for
	PushNoTTL   = 24 * time.Hour     // how long one is kept whose sender did not say
	PushMaxRegs = 5000               // registrations of one phone (an app may have many: one for each account)
)

// Urgency, RFC 8030 section 5.3, least urgent first.
var pushUrgency = map[string]int{"very-low": 0, "low": 1, "normal": 2, "high": 3}

// pushState is what a connection of a phone said about push: nothing is sent to one that did not ask.
type pushState struct {
	mu    sync.Mutex
	ready bool
	min   int
	sent  map[int64]bool // sent on this connection and not acknowledged: not sent twice on the same connection
}

// window counts events per key in the last minute.
type window struct {
	mu sync.Mutex
	m  map[string][]time.Time
}

// over reports whether [key] already had [limit] events in the last minute; if not, and [count], this one is counted.
func (w *window) over(key string, limit int, count bool) (bool, time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	if w.m == nil {
		w.m = map[string][]time.Time{}
	}
	if len(w.m) > 10000 { // keys nobody came back to
		for k, ts := range w.m {
			if now.Sub(ts[len(ts)-1]) >= time.Minute {
				delete(w.m, k)
			}
		}
	}
	ts := w.m[key]
	for len(ts) > 0 && now.Sub(ts[0]) >= time.Minute {
		ts = ts[1:]
	}
	if len(ts) >= limit {
		w.m[key] = ts
		return true, time.Minute - now.Sub(ts[0])
	}
	if count {
		ts = append(ts, now)
	}
	if len(ts) == 0 {
		delete(w.m, key)
	} else {
		w.m[key] = ts
	}
	return false, 0
}

// push: a phone's registrations for other apps.
func (s *session) push(raw []byte) error {
	var in proto.AppPush
	if err := proto.Decode(raw, &in); err != nil {
		return err
	}
	res := proto.AppPushRes{T: proto.TAppPushRes, ID: in.ID, Regs: []string{}}
	st := s.srv.Store
	deliver := false
	switch in.Op {
	case "add":
		switch {
		case in.Vapid != "" && !validVapidKey(in.Vapid):
			res.Err = "the app's key is not a valid one"
		case st.PushCount(s.dev) >= PushMaxRegs:
			res.Err = "this phone has too many registrations"
		default:
			b := make([]byte, 32)
			if _, err := rand.Read(b); err != nil {
				return err
			}
			res.Reg = base64.RawURLEncoding.EncodeToString(b)
			if err := st.PushAdd(res.Reg, s.dev, in.Vapid); err != nil {
				res.Reg, res.Err = "", "the registration could not be stored"
			}
		}
	case "remove":
		st.PushRemove(s.dev, in.Reg) // one that is not there is gone already
	case "list": // also: this connection takes the messages from now on
		res.Regs = st.PushRegs(s.dev)
		s.pushSt.mu.Lock()
		s.pushSt.ready = true
		s.pushSt.mu.Unlock()
		deliver = true
	case "min":
		u, ok := pushUrgency[in.Min]
		if !ok {
			res.Err = "unknown urgency"
			break
		}
		s.pushSt.mu.Lock()
		s.pushSt.min = u
		s.pushSt.mu.Unlock()
		deliver = true
	default:
		res.Err = "unknown op"
	}
	err := s.c.send(res)
	if deliver && err == nil {
		s.pushSend()
	}
	return err
}

// pushAck: the phone handed these messages to their apps.
func (s *session) pushAck(raw []byte) error {
	var in proto.AppPushAck
	if err := proto.Decode(raw, &in); err != nil {
		return err
	}
	if len(in.MIDs) > PushKeepDev {
		in.MIDs = in.MIDs[:PushKeepDev]
	}
	s.srv.Store.PushDone(s.dev, in.MIDs)
	s.pushSt.mu.Lock()
	for _, id := range in.MIDs {
		delete(s.pushSt.sent, id)
	}
	s.pushSt.mu.Unlock()
	return nil
}

// pushSend sends what is kept for the phone and was not sent on this connection yet, if it asked for it and the message
// is urgent enough for the state the phone said it is in. It reports whether [want] (a message id, or 0) was among it.
func (s *session) pushSend() { s.pushSendFor(0) }

func (s *session) pushSendFor(want int64) bool {
	p := &s.pushSt
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.ready {
		return false
	}
	got := false
	for _, m := range s.srv.Store.PushKept(s.dev, time.Now().Unix()) {
		if m.Urgency < p.min {
			continue
		}
		if p.sent[m.ID] {
			got = got || m.ID == want
			continue
		}
		if s.c.send(proto.AppPushMsg{T: proto.TAppPushMsg, MID: m.ID, Reg: m.Reg, Body: m.Body}) != nil {
			break
		}
		if p.sent == nil {
			p.sent = map[int64]bool{}
		}
		p.sent[m.ID] = true
		got = got || m.ID == want
	}
	return got
}

// pushDeliver sends what is kept for a device to its connections; it reports whether message [want] went out.
func (s *Server) pushDeliver(dev string, want int64) bool {
	s.reg.mu.Lock()
	var to []*session
	for _, ses := range s.reg.live {
		if ses.dev == dev {
			to = append(to, ses)
		}
	}
	s.reg.mu.Unlock()
	got := false
	for _, ses := range to {
		if ses.pushSendFor(want) {
			got = true
		}
	}
	return got
}

// PushHandler serves the addresses of the registrations, under /push/. [host] names the host the request was made to as
// the client wrote it (behind a trusted proxy: what the proxy says), [client] the client's address.
//
//	POST /push/<reg>   a message (RFC 8030 section 5): 201, or 400, 401, 403, 404, 413, 429
//	GET  /push/<reg>   200 {"unifiedpush":{"version":1}}: senders ask this to see that the address is one for push
func (s *Server) PushHandler(host, client func(*http.Request) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/push/")
		say := func(code int, msg string) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(code)
			io.WriteString(w, msg+"\n")
		}
		from := client(r)
		if over, wait := s.pushMiss.over(from, PushMisses, false); over {
			w.Header().Set("Retry-After", strconv.Itoa(int(wait/time.Second)+1))
			say(http.StatusTooManyRequests, "Too many requests.")
			return
		}
		var dev, vapid string
		ok := len(id) == 43 && !strings.ContainsAny(id, "/.")
		if ok {
			dev, vapid, ok = s.Store.PushReg(id)
		}
		if !ok { // never made, or removed: the same answer
			s.pushMiss.over(from, PushMisses, true)
			say(http.StatusNotFound, "No such registration.")
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			io.WriteString(w, `{"unifiedpush":{"version":1}}`)
			return
		case http.MethodPost:
		default:
			w.Header().Set("Allow", "GET, POST")
			say(http.StatusMethodNotAllowed, "Send a message with POST.")
			return
		}
		if over, wait := s.pushRate.over(id, PushPerMin, true); over {
			w.Header().Set("Retry-After", strconv.Itoa(int(wait/time.Second)+1))
			say(http.StatusTooManyRequests, "Too many messages for this registration.")
			return
		}
		if vapid != "" { // only the server the app named may send (RFC 8292 section 4.2)
			if code := checkVapid(r.Header.Get("Authorization"), vapid, []string{host(r), r.Host}, time.Now()); code != 0 {
				if code == http.StatusUnauthorized {
					w.Header().Set("WWW-Authenticate", "vapid")
				}
				say(code, "This registration takes messages only from the server its app named.")
				return
			}
		}
		// RFC 8030 obliges a sender to say how long (TTL). The gateways and the plain senders that UnifiedPush apps
		// have had from before it took up Web Push do not: they are served, with a day.
		h := r.Header.Get("TTL")
		ttl, err := strconv.ParseUint(h, 10, 63)
		switch {
		case h == "":
			ttl = uint64(PushNoTTL / time.Second)
		case err != nil && strings.Trim(h, "0123456789") != "":
			say(http.StatusBadRequest, "The TTL header is not a number of seconds.")
			return
		case err != nil || ttl > uint64(PushKeepFor/time.Second): // also a number too large to hold
			ttl = uint64(PushKeepFor / time.Second)
		}
		urgency := pushUrgency["normal"]
		if us := r.Header.Values("Urgency"); len(us) > 0 {
			u, known := pushUrgency[strings.ToLower(strings.TrimSpace(us[0]))]
			if len(us) > 1 || !known {
				say(http.StatusBadRequest, "The Urgency header is not one of very-low, low, normal, high.")
				return
			}
			urgency = u
		}
		topic := r.Header.Get("Topic")
		if len(topic) > 32 || strings.Trim(topic, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
			say(http.StatusBadRequest, "The Topic header is longer than 32 characters or has other than letters, digits, - and _.")
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, PushMaxBody+1))
		switch {
		case err != nil || len(body) == 0:
			say(http.StatusBadRequest, "The message is empty.")
			return
		case len(body) > PushMaxBody:
			say(http.StatusRequestEntityTooLarge, "The message is larger than 4096 bytes.")
			return
		}
		// kept first, also one that is wanted now or never (TTL 0): a phone that is connected gets it from there
		mid, err := s.Store.PushKeep(id, dev, body, topic, urgency, time.Now().Unix()+int64(ttl), PushKeepReg, PushKeepDev)
		if err != nil {
			say(http.StatusServiceUnavailable, "The message could not be kept.")
			return
		}
		if sent := s.pushDeliver(dev, mid); ttl == 0 && !sent {
			s.Store.PushDone(dev, []int64{mid}) // the phone is away: this one was not to wait for it
		}
		w.Header().Set("TTL", strconv.FormatUint(ttl, 10))
		w.Header().Set("Location", "/push/"+id+"/"+strconv.FormatInt(mid, 10))
		w.WriteHeader(http.StatusCreated)
	})
}

// validVapidKey: a P-256 public key, uncompressed, base64url without padding (87 characters).
func validVapidKey(k string) bool {
	b, err := base64.RawURLEncoding.DecodeString(k)
	if err != nil || len(k) != 87 {
		return false
	}
	_, err = ecdh.P256().NewPublicKey(b)
	return err == nil
}

// checkVapid checks the Authorization header of a message for a registration that names its sender's key (RFC 8292):
// "vapid t=<signed token>, k=<key>". It returns 0, or the status to refuse with: 401 without the header, 403 when the
// key is another, the signature is wrong, the token's time is over or more than a day ahead, or it was made for another
// server than this one ([hosts]: the names this server was asked by).
func checkVapid(header, key string, hosts []string, now time.Time) int {
	scheme, rest, _ := strings.Cut(strings.TrimSpace(header), " ")
	if !strings.EqualFold(scheme, "vapid") {
		return http.StatusUnauthorized
	}
	var t, k string
	for _, p := range strings.Split(rest, ",") {
		name, v, _ := strings.Cut(strings.TrimSpace(p), "=")
		v = strings.Trim(v, `"`)
		switch strings.ToLower(name) {
		case "t":
			t = v
		case "k":
			k = v
		}
	}
	want, err1 := base64.RawURLEncoding.DecodeString(key)
	got, err2 := base64.RawURLEncoding.DecodeString(strings.TrimRight(k, "="))
	if t == "" || err1 != nil || err2 != nil || subtle.ConstantTimeCompare(want, got) != 1 || len(want) != 65 {
		return http.StatusForbidden
	}
	parts := strings.Split(t, ".")
	if len(parts) != 3 {
		return http.StatusForbidden
	}
	var head struct{ Alg string }
	var claims struct {
		Aud string
		Exp float64
	}
	hb, err1 := base64.RawURLEncoding.DecodeString(parts[0])
	cb, err2 := base64.RawURLEncoding.DecodeString(parts[1])
	sig, err3 := base64.RawURLEncoding.DecodeString(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || len(sig) != 64 || json.Unmarshal(hb, &head) != nil || json.Unmarshal(cb, &claims) != nil || head.Alg != "ES256" {
		return http.StatusForbidden
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), want)
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err != nil || !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		return http.StatusForbidden
	}
	exp := time.Unix(int64(claims.Exp), 0)
	if !exp.After(now) || exp.After(now.Add(24*time.Hour)) {
		return http.StatusForbidden
	}
	_, aud, found := strings.Cut(claims.Aud, "://")
	if !found {
		return http.StatusForbidden
	}
	aud = strings.TrimSuffix(aud, "/")
	for _, h := range hosts {
		if h != "" && (strings.EqualFold(aud, h) || strings.EqualFold(aud, hostOnly(h))) {
			return 0
		}
	}
	return http.StatusForbidden
}

// hostOnly drops the port a client writes only when it is not the usual one of its scheme.
func hostOnly(h string) string {
	if name, port, err := net.SplitHostPort(h); err == nil && (port == "443" || port == "80") {
		return name
	}
	return h
}
