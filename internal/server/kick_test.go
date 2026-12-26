// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/proto"
	"github.com/phorepoc/cloud-companion/internal/store"
)

type closeIO struct {
	fakeIO
	closed bool
}

func (c *closeIO) Close() error { c.closed = true; return nil }

// A revoked device is disconnected at once, told why; the other devices stay connected.
func TestKickRevokedDevice(t *testing.T) {
	s := &Server{}
	lost, kept := &closeIO{}, &closeIO{}
	s.register(&session{dev: "lost", c: &conn{io: lost}})
	s.register(&session{dev: "kept", c: &conn{io: kept}})
	s.kick("lost")
	if !lost.closed || kept.closed {
		t.Fatalf("closed: lost %v, kept %v", lost.closed, kept.closed)
	}
	if e, ok := lost.sent[0].(proto.Error); !ok || e.Msg != proto.ErrRevoked {
		t.Errorf("not told why: %+v", lost.sent)
	}
}

// stuckIO is a phone that takes nothing any more: a write returns only when the connection is closed.
type stuckIO struct {
	fakeIO
	once sync.Once
	end  chan struct{}
}

func (c *stuckIO) Write(any) error { <-c.end; return context.Canceled }
func (c *stuckIO) Close() error    { c.once.Do(func() { close(c.end) }); return nil }

// `phecloud revoke` is another process: it writes in the database, and the server cuts the device off, also one that is stuck.
func TestRevokedByTheCommandLine(t *testing.T) {
	st := store.OpenTest(t)
	lost, _, _ := st.NewDevice("lost", access.Ordinary())
	kept, _, _ := st.NewDevice("kept", access.Ordinary())
	s := &Server{Store: st}
	a, b := &stuckIO{end: make(chan struct{})}, &stuckIO{end: make(chan struct{})}
	s.register(&session{dev: lost, c: &conn{io: a}})
	other := &session{dev: kept, c: &conn{io: b}}
	s.register(other)
	s.watchAccess(10 * time.Millisecond)
	s.watchAccess(10 * time.Millisecond) // once is enough
	if err := st.Revoke(lost); err != nil {
		t.Fatal(err)
	}
	select {
	case <-a.end:
	case <-time.After(20 * time.Second):
		t.Fatal("the revoked device is still connected")
	}
	select {
	case <-b.end:
		t.Fatal("the other device was cut off")
	case <-time.After(100 * time.Millisecond):
	}
	// it stops looking when nobody is connected
	s.reg.mu.Lock()
	clear(s.reg.live)
	s.reg.mu.Unlock()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		s.reg.mu.Lock()
		on := s.reg.on
		s.reg.mu.Unlock()
		if !on {
			return
		}
		if time.Now().After(end) {
			t.Fatal("it still looks with nobody connected")
		}
	}
}

// A device without access to the other devices sees and drives only its own windows.
func TestOtherDevicesNeedAccess(t *testing.T) {
	s := &Server{Store: store.OpenTest(t)}
	laptop := (&session{srv: s, dev: "laptop", c: &conn{io: &closeIO{}}, ops: make(chan func(ctx context.Context) error, 4)}).with(access.Everything())
	phone := (&session{srv: s, dev: "phone", c: &conn{io: &closeIO{}}, ops: make(chan func(ctx context.Context) error, 4)}).with(access.Ordinary())
	second := (&session{srv: s, dev: "phone", c: &conn{io: &closeIO{}}, ops: make(chan func(ctx context.Context) error, 4)}).with(access.Ordinary())
	for _, x := range []*session{laptop, phone, second} {
		s.register(x)
	}
	devs := func(l []proto.SessionInfo) (out []string) {
		for _, i := range l {
			out = append(out, i.Dev)
		}
		return out
	}
	if got := devs(s.sessionList(phone)); len(got) != 2 || got[0] != "phone" || got[1] != "phone" {
		t.Errorf("the phone sees %v", got)
	}
	if got := devs(s.sessionList(laptop)); len(got) != 3 {
		t.Errorf("the laptop sees %v", got)
	}
	open := func(from, to *session) error {
		raw, _ := proto.Marshal(proto.Remote{T: proto.TRemote, SID: to.sid, Action: "open", URL: "https://example.com"})
		return from.dispatchNow(proto.TRemote, raw)
	}
	if err := open(phone, laptop); err == nil {
		t.Error("the phone opened a page in the laptop's browser")
	}
	if err := open(phone, second); err != nil {
		t.Errorf("the phone could not reach its own other window: %v", err)
	}
	if err := open(laptop, phone); err != nil {
		t.Errorf("the laptop could not reach the phone: %v", err)
	}
}
