// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package server is the phone-protocol endpoint: auth by paired device key, then a cloud-browser session. The same CBOR
// frames travel over a length-prefixed TCP/TLS connection (phones) or binary WebSocket messages (the web app).
package server

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/browser"
	"github.com/phorepoc/cloud-companion/internal/chat"
	"github.com/phorepoc/cloud-companion/internal/davhub"
	"github.com/phorepoc/cloud-companion/internal/proto"
	"github.com/phorepoc/cloud-companion/internal/store"
)

// Features are advertised in the welcome frame. "tall": a window may be as tall as a phone's screen in its own pixels (clampViewport), where
// servers before it stopped at 1600. "openzoom": Open carries the scale, so that a page is not drawn at 100% first and again at the scale.
// "mailfiles": a message's files are listed, read (GET /phe/mail/file) and sent (POST /phe/mail/upload, mail.send's files);
// "mailpics": mail.read puts a message's pictures in its formatted view when asked (Hub.Pics).
// "beat": the server keeps an idle connection alive at the pace its device asks for (beat.go).
// "push": the server takes other apps' messages for a phone at addresses of their own (unifiedpush.go).
// "access": Welcome says what the device may do (manage, access), an access frame when that changes (docs/access.md).
// "chatpage": a chat is read from its end and further back, and the chat connections are listed (chat.go).
// "agents": the owner's agents and the conversations with them (GET /phe/agents, topic "agents"; docs/agents.md).
// "newssummary": an agent sums up the feeds (GET /phe/feeds/summary, event feeds/summary; docs/feeds.md).
// "linkcheck": whether a link's site is on a list of harmful ones (POST /phe/linkcheck/check; docs/links.md).
// "phonebackup": a phone keeps its backup here, with a login of its own (GET /phe/phone-backups, /backup/; docs/phone-backup.md).
var Features = []string{"zoom", "tabs", "viewport", "tall", "openzoom", "mailfiles", "mailpics", "beat", "push", "chatpage", "access", "agents", "newssummary", "linkcheck", "phonebackup"}

type Server struct {
	Store   *store.Store
	Browser browser.Factory
	Log     *slog.Logger
	Hub     *davhub.Client // the personal hub (contacts, calendar); nil when not configured
	Sender  MailSender     // connected mail accounts that can relay outgoing mail; nil when there are none
	Chat    *chat.Hub      // the chat connections and their routing (docs/messaging.md)
	// WayBack says whether the owner can sign in without a device that can manage (a passkey, a password): package webui sets it
	WayBack func() bool
	// OnAccess hears of every change of what a device may do, the empty list when it was signed out (package webui)
	OnAccess func(dev string, l access.List)
	Live     access.Live // what devices have running outside their connection here: downloads, uploads, the browser's stream
	accessMu sync.Mutex  // one change of the lists at a time
	reg      registry
	mailMu   sync.Mutex
	// push for other apps: messages per address, and requests to addresses that do not exist, in the last minute
	pushRate, pushMiss window
	mailNow            chan struct{} // a nudge for WatchMail: look now (mail.go)
	cmds               cmdTable
	fails              authFails
}

// MailSender relays mail through a connected account's own SMTP server and files the copy in that account's Sent folder
// (connectors.Manager).
type MailSender interface {
	MailAccounts() []proto.MailAccount
	SendAs(account string, to []string, subject, body string) error
}

func MAC(key, nonce []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(nonce)
	m.Write([]byte("phecloud-v1"))
	return m.Sum(nil)
}

// FrameIO is one connection's frame transport.
type FrameIO interface {
	Read() (typ string, raw []byte, err error)
	Write(v any) error
	Close() error
}

type tcpIO struct {
	nc net.Conn
	r  *bufio.Reader
}

func (t *tcpIO) Read() (string, []byte, error) { return proto.Read(t.r) }
func (t *tcpIO) Write(v any) error             { _, err := proto.Write(t.nc, v); return err }
func (t *tcpIO) Close() error                  { return t.nc.Close() }

func (s *Server) Serve(ln net.Listener) error {
	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}
		go s.ServeConn(&tcpIO{nc: c, r: bufio.NewReader(c)}, c.RemoteAddr().String())
	}
}

type conn struct {
	io FrameIO
	mu sync.Mutex
}

func (c *conn) send(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.io.Write(v)
}

// ServeConn runs one connection to its end: challenge, pairing/auth, then requests.
func (s *Server) ServeConn(fio FrameIO, remote string) {
	defer fio.Close()
	log := s.Log.With("peer", remote)
	c := &conn{io: fio}

	nonce := make([]byte, 16)
	rand.Read(nonce)
	if c.send(proto.Challenge{T: proto.TChallenge, Proto: proto.Version, Nonce: nonce}) != nil {
		return
	}
	if s.fails.blocked(remote) { // too many failed sign-ins or pairings from this address in the last minute
		c.send(proto.Error{T: proto.TError, Msg: "too many failed attempts, wait a minute"})
		return
	}
	authTimer := time.AfterFunc(20*time.Second, func() { fio.Close() })
	dev, list, err := s.auth(c, fio, nonce)
	authTimer.Stop()
	if err != nil {
		log.Warn("auth failed", "err", err)
		s.fails.add(remote)
		c.send(proto.Error{T: proto.TError, Msg: err.Error()})
		return
	}
	log = log.With("dev", dev)
	log.Info("device connected", "manage", list.Manage)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ses := &session{srv: s, c: c, log: log, dev: dev, done: make(chan struct{}), dialogs: map[int]chan dialogAnswer{}, ops: make(chan func(ctx context.Context) error, 4),
		pace: make(chan int, 1), drop: make(chan struct{}, 1)}
	ses.list.Store(&list)
	ses.devName = s.Store.DeviceName(dev)
	s.register(ses)
	defer s.unregister(ses)
	s.look(dev) // a change since the sign-in, before the session was there to be told
	s.Watch()
	defer func() { ses.close(); log.Info("device views closed") }()

	reqs := make(chan frameMsg, reqQueue)
	ses.queued = func() int { return len(reqs) }
	go ses.beats(ctx, func() { fio.Close() })
	go func() {
		defer close(reqs)
		if err := readFrames(ctx, fio, c, ses, reqs); err != nil {
			log.Info("disconnected", "err", err)
			cancel()
		}
	}()
	for {
		select {
		case m, ok := <-reqs:
			if !ok {
				return
			}
			if err := ses.dispatch(ctx, m.t, m.raw); err != nil {
				if ctx.Err() != nil {
					return
				}
				log.Warn("request failed", "type", m.t, "err", err)
				c.send(errorFrame(err))
			}
		case <-ses.drop: // the cloud browser was switched off for this device
			ses.closeTabs()
		case op := <-ses.ops: // another device asked this one to close a tab or open a page
			if err := op(ctx); err != nil {
				log.Warn("remote action failed", "err", err)
			}
		}
	}
}

// frameMsg is a frame as it was read: its type and its bytes.
type frameMsg struct {
	t   string
	raw []byte
}

// reqQueue is how many requests may wait for the one being handled. The reading stops when that many wait (the sender is then
// held back by the connection itself), and with it the answers readFrames gives: far more than typing or scrolling ahead of
// a slow page puts there.
const reqQueue = 1024

// readFrames reads a connection's frames, in order, into reqs for the loop that handles them one at a time, until reading
// fails (the error) or ctx ends (nil). That loop can be held for a long time by one request: a page that loads slowly, a
// page dialog nobody has answered yet. Two kinds of frame must not wait behind it and are answered here:
//   - a dialog's reply, which is what such a request waits for;
//   - a beat (beat.go): it says the device is there, whatever else waits;
//   - a ping: its answer tells the other side that the connection is alive, and the web app closes a connection that does
//     not answer within seconds (web/src/cloud.ts). The pong is written by a goroutine of its own, so a writer that is
//     stuck (the other side reads nothing) holds back neither the reading nor a dialog's reply; pings that arrive while a
//     pong is still to be written are answered by that one.
func readFrames(ctx context.Context, fio FrameIO, c *conn, ses *session, reqs chan<- frameMsg) error {
	pong := make(chan struct{}, 1)
	go func() {
		for {
			select {
			case <-pong:
				c.send(proto.Header{T: proto.TPong})
			case <-ctx.Done():
				return
			}
		}
	}()
	for {
		t, raw, err := fio.Read()
		if err != nil {
			return err
		}
		ses.heard.Store(time.Now().UnixNano())
		switch t {
		case proto.TBeat:
			ses.beat(raw)
			continue
		case proto.TDialogReply:
			ses.dialogReply(raw)
			continue
		case proto.TPing:
			select {
			case pong <- struct{}{}:
			default:
			}
			continue
		}
		select {
		case reqs <- frameMsg{t, raw}:
		case <-ctx.Done():
			return nil
		}
	}
}

func (s *Server) auth(c *conn, fio FrameIO, nonce []byte) (string, access.List, error) {
	t, raw, err := fio.Read()
	if err != nil {
		return "", access.List{}, err
	}
	switch t {
	case proto.TPair:
		var p proto.Pair
		if err := proto.Decode(raw, &p); err != nil {
			return "", access.List{}, err
		}
		id, key, l, err := s.Store.Pair(p.Code, p.Name)
		if err != nil {
			time.Sleep(time.Second) // slow down guessing
			return "", access.List{}, err
		}
		return id, l, c.send(proto.Welcome{T: proto.TWelcome, Dev: id, Key: key, Server: "phecloud", Manage: l.Manage, Admin: l.Manage, Access: l.Map(), Features: Features})
	case proto.THello:
		var h proto.Hello
		if err := proto.Decode(raw, &h); err != nil {
			return "", access.List{}, err
		}
		key, l, err := s.Store.Key(h.Dev)
		if err != nil || !hmac.Equal(h.Mac, MAC(key, nonce)) {
			time.Sleep(time.Second)
			return "", access.List{}, store.ErrUnknown
		}
		return h.Dev, l, c.send(proto.Welcome{T: proto.TWelcome, Dev: h.Dev, Server: "phecloud", Manage: l.Manage, Admin: l.Manage, Access: l.Map(), Features: Features})
	}
	return "", access.List{}, store.ErrUnknown
}
