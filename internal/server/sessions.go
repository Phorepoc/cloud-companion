// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/proto"
)

// registry of the live sessions (connected devices): what the web app's "other devices" list shows, and how it reaches a tab of
// another device. A session's tabs live in that session only; the list is a snapshot the session publishes whenever its tab list
// changes, and an action on another device runs inside that device's own request loop (its ops channel), never from outside.
type registry struct {
	mu   sync.Mutex
	next int
	live map[int]*session
	on   bool // watchAccess runs (access.go)
}

func (s *Server) register(ses *session) {
	s.reg.mu.Lock()
	defer s.reg.mu.Unlock()
	if s.reg.live == nil {
		s.reg.live = map[int]*session{}
	}
	s.reg.next++
	ses.sid = s.reg.next
	s.reg.live[ses.sid] = ses
}

// kick disconnects every live session of a device that was just revoked: a signed-in phone that was lost must not keep working
// until it happens to reconnect. It is told why first, so the app can say so and forget its key.
func (s *Server) kick(dev string) {
	for _, ses := range s.sessionsOf(dev) {
		late := time.AfterFunc(kickWait, func() { ses.c.io.Close() }) // one that takes nothing any more is cut off all the same
		ses.c.send(proto.Error{T: proto.TError, Msg: proto.ErrRevoked})
		late.Stop()
		ses.c.io.Close()
	}
}

const kickWait = 2 * time.Second

func (s *Server) unregister(ses *session) {
	s.reg.mu.Lock()
	delete(s.reg.live, ses.sid)
	s.reg.mu.Unlock()
}

func (s *Server) sessionList(self *session) []proto.SessionInfo {
	s.reg.mu.Lock()
	defer s.reg.mu.Unlock()
	var out []proto.SessionInfo
	for sid, ses := range s.reg.live {
		if self.may().Reach(self.dev, ses.dev) != nil {
			continue
		}
		var tabs []proto.TabInfo
		if self.may().Allows(access.Browser, access.On) {
			ses.pubMu.Lock()
			tabs = append(tabs, ses.pub...)
			ses.pubMu.Unlock()
		}
		name := ses.devName
		if name == "" {
			name = ses.dev
		}
		out = append(out, proto.SessionInfo{SID: sid, Dev: ses.dev, Name: name, Self: ses == self, Tabs: tabs})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SID < out[j].SID })
	return out
}

// remote runs an action on another session: close a view, open a new tab with a URL (both need the cloud browser, here and there),
// or show it a page.
func (s *session) remote(raw []byte) error {
	var r proto.Remote
	if err := proto.Decode(raw, &r); err != nil {
		return err
	}
	s.srv.reg.mu.Lock()
	target := s.srv.reg.live[r.SID]
	s.srv.reg.mu.Unlock()
	if target == nil {
		return errors.New("that device is no longer connected")
	}
	if no := s.may().Reach(s.dev, target.dev); no != nil {
		return no
	}
	if r.Action == "send" {
		if r.URL == "" {
			return errors.New("there is no page to send")
		}
		from := s.devName
		if from == "" {
			from = s.dev
		}
		return target.c.send(proto.Sent{T: proto.TSent, URL: r.URL, Title: r.Title, From: from})
	}
	if no := s.may().Check(access.Browser, access.On); no != nil {
		return no
	}
	if !target.may().Allows(access.Browser, access.On) {
		return errors.New("that device has no cloud browser")
	}
	var op func(ctx context.Context) error
	switch r.Action {
	case "close":
		tr, _ := proto.Marshal(proto.Tab{T: proto.TTab, Action: "close", V: r.V})
		op = func(ctx context.Context) error { return target.dispatch(ctx, proto.TTab, tr) }
	case "open":
		if r.URL == "" {
			return errors.New("enter a web address")
		}
		url := r.URL
		op = func(ctx context.Context) error {
			// a new tab, unless the device shows a blank one (after its last tab was closed, say): that one is used, not left behind
			if t := target.tab; t == nil || (t.url != "" && t.url != "about:blank") {
				nt, _ := proto.Marshal(proto.Tab{T: proto.TTab, Action: "new"})
				if err := target.dispatch(ctx, proto.TTab, nt); err != nil {
					return err
				}
			}
			or, _ := proto.Marshal(proto.Open{T: proto.TOpen, V: target.active, URL: url, Width: 360})
			return target.dispatch(ctx, proto.TOpen, or)
		}
	default:
		return errors.New("unknown action")
	}
	select {
	case target.ops <- op:
		return nil
	default:
		return errors.New("that device is busy; try again")
	}
}
