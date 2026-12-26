// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package chat joins the services a message can go through (docs/messaging.md). Each is a Conn: SMS through your phones, your own
// SIP devices, and later Matrix, XMPP, IRC, Nextcloud Talk, Signal, Telegram. The Hub picks the connection for an address from your
// routing rules (store.ChatRoutes) and turns a message that arrived on a connection back into an address your devices can answer, so a
// reply goes out the way the message came in. What arrives lands in the store's chat inbox; the fronts (the SIP front, the web app)
// take it from there.
package chat

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/store"
)

var (
	// ErrNoRoute: no rule and no built-in default matches the address.
	ErrNoRoute = errors.New("no connection for that address")
	// ErrUnavailable: the connection exists but cannot send now (no phone syncs SMS, the service is down).
	ErrUnavailable = errors.New("that connection cannot send now")
)

// Conn is one service messages go through.
type Conn interface {
	ID() string    // stable id, used in rules and in the inbox ("sms", "sip", "matrix:<account>"...)
	Label() string // shown in the web app
	// Send delivers body from one of your logins to peer, the address as this connection names it; opt is the rule's own choice.
	Send(ctx context.Context, from, peer, body, opt string) error
}

// ConnInfo describes a connection for the routing page.
type ConnInfo struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Options []Option `json:"options,omitempty"` // what a rule's opt can be (for SMS: the phones)
}

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// optioner is a Conn with choices for its rules.
type optioner interface{ Options() []Option }

// filer is a Conn that knows the one name the conversations with a peer are filed under, however its address was written
// (bob@example.org and bob=example.org are one person).
type filer interface{ Peer(peer string) string }

// Private is a connection that keeps its conversations to itself (the owner's agents): nothing of it is in the chat history
// (it has its own), the chat frame does not list it or write to it, and no rule leads to it. A login writes to "<id>.<peer>", and what comes back is for
// that login (ChatMessage.ToLogin). Which logins reach it is its own choice, so no kind of a login's list is asked for it.
type Private interface {
	// Reached says whether a login may write to a peer, and still take what came from it.
	Reached(login, peer string) bool
}

func private(c Conn) bool { _, ok := c.(Private); return ok }

// Hub holds the connections and routes between them.
type Hub struct {
	St     *store.Store
	notify []func() // the fronts, told when a message landed in the inbox (they deliver at once instead of at their next tick)
	listen []func(kind, conn, peer string)

	mu    sync.RWMutex
	conns map[string]Conn
}

func NewHub(st *store.Store) *Hub {
	h := &Hub{St: st, conns: map[string]Conn{}}
	h.Add(&SMS{St: st})
	h.Add(&Devices{St: st})
	return h
}

// hubbed is a connection that needs the hub for what arrives on it.
type hubbed interface{ SetHub(*Hub) }

// Add registers a connection (replacing one with the same id).
func (h *Hub) Add(c Conn) {
	if hc, ok := c.(hubbed); ok {
		hc.SetHub(h)
	}
	h.mu.Lock()
	h.conns[c.ID()] = c
	h.mu.Unlock()
}

// Remove drops a connection (its account was removed). Rules that name it stop matching anything until it is back.
func (h *Hub) Remove(id string) {
	h.mu.Lock()
	delete(h.conns, id)
	h.mu.Unlock()
}

func (h *Hub) conn(id string) Conn {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.conns[id]
}

// Conns lists the connections, SMS and your devices first, without the private ones.
func (h *Hub) Conns() []ConnInfo {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := []ConnInfo{}
	for _, c := range h.conns {
		if private(c) {
			continue
		}
		i := ConnInfo{ID: c.ID(), Label: c.Label()}
		if o, ok := c.(optioner); ok {
			i.Options = o.Options()
		}
		out = append(out, i)
	}
	rank := map[string]int{"sms": 0, "sip": 1}
	sort.Slice(out, func(a, b int) bool {
		ra, oka := rank[out[a].ID]
		rb, okb := rank[out[b].ID]
		if oka != okb {
			return oka
		}
		if oka {
			return ra < rb
		}
		return out[a].ID < out[b].ID
	})
	return out
}

// IsNumber tells a phone number (+49 171 5550100) from any other address.
func IsNumber(a string) bool {
	a = strings.TrimPrefix(a, "tel:")
	digits := 0
	for _, r := range a {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '+' || r == '-' || r == '(' || r == ')' || r == '.' || r == ' ':
		default:
			return false
		}
	}
	return digits > 0
}

// Route picks the connection for an address: the first of your rules that matches, else the built-in defaults (a number goes out
// as SMS, a login to that device, "<id>.<peer>" to a private connection). It returns the connection, the address as that connection names it and the rule's option.
func (h *Hub) Route(addr string) (Conn, string, string, error) {
	for _, r := range h.St.ChatRoutes() {
		peer := ""
		switch {
		case r.Kind == "number" && IsNumber(addr):
			peer = addr
		case r.Kind == "prefix" && strings.HasPrefix(strings.ToLower(addr), strings.ToLower(r.Value)) && len(addr) > len(r.Value):
			peer = addr[len(r.Value):]
		default:
			continue
		}
		c := h.conn(r.Conn)
		if c == nil {
			return nil, "", "", ErrUnavailable // the rule names a connection that is not set up (any more)
		}
		if private(c) {
			continue // no rule leads there: one for numbers would send it every text message
		}
		return c, peer, r.Opt, nil
	}
	if IsNumber(addr) {
		return h.conn("sms"), addr, "", nil
	}
	if h.St.SIPUserHA1(strings.ToLower(addr)) != "" {
		return h.conn("sip"), strings.ToLower(addr), "", nil
	}
	if id, peer, ok := strings.Cut(strings.ToLower(addr), "."); ok && peer != "" {
		if c := h.conn(id); c != nil && private(c) {
			return c, peer, "", nil
		}
	}
	return nil, "", "", ErrNoRoute
}

// Send routes a message from one of your logins to an address, if the login may write there (package access).
func (h *Hub) Send(ctx context.Context, from, addr, body string) error {
	c, peer, opt, err := h.Route(addr)
	if err != nil {
		return err
	}
	if c != nil && c.ID() != "sip" && !private(c) { // between your own devices is always open
		if no := h.St.LoginAccess(from).CheckLogin(access.ConnKind(c.ID()), access.Change); no != nil {
			return no
		}
	}
	return h.send(ctx, c, from, peer, body, opt)
}

// SendTo answers in a conversation as the history names it (connection and peer), whatever the rules say now.
func (h *Hub) SendTo(ctx context.Context, from, conn, peer, body string) error {
	c := h.conn(conn)
	if c == nil || private(c) {
		return ErrUnavailable
	}
	return h.send(ctx, c, from, peer, body, "")
}

// ErrReadOnly is why nothing goes out over a connected account that was set to read only.
var ErrReadOnly = &access.Refusal{Msg: "This account is read only. You can change that in Settings, Connections."}

// ReadOnly says whether a connection's account was set to read only. A connection is named "<kind>:<account id>".
func (h *Hub) ReadOnly(conn string) bool {
	_, id, ok := strings.Cut(conn, ":")
	if !ok {
		return false
	}
	a, ok := h.St.Account(id)
	return ok && a.Access == access.Read
}

// Waiting is what a login hasn't taken yet and may read, oldest first. What came over a connection it may not read is passed
// over: it doesn't arrive later either.
func (h *Hub) Waiting(login string) []store.ChatMessage {
	l := h.St.LoginAccess(login)
	out := []store.ChatMessage{}
	for _, m := range h.St.ChatFor(login) {
		if !h.mayRead(login, l, m) {
			if len(out) == 0 { // what was taken is a mark in the order of the inbox: only from its start
				h.St.ChatTaken(login, m.ID)
			}
			continue
		}
		out = append(out, m)
	}
	return out
}

// MayTake says whether a login may (still) read a message of its inbox.
func (h *Hub) MayTake(login string, m store.ChatMessage) bool {
	return h.mayRead(login, h.St.LoginAccess(login), m)
}

func (h *Hub) mayRead(login string, l access.List, m store.ChatMessage) bool {
	if p, ok := h.conn(m.Conn).(Private); ok {
		return p.Reached(login, m.Peer)
	}
	return m.Conn == "sip" || l.Allows(access.ConnKind(m.Conn), access.Read)
}

func (h *Hub) send(ctx context.Context, c Conn, from, peer, body, opt string) error {
	if h.ReadOnly(c.ID()) {
		return ErrReadOnly
	}
	if err := c.Send(ctx, from, peer, body, opt); err != nil {
		return err
	}
	if c.ID() != "sip" && c.ID() != "sms" && !private(c) { // the history of conversations (SMS keeps its own, devices are not chats)
		peer = h.Filed(c.ID(), peer)
		h.St.ChatLog(store.ChatLine{Conn: c.ID(), Peer: peer, Dir: "out", Body: body, Via: from})
		h.changed(c.ID(), peer, "new")
	}
	if c.ID() == "sip" { // between your devices: the message is in the inbox already
		h.notifyAll()
	}
	return nil
}

// Filed is the peer a conversation is filed under in the history: what arrives from someone and what is written to them
// belong to one conversation, however the address was written.
func (h *Hub) Filed(conn, peer string) string {
	if f, ok := h.conn(conn).(filer); ok {
		return f.Peer(peer)
	}
	return peer
}

// Address is how your devices write a peer of a connection, so that answering it routes back to the same connection: a phone
// number stays a number when numbers go there, a prefix rule puts its prefix in front.
func (h *Hub) Address(conn, peer string) string {
	if conn == "sip" {
		return peer
	}
	if c := h.conn(conn); c != nil && private(c) {
		return conn + "." + peer
	}
	for _, r := range h.St.ChatRoutes() {
		if r.Conn != conn {
			continue
		}
		if r.Kind == "number" && IsNumber(peer) {
			return peer
		}
		if r.Kind == "prefix" {
			return r.Value + peer
		}
	}
	if conn == "sms" && IsNumber(peer) {
		return peer
	}
	return conn + "." + peer // no rule leads there yet: still unique, and a prefix rule with it makes it answerable
}

// In records a message that arrived on a connection and tells the fronts.
func (h *Hub) In(m store.ChatMessage) error {
	if err := h.St.ChatIn(m); err != nil {
		return err
	}
	if c := h.conn(m.Conn); m.Conn != "sip" && m.Conn != "sms" && !(c != nil && private(c)) {
		h.St.ChatLog(store.ChatLine{Conn: m.Conn, Peer: m.Peer, PeerName: m.PeerName, Dir: "in", Body: m.Body, TS: m.TS})
		h.changed(m.Conn, m.Peer, "new")
	}
	h.notifyAll()
	return nil
}

// OnChange adds a listener for the conversation history: kind "new" (a message either way) or "read", for the
// conversation (connection, peer). Call it before the hub is in use.
func (h *Hub) OnChange(f func(kind, conn, peer string)) { h.listen = append(h.listen, f) }

func (h *Hub) changed(conn, peer, kind string) {
	for _, f := range h.listen {
		f(kind, conn, peer)
	}
}

// Read marks a conversation read, everywhere.
func (h *Hub) Read(conn, peer string) error {
	if ch, err := h.St.ChatRead(conn, peer); err != nil || !ch {
		return err
	}
	h.changed(conn, peer, "read")
	return nil
}

// OnIn adds a front to tell when a message landed in the inbox; call it before the hub is in use.
func (h *Hub) OnIn(f func()) { h.notify = append(h.notify, f) }

func (h *Hub) notifyAll() {
	for _, f := range h.notify {
		f()
	}
}

// Run keeps the connections that poll (SMS) feeding the inbox until ctx ends.
func (h *Hub) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		h.mu.RLock()
		var ps []poller
		for _, c := range h.conns {
			if p, ok := c.(poller); ok {
				ps = append(ps, p)
			}
		}
		h.mu.RUnlock()
		for _, p := range ps {
			p.Poll(h)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

type poller interface{ Poll(h *Hub) }

// ---- SMS through your phones

// SMS sends through one of your phones (docs/sms.md) and brings what they receive into the inbox.
type SMS struct{ St *store.Store }

func (*SMS) ID() string    { return "sms" }
func (*SMS) Label() string { return "SMS through your phones" }

func (s *SMS) Options() []Option {
	out := []Option{{Value: "", Label: "The phone that has the conversation"}}
	for _, d := range s.St.SMSDevices() {
		if d.Off {
			continue
		}
		l := d.Name
		if l == "" {
			l = d.Device
		}
		out = append(out, Option{Value: d.Device, Label: l})
	}
	return out
}

func (s *SMS) Send(_ context.Context, _, peer, body, opt string) error {
	dev := opt
	if dev == "" {
		dev = s.St.SMSRoute(peer)
	}
	if dev == "" || !s.St.SMSOpen(dev) {
		return ErrUnavailable
	}
	_, err := s.St.SMSQueue(dev, peer, body)
	return err
}

const smsCursor = "chat.sms_cursor"

// Poll copies newly received SMS into the inbox. On a fresh server it starts after the newest SMS: old ones are not replayed.
func (s *SMS) Poll(h *Hub) {
	cur := s.St.Setting(smsCursor)
	if cur == "" {
		s.St.SetSetting(smsCursor, itoa(s.St.SMSMaxID()))
		return
	}
	for _, m := range s.St.SMSReceivedAfter(atoi(cur)) {
		if h.In(store.ChatMessage{Conn: "sms", Peer: strings.ReplaceAll(m.Number, " ", ""), PeerName: m.Number, Body: m.Body, TS: m.TS}) != nil {
			return
		}
		s.St.SetSetting(smsCursor, itoa(m.ID))
	}
}

// ---- your own devices

// Devices carries messages between your SIP logins.
type Devices struct{ St *store.Store }

func (*Devices) ID() string    { return "sip" }
func (*Devices) Label() string { return "Your devices" }

func (d *Devices) Send(_ context.Context, from, peer, body, _ string) error {
	peer = strings.ToLower(peer)
	if d.St.SIPUserHA1(peer) == "" {
		return ErrNoRoute
	}
	return d.St.ChatIn(store.ChatMessage{Conn: "sip", Peer: from, PeerName: from, ToLogin: peer, Body: body})
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func atoi(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }
