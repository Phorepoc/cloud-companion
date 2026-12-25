// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"github.com/phorepoc/cloud-companion/internal/proto"
	"github.com/phorepoc/cloud-companion/internal/store"
)

type storeSMS = store.SMS

// smsSync is the phone SMS service's single request (docs/sms.md): upload messages with the phone's own ids, report on outbound ones,
// get the phone's pending queue. The device is the authenticated connection, so no per-request signature is needed here. A phone may
// only touch its own messages and queue (the store functions are keyed by the device id).
func (s *session) smsSync(raw []byte) error {
	var in proto.SMSSync
	if err := proto.Decode(raw, &in); err != nil {
		return err
	}
	res := proto.SMSSyncRes{T: proto.TSMSRes, ID: in.ID}
	if len(in.Messages) > 500 || len(in.Acks) > 500 {
		res.Err = "at most 500 messages per sync"
		return s.c.send(res)
	}
	st := s.srv.Store
	// A node shares only what its user switched on: texts and read state when it syncs "sms", the outbound queue when it
	// allows "sms.send". A device that never announced itself (an old phone) keeps doing both.
	syncs, sends := true, true
	if s.nd.announced() {
		syncs, sends = s.nd.has(syncOf, "sms"), s.nd.has(capsOf, "sms.send")
	}
	if !syncs {
		in.Messages, in.Read = nil, nil
	}
	batch := make([]storeSMS, 0, len(in.Messages))
	for _, m := range in.Messages {
		batch = append(batch, storeSMS{DevMsgID: m.ID, Number: m.Number, Dir: m.Dir, Body: m.Body, TS: m.TS, Status: m.Status, Unread: m.Unread})
	}
	n, err := st.SMSUpload(s.dev, batch)
	if err != nil {
		res.Err = "could not store the messages"
		return s.c.send(res)
	}
	res.Accepted = n
	if n > 0 { // other devices that show SMS (the web app, another phone) fetch the new ones now
		s.srv.Publish("", "sms", "new", map[string]any{"dev": s.dev, "count": n})
	}
	if len(in.Read) > 500 {
		in.Read = in.Read[:500]
	}
	if keys, _ := st.SMSReadByIDs(s.dev, in.Read); len(keys) > 0 { // read on the phone: read everywhere
		for _, k := range keys {
			s.srv.Publish("", "sms", "read", map[string]any{"key": k})
		}
	}
	for _, a := range in.Acks {
		st.SMSAck(s.dev, a.OutID, a.ID, a.Status, a.Error) // an unknown id is ignored: the phone must not stall on it
	}
	for _, m := range st.SMSPending(s.dev) {
		if !sends {
			break
		}
		res.Pending = append(res.Pending, proto.SMSPending{OutID: m.ID, Number: m.Number, Body: m.Body})
	}
	return s.c.send(res)
}

// smsHistory: a phone that syncs SMS (it announced the topic, so its user switched it on) restores the stored messages.
func (s *session) smsHistory(raw []byte) error {
	var in proto.SMSHistory
	if err := proto.Decode(raw, &in); err != nil {
		return err
	}
	res := proto.SMSHistoryRes{T: proto.TSMSHistoryRes, ID: in.ID, Messages: []proto.SMSStored{}}
	if !s.nd.has(syncOf, "sms") {
		res.Err = "this device does not sync SMS"
		return s.c.send(res)
	}
	if in.Limit <= 0 || in.Limit > 500 {
		in.Limit = 500
	}
	res.Last = s.srv.Store.SMSMaxID()
	if in.After < 0 { // only where the history ends now: a device that wants what comes from here on, not what was
		return s.c.send(res)
	}
	ms := s.srv.Store.SMSHistory(in.After, in.Limit)
	for _, m := range ms {
		res.Messages = append(res.Messages, proto.SMSStored{Seq: m.ID, Dev: m.Device, ID: m.DevMsgID, Number: m.Number, Key: m.Key, Dir: m.Dir, Body: m.Body, TS: m.TS, Status: m.Status, Unread: m.Unread})
	}
	if len(ms) == in.Limit {
		res.Next = ms[len(ms)-1].ID
	}
	return s.c.send(res)
}
