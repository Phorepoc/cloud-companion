// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"testing"
	"time"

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

// Only the owner's own connections get what is the owner's, also when another device asks for it.
func TestPublishOwner(t *testing.T) {
	r := newNodeRig(t)
	owner, ownerIO := r.device("laptop", true)
	other, otherIO := r.device("a friend's phone", false)
	_, silentIO := r.device("tablet", true)
	for _, s := range []*session{owner, other} {
		send(t, s, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"agents"}})
	}
	quiet := []int{count[proto.Push](otherIO), count[proto.Push](silentIO)}
	before := count[proto.Push](ownerIO)
	for i := range 200 {
		r.srv.PublishOwner("agents", "text", map[string]any{"n": i})
	}
	eventually(t, "all events", func() bool { return count[proto.Push](ownerIO) == before+200 })
	n := 0
	for _, f := range ownerIO.frames() {
		if p, ok := f.(proto.Push); ok && p.Kind == "text" {
			if p.Data["n"] != n {
				t.Fatalf("event %v came at %d", p.Data["n"], n)
			}
			n++
		}
	}
	if count[proto.Push](otherIO) != quiet[0] || count[proto.Push](silentIO) != quiet[1] {
		t.Fatal("a device got what is not for it")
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
		r.srv.PublishOwner("agents", "text", map[string]any{"n": i})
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
