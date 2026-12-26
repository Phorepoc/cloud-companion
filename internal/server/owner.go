// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"sync"

	"github.com/phorepoc/cloud-companion/internal/proto"
)

// feed is what waits to be sent to one connection. A connection that does not take its events holds nobody else up.
type feed struct {
	mu   sync.Mutex
	wait []proto.Push
	on   bool // somebody is sending
}

const feedMost = 1000 // events that wait; a connection that is further behind reads all anew ("again")

// PublishOwner pushes an event to the owner's own connections that sync the topic, and to no other paired device, whatever it asks to
// sync. It does not wait, and each connection gets its events in order. One that fell behind gets "again" in place of what it missed.
func (s *Server) PublishOwner(topic, kind string, data map[string]any) {
	ev := proto.Push{T: proto.TEvent, Topic: topic, Kind: kind, Data: data}
	s.reg.mu.Lock()
	defer s.reg.mu.Unlock()
	for _, ses := range s.reg.live {
		if ses.nd.has(syncOf, topic) && ses.hears(topic, data) {
			ses.own.push(ses.c, ev)
		}
	}
}

func (f *feed) push(c *conn, ev proto.Push) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.wait = append(f.wait, ev); len(f.wait) > feedMost {
		f.wait = []proto.Push{{T: proto.TEvent, Topic: ev.Topic, Kind: "again"}}
	}
	if !f.on {
		f.on = true
		go f.send(c)
	}
}

func (f *feed) send(c *conn) {
	for {
		f.mu.Lock()
		if len(f.wait) == 0 {
			f.on = false
			f.mu.Unlock()
			return
		}
		ev := f.wait[0]
		f.wait = f.wait[1:]
		f.mu.Unlock()
		if c.send(ev) != nil { // the connection is gone
			f.mu.Lock()
			f.wait = nil
			f.mu.Unlock()
		}
	}
}
