// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"strings"
	"time"
)

// MailNews is how many unread messages the hub operation mail.unread lists at most.
const MailNews = 50

// WatchMail tells the devices that sync "mail" when the unread mail of the inboxes changed: a message arrived, or one was
// read or put away on any device or in any mail app. The hub says nothing by itself when mail arrives, so the server looks,
// once every [every]: one request to the hub, on the same machine, and only while a device that syncs "mail" is connected.
// The device then asks for the list (mail.unread); it never has to look at intervals itself. What the devices were last
// told about is remembered across the times nobody listens, so a change in between is told when a device is back.
func (s *Server) WatchMail(ctx context.Context, every time.Duration) {
	if s.Hub == nil {
		return
	}
	now := make(chan struct{}, 1)
	s.mailMu.Lock()
	s.mailNow = now
	s.mailMu.Unlock()
	t := time.NewTicker(every)
	defer t.Stop()
	told := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-now:
		}
		if !s.synced("mail") {
			continue
		}
		ms, err := s.Hub.MailUnread(MailNews)
		if err != nil {
			continue // the hub is away: the next look tells
		}
		ids := make([]string, 0, len(ms))
		for _, m := range ms {
			ids = append(ids, m.ID)
		}
		if is := "/" + strings.Join(ids, "/"); is != told {
			told = is
			s.Publish("", "mail", "changed", nil)
		}
	}
}

// mailLook has WatchMail look now instead of at its next turn: a device marked, moved or deleted a message.
func (s *Server) mailLook() {
	s.mailMu.Lock()
	defer s.mailMu.Unlock()
	select {
	case s.mailNow <- struct{}{}:
	default: // nobody watches, or a look is already due
	}
}

// synced says whether a connected device syncs the topic, and may.
func (s *Server) synced(topic string) bool {
	s.reg.mu.Lock()
	defer s.reg.mu.Unlock()
	for _, ses := range s.reg.live {
		if ses.nd.has(syncOf, topic) && ses.hears(topic, nil) {
			return true
		}
	}
	return false
}
