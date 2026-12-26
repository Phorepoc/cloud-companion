// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/agents"
	"github.com/phorepoc/cloud-companion/internal/aigw"
	"github.com/phorepoc/cloud-companion/internal/chat"
	"github.com/phorepoc/cloud-companion/internal/proto"
	"github.com/phorepoc/cloud-companion/internal/store"
)

type fixedAI struct{ asked int }

func (f *fixedAI) Ask(_ context.Context, _ aigw.Question, w func(string)) (bool, error) {
	f.asked++
	w("a private answer")
	return false, nil
}
func (*fixedAI) Place(string) aigw.Place                  { return aigw.Place{Known: true} }
func (*fixedAI) Room(context.Context, string) (int, bool) { return 32000, false }

// The chat frame has nothing of the agents, for no device: no list, no text, no way to write. They have their own history and requests.
func TestTheChatFrameHasNoAgents(t *testing.T) {
	r := newNodeRig(t)
	r.srv.Chat = chat.NewHub(r.st)
	r.srv.WatchChat()
	ai := &fixedAI{}
	e := agents.New(r.st, ai, func(kind string, d map[string]any, may func(access.List) bool) {
		r.srv.PublishInOrder("agents", kind, d, may)
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer e.Close()
	r.srv.Chat.Add(&agents.Conn{E: e})
	r.st.AddSIPUser("n9")
	a, err := e.Save(store.Agent{Name: "Ada", Model: "x/m", Logins: []string{"n9"}})
	if err != nil {
		t.Fatal(err)
	}
	laptop, laptopIO := r.device("laptop", true)
	phone, phoneIO := r.device("phone", false)
	send(t, laptop, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"chat", "agents"}})
	send(t, phone, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"chat"}})
	before := count[proto.Push](phoneIO)
	if err := r.srv.Chat.Send(t.Context(), "n9", "agent.ada", "private words"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the answer is there", func() bool { return len(r.st.ChatFor("n9")) == 1 })
	eventually(t, "the laptop heard of it", func() bool {
		for _, f := range laptopIO.frames() {
			if p, ok := f.(proto.Push); ok && p.Topic == "agents" && p.Kind == "message" {
				return true
			}
		}
		return false
	})
	asked := ai.asked
	for _, in := range []proto.Chat{{Op: "list"}, {Op: "conns"}, {Op: "thread", Conn: "agent", Peer: "ada"}, {Op: "thread", Conn: "agent", Peer: "ada", Before: 1 << 40},
		{Op: "thread", Conn: "agent", Peer: a.ID}, {Op: "send", Conn: "agent", Peer: "ada", Body: "hi"}, {Op: "read", Conn: "agent", Peer: "ada"}} {
		in.T = proto.TChat
		raw, _ := proto.Marshal(in)
		for _, s := range []*session{laptop, phone} {
			if err := s.chat(raw); err != nil {
				t.Fatal(err)
			}
		}
		res := last[proto.ChatRes](t, phoneIO)
		if len(res.Convs)+len(res.Messages)+len(res.Conns) != 0 || in.Op == "send" && res.Err == "" {
			t.Errorf("%s: %+v", in.Op, res)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if ai.asked != asked {
		t.Error("a device started an agent by the chat frame")
	}
	if n := count[proto.Push](phoneIO); n != before {
		t.Errorf("the phone got %d events of chat", n-before)
	}
	for _, f := range phoneIO.frames() {
		if b, _ := proto.Marshal(f); strings.Contains(string(b), "private") {
			t.Errorf("%T has the words", f)
		}
	}
}
