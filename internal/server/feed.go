// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"sync"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/proto"
)

// feed is what waits to be sent to one connection. A connection that does not take its events holds nobody else up.
type feed struct {
	mu   sync.Mutex
	wait []waiting
	on   bool // somebody is sending
}

type waiting struct {
	ev  proto.Push
	may func() bool // whether the device may still know of it: its list can change while the event waits
}

const feedMost = 1000 // events that wait; a connection that is further behind reads all anew ("again")

// PublishInOrder pushes an event to every connection that syncs the topic. It does not wait, and each connection gets its events in
// order. One that fell behind gets "again" in place of what it missed. may, when it is given, says for whose list the event is, besides
// what the topic needs; it must not wait.
func (s *Server) PublishInOrder(topic, kind string, data map[string]any, may func(access.List) bool) {
	ev := proto.Push{T: proto.TEvent, Topic: topic, Kind: kind, Data: data}
	s.reg.mu.Lock()
	defer s.reg.mu.Unlock()
	for _, ses := range s.reg.live {
		ok := func() bool { return ses.hears(topic, data) && (may == nil || may(ses.may())) }
		if ses.nd.has(syncOf, topic) && ok() {
			ses.feed.push(ses.c, waiting{ev, ok}, func() bool { return ses.hears(topic, nil) })
		}
	}
}

// push has an event sent. hears is what "again" goes by: it stands for all that was dropped, not for this event, and tells nothing of it.
func (f *feed) push(c *conn, w waiting, hears func() bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.wait = append(f.wait, w); len(f.wait) > feedMost {
		f.wait = []waiting{{proto.Push{T: proto.TEvent, Topic: w.ev.Topic, Kind: "again"}, hears}}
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
		w := f.wait[0]
		f.wait = f.wait[1:]
		f.mu.Unlock()
		if w.may() && c.send(w.ev) != nil { // the connection is gone
			f.mu.Lock()
			f.wait = nil
			f.mu.Unlock()
		}
	}
}
