// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package agents

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/aigw"
	"github.com/phorepoc/cloud-companion/internal/store"
)

// watched has the engine look at the lists of devices, as the server does.
func (r *rig) watched() *access.Live {
	live := &access.Live{}
	r.Hold = func(dev string, may func(access.List) bool, cut func()) (func(), bool) {
		done := live.Start(dev, may, cut)
		l, err := r.st.Access(dev)
		return done, err == nil && may(l)
	}
	return live
}

func (r *rig) device(l access.List) string {
	r.t.Helper()
	id, _, err := r.st.NewDevice("d", l)
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

// slowly is a service that says a word and then waits to be let go, or cut off.
func slowly(said chan<- string, on <-chan struct{}) func(context.Context, aigw.Question, func(string)) error {
	return func(ctx context.Context, q aigw.Question, w func(string)) error {
		w("One")
		said <- q.Model
		select {
		case <-on:
			w(" two")
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// A device whose list loses the AI models gets no further word of what it asked for, and no other agent is asked for it.
func TestAChangedListCutsAnAnswer(t *testing.T) {
	r := newRig(t)
	live := r.watched()
	a, b := r.agent("Ada"), r.agent("Ben")
	said, on := make(chan string, 9), make(chan struct{})
	r.gw.say = slowly(said, on)
	dev, other := r.device(access.Ordinary()), r.device(access.Ordinary())
	off := access.Ordinary()
	delete(off.Kinds, access.AI)
	without := func(d string) {
		if err := r.st.SetAccess(d, off); err != nil {
			t.Fatal(err)
		}
		live.Apply(d, off)
	}
	c := r.open(a)
	g, _ := r.NewGroup("", []string{a.ID, b.ID})
	if err := r.Send(c, "Hi", Origin{Dev: dev}); err != nil {
		t.Fatal(err)
	}
	<-said
	if err := r.Send(g, "Hi", Origin{Dev: dev}); err != nil {
		t.Fatal(err)
	}
	<-said
	mail := access.Ordinary()
	delete(mail.Kinds, access.Mail)
	live.Apply(dev, mail) // something else changed
	without(dev)
	if s := r.quiet(c); s != "user: Hi | Ada: One [stopped]" {
		t.Error(s)
	}
	if s := r.quiet(g); s != "user: Hi | Ada: One [stopped]" {
		t.Error(s)
	}
	if _, ms := r.chat(c); !strings.HasPrefix(ms[1].Error, "It was stopped: the device that asked") {
		t.Errorf("%+v", ms[1])
	}
	if n := len(live.Who()); n != 0 {
		t.Errorf("%d are still noted", n)
	}
	n := len(r.gw.questions())
	_, ms := r.chat(c)
	for what, err := range map[string]error{"write": r.Send(c, "More", Origin{Dev: dev}), "retry": r.Retry(dev, c, ms[1].ID), "compact": r.Compact(dev, c), "stop": r.Stop(dev, c), "clear": r.Clear(dev, c), "delete": r.DeleteChat(dev, c)} {
		var no *access.Refusal
		if !errors.As(err, &no) {
			t.Errorf("%s: %v", what, err)
		}
	}
	// a change between the request and the answer
	dev = r.device(access.Ordinary())
	hold := r.Hold
	r.Hold = func(d string, may func(access.List) bool, cut func()) (func(), bool) {
		done, ok := hold(d, may, cut)
		return done, ok && d != dev
	}
	for _, f := range []func() error{func() error { return r.Send(c, "More", Origin{Dev: dev}) }, func() error { return r.Send(g, "More", Origin{Dev: dev}) }} {
		if err := f(); err != nil {
			t.Fatal(err)
		}
	}
	if s := r.quiet(c); !strings.HasSuffix(s, "user: More | Ada:  [stopped]") {
		t.Error(s)
	}
	r.quiet(g)
	r.Retry(dev, c, ms[1].ID)
	r.Compact(dev, c)
	r.quiet(c)
	if got := len(r.gw.questions()); got != n {
		t.Errorf("a service was asked %d times for a device that may not", got-n)
	}
	// another device asked for the rest: that goes on
	if err := r.Send(g, "@Ada once more", Origin{Dev: other}); err != nil {
		t.Fatal(err)
	}
	<-said
	third := r.device(access.Ordinary())
	if err := r.Send(g, "@Ben you too", Origin{Dev: third}); err != nil {
		t.Fatal(err)
	}
	without(other)
	close(on)
	if s := r.quiet(g); !strings.HasSuffix(s, "Ada: One [stopped] | user: @Ben you too | Ben: One two") {
		t.Error(s)
	}
	// what a phone login asks for goes by the logins of the agent
	if err := r.Send(c, "Hi", Origin{Login: "n9"}); err != nil {
		t.Fatal(err)
	}
	if s := r.quiet(c); !strings.HasSuffix(s, "Ada: One two") {
		t.Error(s)
	}
	if _, ms := r.chat(c); ms[len(ms)-1].State == store.StateStopped {
		t.Error("it was stopped")
	}
}

// Lists change while answers begin and end: every hold is given back, and nothing waits for itself.
func TestListsChangeAllTheTime(t *testing.T) {
	r := newRig(t)
	live := r.watched()
	dev := r.device(access.Ordinary())
	off := access.Ordinary()
	delete(off.Kinds, access.AI)
	var wg sync.WaitGroup
	for _, n := range []string{"Ada", "Ben", "Cy"} {
		c := r.open(r.agent(n))
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 30 {
				r.Send(c, "Hi", Origin{Dev: dev})
				r.Compact(dev, c)
			}
		}()
	}
	end := make(chan struct{})
	go func() { wg.Wait(); close(end) }()
	for i := 0; ; i++ {
		l := off
		if i%2 == 0 {
			l = access.Ordinary()
		}
		r.st.SetAccess(dev, l)
		live.Apply(dev, l)
		select {
		case <-end:
			r.until("nothing is noted", func() bool { return len(live.Who()) == 0 })
			return
		default:
		}
	}
}
