// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"time"

	"github.com/phorepoc/cloud-companion/internal/proto"
)

// Beats keep the connection of a device that stays connected (a phone waiting for notifications) from being dropped as idle
// by what lies between it and the server: a router, a mobile network, a proxy. The device chooses the pace, because only it
// can tell when a connection was dropped; the server keeps the time, because a phone that sleeps has no clock it can trust
// to the minute, and a frame that arrives wakes it. The device answers each beat. A beat that was not answered by the time
// the next is due means the device is gone, and the connection is closed instead of being written to for minutes more.

// BeatUnit is what a beat's pace is counted in; the pace is kept between BeatMin and BeatMax of them.
var BeatUnit = time.Second

const (
	BeatMin = 20
	BeatMax = 30 * 60
)

// beat takes a device's beat frame: an answer needs nothing more than having been read; a pace goes to beats.
func (s *session) beat(raw []byte) {
	var b proto.Beat
	if proto.Decode(raw, &b) != nil || b.Ack {
		return
	}
	select { // the newest pace wins
	case <-s.pace:
	default:
	}
	select {
	case s.pace <- b.Every:
	default:
	}
}

// beats sends the beats of one connection until ctx ends, and calls drop when the device stopped answering.
func (s *session) beats(ctx context.Context, drop func()) {
	var t *time.Ticker
	var tick <-chan time.Time
	var sent time.Time
	stop := func() {
		if t != nil {
			t.Stop()
		}
		t, tick, sent = nil, nil, time.Time{}
	}
	defer stop()
	for {
		select {
		case <-ctx.Done():
			return
		case n := <-s.pace:
			stop()
			if n <= 0 {
				continue
			}
			t = time.NewTicker(time.Duration(min(max(n, BeatMin), BeatMax)) * BeatUnit)
			tick = t.C
		case <-tick:
			if !sent.IsZero() && time.Unix(0, s.heard.Load()).Before(sent) {
				s.log.Info("the device stopped answering: connection closed")
				drop()
				return
			}
			sent = time.Now()
			if s.c.send(proto.Beat{T: proto.TBeat}) != nil {
				return
			}
		}
	}
}
