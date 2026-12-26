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

// A paired device that is not the owner's and syncs chat gets nothing of the agents: no list, no text, no way to write.
func TestAnotherDeviceThatSyncsChatSeesNoAgents(t *testing.T) {
	r := newNodeRig(t)
	r.srv.Chat = chat.NewHub(r.st)
	r.srv.WatchChat()
	ai := &fixedAI{}
	e := agents.New(r.st, ai, func(kind string, d map[string]any) { r.srv.PublishOwner("agents", kind, d) }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer e.Close()
	r.srv.Chat.Add(&agents.Conn{E: e})
	r.st.AddSIPUser("n9")
	a, err := e.Save(store.Agent{Name: "Ada", Model: "x/m", Logins: []string{"n9"}})
	if err != nil {
		t.Fatal(err)
	}
	owner, ownerIO := r.device("laptop", true)
	other, otherIO := r.device("a friend's phone", false)
	for _, s := range []*session{owner, other} {
		send(t, s, proto.TNode, proto.Node{T: proto.TNode, Sync: []string{"chat", "agents"}})
	}
	before := count[proto.Push](otherIO)
	if err := r.srv.Chat.Send(t.Context(), "n9", "agent.ada", "private words"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the answer is there", func() bool { return len(r.st.ChatFor("n9")) == 1 })
	eventually(t, "the owner's laptop heard of it", func() bool {
		for _, f := range ownerIO.frames() {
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
		for _, s := range []*session{other, owner} {
			if err := s.chat(raw); err != nil {
				t.Fatal(err)
			}
		}
		res := last[proto.ChatRes](t, otherIO)
		if len(res.Convs)+len(res.Messages)+len(res.Conns) != 0 || in.Op == "send" && res.Err == "" {
			t.Errorf("%s: %+v", in.Op, res)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if ai.asked != asked {
		t.Error("a device started an agent by the chat frame")
	}
	if n := count[proto.Push](otherIO); n != before {
		t.Errorf("the other device got %d events", n-before)
	}
	for _, f := range otherIO.frames() {
		if b, _ := proto.Marshal(f); strings.Contains(string(b), "private") {
			t.Errorf("%T has the owner's words", f)
		}
	}
}
