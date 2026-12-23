// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/proto"
)

// scriptIO is a connection whose frames a test hands in one at a time, and whose writes can be made to hang.
type scriptIO struct {
	in    chan any
	mu    sync.Mutex
	sent  []any
	stuck chan struct{} // not nil: a write waits here, as when the other side reads nothing
}

func (f *scriptIO) Read() (string, []byte, error) {
	v, ok := <-f.in
	if !ok {
		return "", nil, io.EOF
	}
	raw, err := proto.Marshal(v)
	if err != nil {
		return "", nil, err
	}
	t, err := proto.TypeOf(raw)
	return t, raw, err
}

func (f *scriptIO) Write(v any) error {
	if f.stuck != nil {
		<-f.stuck
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, v)
	return nil
}

func (f *scriptIO) Close() error { return nil }

func (f *scriptIO) pongs() (n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, v := range f.sent {
		if h, ok := v.(proto.Header); ok && h.T == proto.TPong {
			n++
		}
	}
	return n
}

func within(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
	}
}

// The web app closes a connection that does not answer its ping within seconds. A ping is answered at once while the
// request being handled does not return (a slow page, a page dialog nobody has answered) and others wait behind it: more of
// them than the 16 that used to stop the reading.
func TestPingIsAnsweredWhileARequestIsHeld(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fio := &scriptIO{in: make(chan any)}
	ses := &session{dialogs: map[int]chan dialogAnswer{7: make(chan dialogAnswer, 1)}}
	reqs := make(chan frameMsg, reqQueue) // nobody takes from it: the handling loop is held by a request that does not return
	done := make(chan error, 1)
	go func() { done <- readFrames(ctx, fio, &conn{io: fio}, ses, reqs) }()

	for i := 0; i < 40; i++ {
		fio.in <- proto.Header{T: proto.TTab} // typing and scrolling ahead of the page that is held
	}
	fio.in <- proto.Header{T: proto.TPing}
	within(t, "a ping behind 40 waiting requests was not answered", func() bool { return fio.pongs() == 1 })
	if len(reqs) != 40 {
		t.Fatalf("%d requests wait: the ping was queued with them, or one was lost", len(reqs))
	}
	// the dialog's reply still gets through, and the requests keep their order
	fio.in <- proto.DialogReply{T: proto.TDialogReply, ID: 7, OK: true, Text: "yes"}
	fio.in <- proto.Header{T: proto.TSessions}
	select {
	case a := <-ses.dialogs[7]:
		if !a.ok || a.text != "yes" {
			t.Fatalf("the dialog's answer: %+v", a)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a dialog's reply behind waiting requests was not handed over")
	}
	within(t, "the request after the reply was not queued", func() bool { return len(reqs) == 41 })
	for i := 0; i < 41; i++ {
		want := proto.TTab
		if i == 40 {
			want = proto.TSessions
		}
		if m := <-reqs; m.t != want {
			t.Fatalf("request %d is %q, not %q", i, m.t, want)
		}
	}
	close(fio.in)
	if err := <-done; err != io.EOF {
		t.Fatalf("the reading ended with %v", err)
	}
}

// A writer that is stuck (the other side reads nothing) holds back neither the reading nor a dialog's reply: the pong waits
// for it alone, and the pings that arrive meanwhile are answered by that one pong.
func TestStuckWriterDoesNotStopReading(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fio := &scriptIO{in: make(chan any), stuck: make(chan struct{})}
	ses := &session{dialogs: map[int]chan dialogAnswer{1: make(chan dialogAnswer, 1)}}
	reqs := make(chan frameMsg, reqQueue)
	go readFrames(ctx, fio, &conn{io: fio}, ses, reqs)

	for i := 0; i < 5; i++ {
		fio.in <- proto.Header{T: proto.TPing} // the first pong hangs in the writer; none of these waits for it
	}
	fio.in <- proto.DialogReply{T: proto.TDialogReply, ID: 1, OK: true}
	select {
	case <-ses.dialogs[1]:
	case <-time.After(2 * time.Second):
		t.Fatal("a stuck writer stopped the reading: the dialog's reply did not arrive")
	}
	if n := fio.pongs(); n != 0 {
		t.Fatalf("%d pongs were written through a writer that is stuck", n)
	}
	close(fio.stuck) // the other side reads again
	within(t, "no pong once the writer was free", func() bool { return fio.pongs() >= 1 })
	time.Sleep(50 * time.Millisecond)
	if n := fio.pongs(); n > 2 {
		t.Fatalf("%d pongs for pings that arrived while one was waiting to be written", n)
	}
}
