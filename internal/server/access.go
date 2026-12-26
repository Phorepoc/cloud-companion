// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/proto"
	"github.com/phorepoc/cloud-companion/internal/store"
)

// What each device may do is package access' table; here it is asked, for the frames, the events and the commands of a live
// session, and a change of a device's list takes effect.

// may is what this session's device may do now.
func (s *session) may() access.List {
	if l := s.list.Load(); l != nil {
		return *l
	}
	return access.List{}
}

// needOf is what a frame needs, by its type and, where it has operations, by its operation.
func needOf(t string, raw []byte) access.Need {
	var h struct {
		Op   string `cbor:"op"`
		Conn string `cbor:"conn"`
	}
	switch t {
	case proto.THub:
		proto.Decode(raw, &h)
		return access.HubOps[h.Op]
	case proto.TChat:
		proto.Decode(raw, &h)
		return access.ChatOp(h.Op, h.Conn)
	}
	return access.Frames[t]
}

// refuse answers a request the device's list doesn't allow, in the answer its sender waits for.
func (s *session) refuse(t string, raw []byte, r *access.Refusal) error {
	s.log.Info("refused", "type", t, "why", r.Msg)
	return s.c.send(errorFor(t, raw, r.Msg, access.Code))
}

// errorFor is an error in the answer to a frame of this type: one that carries the request's id, or a plain error.
func errorFor(t string, raw []byte, msg, code string) any {
	var h struct {
		ID int `cbor:"id"`
	}
	proto.Decode(raw, &h)
	switch t {
	case proto.THub:
		return proto.HubRes{T: proto.THubRes, ID: h.ID, Err: msg, Code: code}
	case proto.TChat:
		return proto.ChatRes{T: proto.TChatRes, ID: h.ID, Err: msg, Code: code}
	case proto.TSMS:
		return proto.SMSSyncRes{T: proto.TSMSRes, ID: h.ID, Err: msg, Code: code}
	case proto.TSMSHistory:
		return proto.SMSHistoryRes{T: proto.TSMSHistoryRes, ID: h.ID, Err: msg, Code: code, Messages: []proto.SMSStored{}}
	case proto.TCmd:
		return proto.CmdRes{T: proto.TCmdRes, ID: h.ID, Err: msg, Code: code}
	}
	return proto.Error{T: proto.TError, Msg: msg, Code: code}
}

// reply sends the answer to the frame being handled, unless what it needed was switched off while it was worked on.
func (s *session) reply(v any) error {
	if r := s.now.need.Check(s.may()); r != nil {
		return s.refuse(s.now.t, s.now.raw, r)
	}
	return s.c.send(v)
}

// view sends something of the cloud browser's, which stops the moment the browser is off for the device.
func (s *session) view(v any) error {
	if r := s.may().Check(access.Browser, access.On); r != nil {
		return r
	}
	return s.c.send(v)
}

// errorFrame is an error as a frame, with its code when it is a refusal.
func errorFrame(err error) proto.Error {
	e := proto.Error{T: proto.TError, Msg: err.Error()}
	var r *access.Refusal
	if errors.As(err, &r) {
		e.Code = access.Code
	}
	return e
}

// hears says whether the device may know of an event.
func (s *session) hears(topic string, data map[string]any) bool {
	if topic == "nodes" && data["dev"] == s.dev {
		return true
	}
	n, ok := access.Topics[topic]
	return ok && n.Check(s.may()) == nil
}

// setAccess takes a new list: the device is told, its cloud browser stops if that was switched off.
func (s *session) setAccess(l access.List) {
	old := s.list.Swap(&l)
	if old != nil && old.Same(l) {
		return
	}
	go func() { // not here: a phone that takes nothing any more must not hold up the change for the others
		s.tell.Lock()
		defer s.tell.Unlock()
		now := s.may() // of two changes at once, the later one is told last
		s.c.send(proto.Access{T: proto.TAccess, Manage: now.Manage, Access: now.Map()})
	}()
	if !l.Allows(access.Browser, access.On) {
		s.dropBrowser()
	}
}

// browserCtx is what everything of the cloud browser runs under; dropBrowser ends it, and the next page starts a new one.
func (s *session) browserCtx(ctx context.Context) context.Context {
	s.bmu.Lock()
	defer s.bmu.Unlock()
	if s.bctx == nil || s.bctx.Err() != nil {
		s.bctx, s.bstop = context.WithCancel(ctx)
	}
	return s.bctx
}

// dropBrowser stops what the browser is doing for this device and has the session's loop close its tabs.
func (s *session) dropBrowser() {
	s.bmu.Lock()
	if s.bstop != nil {
		s.bstop()
	}
	s.bmu.Unlock()
	select {
	case s.drop <- struct{}{}:
	default: // due already
	}
}

// closeTabs closes the device's tabs, in the session's own loop.
func (s *session) closeTabs() {
	if s.may().Allows(access.Browser, access.On) {
		return // on again before the loop came to it
	}
	for _, t := range s.tabs {
		if t.br != nil {
			t.br.Close()
		}
	}
	s.tabs, s.tab, s.active = nil, nil, 0
	s.pubMu.Lock()
	s.pub = nil
	s.pubMu.Unlock()
}

// ErrLastManager is why the last device that can manage Cloud Companion keeps that, and stays signed in.
var ErrLastManager = errors.New("This is the last device that can manage Cloud Companion. Let another device manage it first, or add a passkey or a password in Settings, Security, to sign in with.") //nolint:staticcheck // shown to the user as it is

// lastManager refuses what would leave nobody who can manage the server. A sign-in with a passkey or a password is a way back
// (WayBack); so is the command line, which doesn't come through here.
func (s *Server) lastManager(dev string) error {
	if s.Store.LastManager(dev) && (s.WayBack == nil || !s.WayBack()) {
		return ErrLastManager
	}
	return nil
}

// SetAccess changes what a device may do, at once: for its open connections, what runs for them and the tickets it was given.
func (s *Server) SetAccess(dev string, l access.List) error {
	if err := s.setAccess(dev, l); err != nil {
		return err
	}
	s.Publish("", "nodes", "changed", map[string]any{"dev": dev})
	return nil
}

func (s *Server) setAccess(dev string, l access.List) error {
	s.accessMu.Lock()
	defer s.accessMu.Unlock()
	if _, err := s.Store.Access(dev); err != nil {
		return err
	}
	if !l.Manage {
		if err := s.lastManager(dev); err != nil {
			return err
		}
	}
	if err := s.Store.SetAccess(dev, l); err != nil {
		return err
	}
	s.apply(dev, l)
	return nil
}

// Revoke signs a device out, at once.
func (s *Server) Revoke(dev string) error {
	s.accessMu.Lock()
	defer s.accessMu.Unlock()
	if err := s.lastManager(dev); err != nil {
		return err
	}
	if err := s.Store.Revoke(dev); err != nil {
		return err
	}
	s.signedOut(dev)
	return nil
}

func (s *Server) signedOut(dev string) {
	s.kick(dev)
	s.Live.End(dev)
	if s.OnAccess != nil {
		s.OnAccess(dev, access.List{})
	}
}

// apply brings what a device has open in line with its list.
func (s *Server) apply(dev string, l access.List) {
	for _, ses := range s.sessionsOf(dev) {
		ses.setAccess(l)
	}
	s.Live.Apply(dev, l)
	if s.OnAccess != nil {
		s.OnAccess(dev, l)
	}
}

func (s *Server) sessionsOf(dev string) []*session {
	s.reg.mu.Lock()
	defer s.reg.mu.Unlock()
	var out []*session
	for _, ses := range s.reg.live {
		if ses.dev == dev {
			out = append(out, ses)
		}
	}
	return out
}

// Hold notes what goes on for a device and outlives its request, an agent's answer: cut is called, once at most, when the device's
// list stops allowing it or the device is signed out. ok says whether the list allows it now. done is called when it is over.
func (s *Server) Hold(dev string, may func(access.List) bool, cut func()) (done func(), ok bool) {
	done = s.Live.Start(dev, may, cut) // noted first and looked at after: a change in between cuts it, or is seen
	l, err := s.Store.Access(dev)
	s.Watch()
	return done, err == nil && may(l)
}

// Watch looks for changes made by another process (`phecloud revoke`), which can only write them in the database. It looks while
// somebody is connected, or has something running.
func (s *Server) Watch() { s.watchAccess(5 * time.Second) }

func (s *Server) watchAccess(every time.Duration) {
	s.reg.mu.Lock()
	defer s.reg.mu.Unlock()
	if s.reg.on {
		return
	}
	s.reg.on = true
	go func() {
		for {
			time.Sleep(every)
			live := map[string]bool{}
			for _, d := range s.Live.Who() {
				live[d] = true
			}
			s.reg.mu.Lock()
			for _, ses := range s.reg.live {
				live[ses.dev] = true
			}
			if len(live) == 0 {
				s.reg.on = false
				s.reg.mu.Unlock()
				return
			}
			s.reg.mu.Unlock()
			for dev := range live {
				s.look(dev)
			}
		}
	}()
}

// look compares what a device has open with what the database says now.
func (s *Server) look(dev string) {
	s.accessMu.Lock()
	defer s.accessMu.Unlock()
	if name, ok := strings.CutPrefix(dev, access.LoginPrefix); ok {
		s.Live.Apply(dev, s.Store.LoginAccess(name)) // nothing, for one that was removed
		return
	}
	switch l, err := s.Store.Access(dev); {
	case errors.Is(err, store.ErrUnknown):
		s.signedOut(dev)
	case err == nil:
		for _, ses := range s.sessionsOf(dev) {
			if !ses.may().Same(l) {
				s.apply(dev, l)
				return
			}
		}
		s.Live.Apply(dev, l)
	}
}
