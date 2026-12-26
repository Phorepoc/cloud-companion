// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/proto"
)

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it never came to: " + what)
		}
	}
}

// Every device that syncs the topic gets its events in order; one that does not sync it gets none.
func TestPublishInOrder(t *testing.T) {
	r := newNodeRig(t)
	laptop, laptopIO := r.device("laptop", true)
	phone, phoneIO := r.device("phone", false)
	_, silentIO := r.device("tablet", true)
	for _, s := range []*session{laptop, phone} {
		send(t, s, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"agents"}})
	}
	quiet := count[proto.Push](silentIO)
	before := []int{count[proto.Push](laptopIO), count[proto.Push](phoneIO)}
	for i := range 200 {
		r.srv.PublishInOrder("agents", "text", map[string]any{"n": i}, nil)
	}
	for i, io := range []*syncIO{laptopIO, phoneIO} {
		eventually(t, "all events", func() bool { return count[proto.Push](io) == before[i]+200 })
		n := 0
		for _, f := range io.frames() {
			if p, ok := f.(proto.Push); ok && p.Kind == "text" {
				if p.Data["n"] != n {
					t.Fatalf("event %v came at %d", p.Data["n"], n)
				}
				n++
			}
		}
	}
	if count[proto.Push](silentIO) != quiet {
		t.Fatal("a device got what it did not ask for")
	}
}

// What waits for a device whose list changes meanwhile isn't sent to it.
func TestAnEventThatWaitsGoesByTheListOfNow(t *testing.T) {
	r := newAccessNode(t)
	d, _ := r.as("phone", access.Ordinary())
	slow := &slowIO{hold: make(chan struct{})}
	d.c = &conn{io: slow}
	for i := range 5 {
		r.srv.PublishInOrder("agents", "text", map[string]any{"n": i}, nil)
	}
	off := access.Ordinary()
	delete(off.Kinds, access.AI)
	d.with(off)
	close(slow.hold)
	eventually(t, "nothing waits", func() bool { d.feed.mu.Lock(); defer d.feed.mu.Unlock(); return !d.feed.on })
	n := 0
	for _, f := range slow.frames() {
		if p, ok := f.(proto.Push); ok && p.Topic == "agents" {
			n++
		}
	}
	if n > 1 { // the first was on its way
		t.Fatalf("%d events for a device that may not have them", n)
	}
}

// slowIO takes nothing until it is let go.
type slowIO struct {
	syncIO
	hold chan struct{}
}

func (f *slowIO) Write(v any) error { <-f.hold; return f.syncIO.Write(v) }

func TestAConnectionThatHangsHoldsNobodyUp(t *testing.T) {
	r := newNodeRig(t)
	good, goodIO := r.device("laptop", true)
	hung, _ := r.device("phone", true)
	for _, s := range []*session{good, hung} {
		send(t, s, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"agents"}})
	}
	slow := &slowIO{hold: make(chan struct{})}
	hung.c = &conn{io: slow}
	before := count[proto.Push](goodIO)
	for i := range feedMost + 200 {
		r.srv.PublishInOrder("agents", "text", map[string]any{"n": i}, nil)
		if i%100 == 0 { // the good one keeps up
			eventually(t, "the good one has it", func() bool { return count[proto.Push](goodIO) == before+i+1 })
		}
	}
	eventually(t, "the good one has all", func() bool { return count[proto.Push](goodIO) == before+feedMost+200 })
	close(slow.hold)
	eventually(t, "again", func() bool {
		for _, f := range slow.frames() {
			if p, ok := f.(proto.Push); ok && p.Kind == "again" && p.Topic == "agents" {
				return true
			}
		}
		return false
	})
}

// "again" stands for all that was dropped: it comes also when the event it took the place of is not for the device any more.
func TestAgainGoesByTheTopicAlone(t *testing.T) {
	r := newAccessNode(t)
	d, _ := r.as("phone", access.Ordinary())
	slow := &slowIO{hold: make(chan struct{})}
	d.c = &conn{io: slow}
	mail := func(l access.List) bool { return l.Allows(access.Mail, access.Read) }
	for i := range feedMost + 1 { // one is on its way, the others wait
		r.srv.PublishInOrder("agents", "text", map[string]any{"n": i}, nil)
	}
	for i := range 2 {
		r.srv.PublishInOrder("agents", "text", map[string]any{"n": i}, mail)
	}
	less := access.Ordinary()
	delete(less.Kinds, access.Mail)
	d.with(less)
	close(slow.hold)
	eventually(t, "nothing waits", func() bool { d.feed.mu.Lock(); defer d.feed.mu.Unlock(); return !d.feed.on })
	n := 0
	for _, f := range slow.frames() {
		if p, ok := f.(proto.Push); ok && p.Topic == "agents" && p.Kind == "again" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the device was told %d times to read all anew", n)
	}
}

// An event can need more than its topic does: a device whose list lacks that hears nothing of it.
func TestAnEventForSomeLists(t *testing.T) {
	r := newNodeRig(t)
	one, all := r.device("laptop", true)
	two, some := r.device("phone", false)
	for _, s := range []*session{one, two} {
		send(t, s, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"agents"}})
	}
	l := access.Ordinary()
	delete(l.Kinds, access.Mail)
	two.list.Store(&l)
	got := func(io *syncIO) (out []string) {
		for _, f := range io.frames() {
			if p, ok := f.(proto.Push); ok && p.Topic == "agents" {
				out = append(out, p.Kind)
			}
		}
		return out
	}
	r.srv.PublishInOrder("agents", "chat", nil, func(l access.List) bool { return l.Allows(access.Mail, access.Read) })
	r.srv.PublishInOrder("agents", "changed", nil, nil)
	eventually(t, "both have the last one", func() bool { return len(got(all)) == 2 && len(got(some)) == 1 })
	if k := got(some)[0]; k != "changed" {
		t.Error(k)
	}
}
