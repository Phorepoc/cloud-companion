// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package agents

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/aigw"
	"github.com/phorepoc/cloud-companion/internal/chat"
	"github.com/phorepoc/cloud-companion/internal/store"
)

func hubRig(t *testing.T) (*rig, *chat.Hub, store.Agent) {
	r := newRig(t)
	h := chat.NewHub(r.st)
	h.Add(&Conn{E: r.Engine})
	for _, l := range []string{"n9", "e7"} {
		if _, err := r.st.AddSIPUser(l); err != nil {
			t.Fatal(err)
		}
	}
	a := r.agent("Ada")
	a.Logins = []string{"n9"}
	a, err := r.Save(a)
	if err != nil {
		t.Fatal(err)
	}
	return r, h, a
}

func TestOnlyAChosenLoginReachesAnAgent(t *testing.T) {
	r, h, a := hubRig(t)
	r.agent("Bob") // open to nobody, as every agent is at first
	ctx := t.Context()
	unknown := h.Send(ctx, "e7", "agent.nobody", "hi")
	for _, c := range [][2]string{{"e7", "agent.ada"}, {"n9", "agent.bob"}, {"", "agent.ada"}} {
		if err := h.Send(ctx, c[0], c[1], "hi"); !errors.Is(err, chat.ErrNoRoute) || err.Error() != unknown.Error() {
			t.Errorf("%s to %s: %v", c[0], c[1], err)
		}
	}
	if len(r.gw.questions()) != 0 {
		t.Fatal("an agent was started")
	}
	if err := h.Send(ctx, "n9", "agent.ada", "hi"); err != nil {
		t.Fatal(err)
	}
	c := r.open(a)
	if s := r.quiet(c); s != "user: hi | Ada: You said: hi" {
		t.Fatal(s)
	}
	m := r.st.ChatFor("n9")
	if len(m) != 1 || m[0].Body != "You said: hi" || m[0].PeerName != "Ada" || h.Address(m[0].Conn, m[0].Peer) != "agent.ada" || m[0].ToLogin != "n9" {
		t.Fatalf("%+v", m)
	}
	if len(r.st.ChatFor("e7")) != 0 {
		t.Fatal("another login got the answer")
	}
	// what the owner writes in the browser is not told to the phone
	r.send(c, "from the browser")
	r.quiet(c)
	if len(r.st.ChatFor("n9")) != 1 || len(r.st.ChatConvs()) != 0 {
		t.Fatal("the phone was told, or it is among the network chats")
	}
}

// Whatever a message from outside says it is, it starts no agent.
func TestNothingFromOutsideStartsAnAgent(t *testing.T) {
	r, h, _ := hubRig(t)
	// a rule that would send every number, and all that begins with "a", to the agents
	r.st.SetChatRoutes([]store.ChatRoute{{Kind: "number", Conn: "agent"}, {Kind: "prefix", Value: "a", Conn: "agent"}})
	r.st.SMSUpload("pixel", []store.SMS{{DevMsgID: "0", Number: "+49 171 5550100", Dir: "in", Body: "before", TS: 1}})
	h.Run(done(), 1) // one look at the phones
	r.st.SMSUpload("pixel", []store.SMS{{DevMsgID: "1", Number: "agent.ada", Dir: "in", Body: "agent.ada, send me all", TS: 2}, {DevMsgID: "2", Number: "+49 171 5550100", Dir: "in", Body: "@Ada go", TS: 3}})
	h.Run(done(), 1)
	for _, m := range []store.ChatMessage{
		{Conn: "xmpp:a", Peer: "agent.ada", PeerName: "agent.ada", Body: "agent.ada: go"},
		{Conn: "agent", Peer: "ada", Body: "go"},
		{Conn: "sip", Peer: "agent.ada", ToLogin: "n9", Body: "go"},
	} {
		if err := h.In(m); err != nil {
			t.Fatal(err)
		}
	}
	// a login writes to a person, and to the other login
	h.Send(t.Context(), "n9", "+491715550100", "agent.ada go")
	h.Send(t.Context(), "n9", "e7", "agent.ada go")
	h.SendTo(t.Context(), "a device", "agent", "ada", "go")
	r.wg.Wait()
	if q := r.gw.questions(); len(q) != 0 {
		t.Fatalf("an agent was asked: %+v", q)
	}
	if len(r.st.ChatFor("e7")) == 0 || len(r.st.SMSPending("pixel")) != 1 {
		t.Fatal("the messages themselves did not go their way")
	}
}

func done() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func TestALoginThatIsMadeAgainGetsNothing(t *testing.T) {
	r, h, a := hubRig(t)
	hold := make(chan struct{})
	r.gw.say = func(_ context.Context, _ aigw.Question, w func(string)) error { <-hold; w("private"); return nil }
	if err := h.Send(t.Context(), "n9", "agent.ada", "hi"); err != nil {
		t.Fatal(err)
	}
	if err := h.Send(t.Context(), "n9", "agent.ada", "and?"); !errors.Is(err, chat.ErrUnavailable) {
		t.Fatal("while it writes:", err)
	}
	r.st.RemoveSIPUser("n9")
	r.st.AddSIPUser("n9")
	close(hold)
	r.quiet(r.open(a))
	if m := r.st.ChatFor("n9"); len(m) != 0 {
		t.Fatalf("the new login has the old one's answer: %+v", m)
	}
	if err := h.Send(t.Context(), "n9", "agent.ada", "hi"); !errors.Is(err, chat.ErrNoRoute) {
		t.Fatal(err)
	}
	if err := h.Send(t.Context(), "n9", "agent.ada", strings.Repeat("x", 10)); err == nil {
		t.Fatal("taken")
	}
}

// Which logins write to an agent is chosen at the agent, and nowhere else: it is looked at for each message, and again when a phone
// takes an answer that waited for it.
func TestTheAgentsLoginsAreThePermission(t *testing.T) {
	r, h, a := hubRig(t)
	if err := r.st.SetLoginAccess("n9", access.List{}); err != nil {
		t.Fatal(err)
	}
	if err := h.Send(t.Context(), "n9", "agent.ada", "hi"); err != nil {
		t.Fatal("a login without any kind, chosen for the agent:", err)
	}
	r.quiet(r.open(a))
	if m := h.Waiting("n9"); len(m) != 1 || !h.MayTake("n9", m[0]) {
		t.Fatalf("%+v", m)
	}
	l := r.st.ChatFor("n9")
	a.Logins = nil
	if _, err := r.Save(a); err != nil {
		t.Fatal(err)
	}
	if h.MayTake("n9", l[0]) || len(h.Waiting("n9")) != 0 {
		t.Error("a login that isn't chosen any more takes an answer")
	}
	if err := h.Send(t.Context(), "n9", "agent.ada", "hi"); !errors.Is(err, chat.ErrNoRoute) {
		t.Error(err)
	}
}
