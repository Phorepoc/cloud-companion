// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"errors"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/phorepoc/cloud-companion/internal/proto"
	"github.com/phorepoc/cloud-companion/internal/store"
)

// Nodes and events (docs/nodes.md). Every device is a client and a node: after hello it announces the commands other devices
// may run on it (caps) and the topics it syncs. The server pushes events in those topics as they happen, and carries a
// command from one device to another and its result back, but only one the target announced: the device's own settings
// decide, the server never widens them.

// nodeState is a live session's announcement.
type nodeState struct {
	mu   sync.Mutex
	caps []string
	sync []string
	info map[string]string
	set  bool
}

func (n *nodeState) has(list func(*nodeState) []string, v string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Contains(list(n), v)
}

// announced: the device sent a node frame (a device that never does, such as an old phone, keeps the older behaviour).
func (n *nodeState) announced() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.set
}

func capsOf(n *nodeState) []string { return n.caps }
func syncOf(n *nodeState) []string { return n.sync }

// cmdWait is a command on its way: who asked (session and its own id), until when.
type cmdWait struct {
	from *session
	id   int
	t    *time.Timer
}

type cmdTable struct {
	mu   sync.Mutex
	next int
	wait map[int]cmdWait
}

// CmdTimeout is how long a command waits for the target's result.
var CmdTimeout = 30 * time.Second

var errUnknownCap = errors.New("unknown command or topic name")

// validName keeps announced names to "topic" or "topic.action" in lower case.
func validName(s string) bool {
	if s == "" || len(s) > 40 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '-') {
			return false
		}
	}
	return true
}

func (s *session) node(raw []byte) error {
	var n proto.Node
	if err := proto.Decode(raw, &n); err != nil {
		return err
	}
	if len(n.Caps) > 64 || len(n.Sync) > 64 || len(n.Info) > 16 {
		return errors.New("too many names")
	}
	for _, v := range append(append([]string{}, n.Caps...), n.Sync...) {
		if !validName(v) {
			return errUnknownCap
		}
	}
	s.nd.mu.Lock()
	s.nd.caps, s.nd.sync, s.nd.info, s.nd.set = n.Caps, n.Sync, n.Info, true
	s.nd.mu.Unlock()
	if err := s.srv.Store.SaveNode(store.NodeState{Dev: s.dev, Caps: n.Caps, Sync: n.Sync, Info: n.Info}); err != nil {
		return err
	}
	s.srv.Publish("", "nodes", "changed", map[string]any{"dev": s.dev})
	return nil
}

// nodes lists the devices this one may reach (mayReach: an admin reaches all, others only their own), with what each allows.
func (s *session) nodes() error {
	devs, err := s.srv.Store.List()
	if err != nil {
		return err
	}
	saved, _ := s.srv.Store.Nodes()
	online := map[string]*session{}
	s.srv.reg.mu.Lock()
	for _, ses := range s.srv.reg.live {
		online[ses.dev] = ses
	}
	s.srv.reg.mu.Unlock()
	out := proto.NodeList{T: proto.TNodeList}
	for _, d := range devs {
		if d.Revoked || !(s.admin || d.ID == s.dev) {
			continue
		}
		ni := proto.NodeInfo{Dev: d.ID, Name: d.Name, Self: d.ID == s.dev, Seen: d.Seen}
		if n, ok := saved[d.ID]; ok {
			ni.Caps, ni.Sync, ni.Info = n.Caps, n.Sync, n.Info
		}
		if ses := online[d.ID]; ses != nil {
			ni.Online = true
		}
		out.List = append(out.List, ni)
	}
	sort.Slice(out.List, func(i, j int) bool { return out.List[i].Name < out.List[j].Name })
	return s.c.send(out)
}

// cmd carries a command to the target device's session that announced the cap; the result comes back through cmdRes.
func (s *session) cmd(raw []byte) error {
	var c proto.Cmd
	if err := proto.Decode(raw, &c); err != nil {
		return err
	}
	fail := func(msg string) error { return s.c.send(proto.CmdRes{T: proto.TCmdRes, ID: c.ID, Err: msg}) }
	if !validName(c.Cap) {
		return fail(errUnknownCap.Error())
	}
	if !(s.admin || c.To == s.dev) {
		return fail("this device may not control that one")
	}
	var target *session
	s.srv.reg.mu.Lock()
	for _, ses := range s.srv.reg.live {
		if ses.dev == c.To && ses.nd.has(capsOf, c.Cap) {
			target = ses
			break
		}
	}
	s.srv.reg.mu.Unlock()
	if target == nil {
		return fail("that device is not connected or does not allow " + c.Cap)
	}
	t := &s.srv.cmds
	t.mu.Lock()
	if t.wait == nil {
		t.wait = map[int]cmdWait{}
	}
	t.next++
	id := t.next
	w := cmdWait{from: s, id: c.ID}
	w.t = time.AfterFunc(CmdTimeout, func() {
		if s.srv.takeCmd(id) != nil {
			s.c.send(proto.CmdRes{T: proto.TCmdRes, ID: c.ID, Err: "no answer from the device"})
		}
	})
	t.wait[id] = w
	t.mu.Unlock()
	name := s.devName
	if name == "" {
		name = s.dev
	}
	if err := target.c.send(proto.Cmd{T: proto.TCmd, ID: id, From: s.dev, FromName: name, Cap: c.Cap, Args: c.Args}); err != nil {
		s.srv.takeCmd(id)
		return fail("could not reach the device")
	}
	return nil
}

func (s *Server) takeCmd(id int) *cmdWait {
	s.cmds.mu.Lock()
	defer s.cmds.mu.Unlock()
	w, ok := s.cmds.wait[id]
	if !ok {
		return nil
	}
	delete(s.cmds.wait, id)
	w.t.Stop()
	return &w
}

// cmdRes passes a target's result back to the device that asked, under that device's own id.
func (s *session) cmdRes(raw []byte) error {
	var r proto.CmdRes
	if err := proto.Decode(raw, &r); err != nil {
		return err
	}
	w := s.srv.takeCmd(r.ID)
	if w == nil {
		return nil // timed out, or not ours: nothing to answer
	}
	r.T, r.ID = proto.TCmdRes, w.id
	return w.from.c.send(r)
}

// Publish pushes an event to every connected device that syncs the topic (dev "" = every device; else that device only).
// A device gets a topic's events when it announced the topic; "nodes" (devices changing what they allow) goes to everyone.
// Publish sends an event to the devices that sync [topic], or allow it when [topic] is a command name (work for that
// command, such as texts waiting to be sent for "sms.send").
func (s *Server) Publish(dev, topic, kind string, data map[string]any) {
	s.publish(dev, nil, topic, kind, data)
}

// PublishOthers is Publish to every device but [dev] (a REST call's own device: it made the change).
func (s *Server) PublishOthers(dev, topic, kind string, data map[string]any) {
	ev := proto.Push{T: proto.TEvent, Topic: topic, Kind: kind, Data: data}
	s.reg.mu.Lock()
	var out []*session
	for _, ses := range s.reg.live {
		if ses.dev != dev && ses.nd.has(syncOf, topic) {
			out = append(out, ses)
		}
	}
	s.reg.mu.Unlock()
	for _, ses := range out {
		ses.c.send(ev)
	}
}

// publishExcept is Publish to every device but the session that made the change (it has it already).
func (s *Server) publishExcept(skip *session, topic, kind string, data map[string]any) {
	s.publish("", skip, topic, kind, data)
}

func (s *Server) publish(dev string, skip *session, topic, kind string, data map[string]any) {
	ev := proto.Push{T: proto.TEvent, Topic: topic, Kind: kind, Data: data}
	s.reg.mu.Lock()
	var out []*session
	for _, ses := range s.reg.live {
		if ses != skip && (dev == "" || ses.dev == dev) && (topic == "nodes" || ses.nd.has(syncOf, topic) || ses.nd.has(capsOf, topic)) {
			out = append(out, ses)
		}
	}
	s.reg.mu.Unlock()
	for _, ses := range out {
		ses.c.send(ev)
	}
}

// Online says whether a device has a live session that allows the cap ("" = any session).
func (s *Server) Online(dev, cap string) bool {
	s.reg.mu.Lock()
	defer s.reg.mu.Unlock()
	for _, ses := range s.reg.live {
		if ses.dev == dev && (cap == "" || ses.nd.has(capsOf, cap)) {
			return true
		}
	}
	return false
}
