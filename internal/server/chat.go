// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/proto"
)

// WatchChat tells the devices that sync "chat" when a conversation changes (call once, after Chat is set).
func (s *Server) WatchChat() {
	if s.Chat == nil {
		return
	}
	s.Chat.OnChange(func(kind, conn, peer string) {
		s.Publish("", "chat", kind, map[string]any{"conn": conn, "peer": peer, "address": s.Chat.Address(conn, peer)})
	})
}

// chat: the conversation history for a device that syncs "chat" (its user switched it on on that device).
func (s *session) chat(raw []byte) error {
	var in proto.Chat
	if err := proto.Decode(raw, &in); err != nil {
		return err
	}
	res := proto.ChatRes{T: proto.TChatRes, ID: in.ID}
	h := s.srv.Chat
	switch {
	case h == nil:
		res.Err = "chat is not set up on this server"
	case !s.nd.has(syncOf, "chat"):
		res.Err = "this device does not sync chat"
	case in.Op == "list":
		labels := map[string]string{}
		for _, c := range h.Conns() {
			labels[c.ID] = c.Label
		}
		res.Convs = []proto.ChatConv{}
		ro := map[string]bool{}
		for c := range labels {
			ro[c] = h.ReadOnly(c)
		}
		for _, c := range s.srv.Store.ChatConvs("sip", "sms") {
			res.Convs = append(res.Convs, proto.ChatConv{Conn: c.Conn, Label: labels[c.Conn], Peer: c.Peer, Name: c.PeerName,
				Address: h.Address(c.Conn, c.Peer), Last: c.Last, LastDir: c.LastDir, TS: c.LastTS, Seq: c.LastID, Unread: c.Unread, ReadOnly: ro[c.Conn]})
		}
	case in.Op == "thread":
		if in.Limit <= 0 || in.Limit > 500 {
			in.Limit = 500
		}
		res.Messages = []proto.ChatMsg{}
		lines := s.srv.Store.ChatThread
		if in.Before != 0 { // from the end, or further back from what the device has
			lines = s.srv.Store.ChatBefore
			in.After = in.Before
		}
		for _, m := range lines(in.Conn, in.Peer, in.After, in.Limit) {
			res.Messages = append(res.Messages, proto.ChatMsg{Seq: m.ID, Dir: m.Dir, Body: m.Body, TS: m.TS, Name: m.PeerName, Unread: m.Unread})
		}
	case in.Op == "send":
		if in.Conn == "" || in.Peer == "" || in.Body == "" {
			res.Err = "a conversation and a text are needed"
			break
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err := h.SendTo(ctx, cmp.Or(s.devName, s.dev), in.Conn, in.Peer, in.Body)
		cancel()
		if err != nil {
			res.Err = err.Error()
			var no *access.Refusal
			if errors.As(err, &no) {
				res.Code = access.Code
			}
		} else {
			res.Peer = h.Filed(in.Conn, in.Peer)
		}
	case in.Op == "conns":
		// where a conversation can be started: text messages have their own way, and your own devices are not chats
		res.Conns = []proto.ChatConn{}
		for _, c := range h.Conns() {
			if c.ID != "sms" && c.ID != "sip" && !h.ReadOnly(c.ID) {
				res.Conns = append(res.Conns, proto.ChatConn{Conn: c.ID, Label: c.Label})
			}
		}
	case in.Op == "read":
		if err := h.Read(in.Conn, in.Peer); err != nil {
			res.Err = err.Error()
		}
	default:
		res.Err = "unknown op"
	}
	return s.reply(res)
}
