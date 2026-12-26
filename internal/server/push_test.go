// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/davhub"
	fakehub "github.com/phorepoc/cloud-companion/internal/fakes/hub"
	"github.com/phorepoc/cloud-companion/internal/proto"
)

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never happened: " + what)
		}
	}
}

func TestBeatsKeepADeviceThatAnswersAndDropOneThatDoesNot(t *testing.T) {
	old := BeatUnit
	BeatUnit = time.Millisecond
	defer func() { BeatUnit = old }()
	r := newNodeRig(t)
	phone, pIO := r.device("Phone", false)
	phone.pace = make(chan int, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var dropped atomic.Bool
	go phone.beats(ctx, func() { dropped.Store(true) })
	ask := func(b proto.Beat) {
		b.T = proto.TBeat
		raw, _ := proto.Marshal(b)
		phone.heard.Store(time.Now().UnixNano())
		phone.beat(raw)
	}

	time.Sleep(3 * BeatMin * BeatUnit)
	if count[proto.Beat](pIO) != 0 {
		t.Fatal("beats nobody asked for")
	}
	ask(proto.Beat{Every: 1}) // faster than allowed: the fastest allowed
	answered := 0
	until(t, "five beats to a device that answers each", func() bool {
		for n := count[proto.Beat](pIO); answered < n; answered++ {
			ask(proto.Beat{Ack: true})
		}
		return answered >= 5
	})
	if dropped.Load() {
		t.Fatal("a device that answered was dropped")
	}
	ask(proto.Beat{}) // the app is in view again and looks after the connection itself
	n := count[proto.Beat](pIO)
	time.Sleep(3 * BeatMin * BeatUnit)
	if count[proto.Beat](pIO) != n || dropped.Load() {
		t.Fatal("beats after the device stopped them")
	}
	ask(proto.Beat{Every: BeatMin})
	until(t, "a device that stopped answering is dropped", dropped.Load)
	if got := count[proto.Beat](pIO) - n; got != 1 {
		t.Fatalf("%d beats to a device that answered none, want the one it missed", got)
	}
}

func TestSMSHistorySaysWhereItEndsAndNamesTheConversation(t *testing.T) {
	r := newNodeRig(t)
	phone, pIO := r.device("Phone", false)
	send(t, phone, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"sms"}})
	send(t, phone, proto.TSMS, proto.SMSSync{T: proto.TSMS, Messages: []proto.SMSMsg{
		{ID: "a", Number: "+49 171 1234567", Dir: "in", Body: "one", TS: 1, Unread: true},
		{ID: "b", Number: "0171 1234567", Dir: "in", Body: "two", TS: 2, Unread: true},
	}})
	send(t, phone, proto.TSMSHistory, proto.SMSHistory{T: proto.TSMSHistory, ID: 1, After: -1})
	end := last[proto.SMSHistoryRes](t, pIO)
	if len(end.Messages) != 0 || end.Last == 0 {
		t.Fatalf("where the history ends: %+v", end)
	}
	send(t, phone, proto.TSMS, proto.SMSSync{T: proto.TSMS, Messages: []proto.SMSMsg{{ID: "c", Number: "+49 171 1234567", Dir: "in", Body: "three", TS: 3, Unread: true}}})
	send(t, phone, proto.TSMSHistory, proto.SMSHistory{T: proto.TSMSHistory, ID: 2, After: end.Last})
	res := last[proto.SMSHistoryRes](t, pIO)
	if len(res.Messages) != 1 || res.Messages[0].Body != "three" || res.Messages[0].Key != "711234567" || res.Last != res.Messages[0].Seq {
		t.Fatalf("what came after: %+v", res)
	}
}

func TestMailThatArrivesOrIsReadIsToldToDevicesThatSyncMail(t *testing.T) {
	r := newNodeRig(t)
	fh := httptest.NewServer(fakehub.New())
	defer fh.Close()
	r.srv.Hub = &davhub.Client{URL: fh.URL, Owner: fakehub.Owner, Token: fakehub.Token, HTTP: http.DefaultClient}
	phone, pIO := r.device("Phone", false)
	web, wIO := r.device("Web", true)
	_, oIO := r.device("Tablet", false)
	told := func(f *syncIO) (n int) {
		for _, v := range f.frames() {
			if p, ok := v.(proto.Push); ok && p.Topic == "mail" && p.Kind == "changed" {
				n++
			}
		}
		return
	}
	hubReq := func(s *session, f *syncIO, h proto.Hub) proto.HubRes {
		t.Helper()
		h.T = proto.THub
		raw, _ := proto.Marshal(h)
		if err := s.dispatchNow(proto.THub, raw); err != nil {
			t.Fatal(err)
		}
		res := last[proto.HubRes](t, f)
		if !res.OK {
			t.Fatalf("%s: %s", h.Op, res.Err)
		}
		return res
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.srv.WatchMail(ctx, 5*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	if told(pIO)+told(wIO) != 0 {
		t.Fatal("told while no device syncs mail")
	}
	send(t, phone, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"mail"}})
	until(t, "the first look is told", func() bool { return told(pIO) == 1 })

	unread := hubReq(phone, pIO, proto.Hub{ID: 1, Op: "mail.unread"}).Mails
	if len(unread) != 2 || unread[0].Subject != "Lunch on Friday?" || !unread[0].Unread || unread[1].Subject != "Your books are due next week" {
		t.Fatalf("unread in the inboxes, newest first: %+v", unread)
	}
	time.Sleep(50 * time.Millisecond)
	if told(pIO) != 1 {
		t.Fatal("told again though nothing changed")
	}

	// a message arrives (in the fake hub, one sent to the owner does)
	hubReq(web, wIO, proto.Hub{ID: 2, Op: "mail.send", Rcpt: fakehub.Owner, Subject: "Tickets", Body: "Two for Saturday."})
	until(t, "new mail is told", func() bool { return told(pIO) == 2 })
	unread = hubReq(phone, pIO, proto.Hub{ID: 3, Op: "mail.unread"}).Mails
	if len(unread) != 3 || unread[0].Subject != "Tickets" {
		t.Fatalf("after new mail: %+v", unread)
	}

	// read on another device: told at once, not at the next look
	hubReq(web, wIO, proto.Hub{ID: 4, Op: "mail.mark", ID2: unread[0].ID, Flag: "read"})
	until(t, "read mail is told", func() bool { return told(pIO) == 3 })
	if got := hubReq(phone, pIO, proto.Hub{ID: 5, Op: "mail.unread"}).Mails; len(got) != 2 {
		t.Fatalf("after reading: %+v", got)
	}
	if told(wIO)+told(oIO) != 0 {
		t.Fatal("a device that does not sync mail was told")
	}
}
