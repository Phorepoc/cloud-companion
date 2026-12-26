// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func agent(t *testing.T, st *Store, id, name string) Agent {
	t.Helper()
	a := Agent{ID: id, Name: name, Slug: AgentSlug(name), Purpose: "Answers", Model: "local/m", Compact: true}
	if err := st.SaveAgent(a); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestAgentsAndTheirConversation(t *testing.T) {
	st := OpenTest(t)
	a := agent(t, st, "a1", "Home server")
	if l := st.Agents(); len(l) != 1 || l[0].Slug != "home-server" || !l[0].Compact || l[0].Created == 0 || len(l[0].Logins) != 0 {
		t.Fatalf("%+v", l)
	}
	a.Name, a.Picture = "House", []byte{0, 1, 255}
	if err := st.SaveAgent(a); err != nil {
		t.Fatal(err)
	}
	if got, ok := st.Agent("a1"); !ok || got.Name != "House" || string(got.Picture) != "\x00\x01\xff" {
		t.Fatalf("%+v", got)
	}
	if err := st.SaveAgent(Agent{ID: "a2", Name: "House", Slug: a.Slug}); err == nil {
		t.Fatal("two agents have one address")
	}
	c, err := st.AgentConvOf("a1")
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := st.AgentConvOf("a1"); again != c {
		t.Fatal("a second conversation with one agent")
	}
	ms, err := st.AddAgentMsgs(c, AgentMsg{Role: RoleUser, Body: "Hello", Via: "Laptop"}, AgentMsg{Role: RoleAgent, Sender: "a1", State: StateWriting})
	if err != nil || ms[1].ID <= ms[0].ID {
		t.Fatal(ms, err)
	}
	if v, _ := st.AgentConv(c); v.Last != "Hello" || v.LastRole != RoleUser || v.Unread != 0 || len(v.Members) != 1 || v.Members[0].Name != "House" {
		t.Fatalf("%+v", v)
	}
	st.SetAgentMsg(ms[1].ID, "Hi 👋", "", "")
	if v, _ := st.AgentConv(c); v.Last != "Hi 👋" || v.Unread != 1 {
		t.Fatalf("%+v", v)
	}
	if ok, _ := st.ReadAgentConv(c); !ok {
		t.Fatal("nothing marked read")
	}
	if ok, _ := st.ReadAgentConv(c); ok {
		t.Fatal("read twice")
	}
	st.ArchiveAgentConv(c, true)
	if v, _ := st.AgentConv(c); !v.Archived || v.Unread != 0 {
		t.Fatalf("%+v", v)
	}
	st.AddAgentMsgs(c, AgentMsg{Role: RoleUser, Body: "Again"})
	if v, _ := st.AgentConv(c); v.Archived {
		t.Fatal("still archived after a message")
	}
	if l := st.AgentMsgsBefore(c, 0, 2); len(l) != 2 || l[1].Body != "Again" {
		t.Fatalf("%+v", l)
	}
	if l := st.AgentMsgsBefore(c, ms[1].ID, 10); len(l) != 1 || l[0].Via != "Laptop" {
		t.Fatalf("%+v", l)
	}
	if l := st.AgentMsgsAfter(c, ms[0].ID, 10); len(l) != 2 {
		t.Fatalf("%+v", l)
	}
	if len(st.ChatConvs()) != 0 {
		t.Fatal("an agent's texts are among the network chats")
	}
	if err := st.DeleteAgentConv(c); err != nil {
		t.Fatal(err)
	}
	if len(st.AgentConvs()) != 0 || len(st.AgentMsgsBefore(c, 0, 10)) != 0 || len(st.Agents()) != 1 {
		t.Fatal("a deleted conversation left something, or took the agent with it")
	}
	if _, err := st.AddAgentMsgs(c, AgentMsg{Role: RoleAgent, Body: "late"}); err != ErrNoAgentConv {
		t.Fatal("a message was kept for a deleted conversation:", err)
	}
}

func TestDeletingAnAgentKeepsWhatItWroteInAGroup(t *testing.T) {
	st := OpenTest(t)
	agent(t, st, "a1", "Ada")
	agent(t, st, "a2", "Bob")
	own, _ := st.AgentConvOf("a1")
	st.AddAgentMsgs(own, AgentMsg{Role: RoleUser, Body: "x"})
	g, err := st.NewAgentConv(GroupChat, "", "Plans", []string{"a1", "a2"})
	if err != nil {
		t.Fatal(err)
	}
	st.AddAgentMsgs(g, AgentMsg{Role: RoleAgent, Sender: "a1", Body: "from Ada"})
	st.AddAgentPoint(AgentPoint{Chat: g, Agent: "a1", Kind: PointCompact, Upto: 1, Summary: "s"})
	if err := st.DeleteAgent("a1"); err != nil {
		t.Fatal(err)
	}
	if l := st.AgentConvs(); len(l) != 1 || l[0].ID != g || !l[0].Members[0].Gone || l[0].Members[0].Name != "Ada" || l[0].Members[1].Gone {
		t.Fatalf("%+v", l)
	}
	if len(st.AgentMsgsBefore(own, 0, 9)) != 0 || len(st.AgentPoints(g)) != 0 || len(st.AgentMsgsBefore(g, 0, 9)) != 1 {
		t.Fatal("the wrong things were deleted")
	}
	agent(t, st, "a3", "Cy")
	st.SetAgentMembers(g, []string{"a3"})
	if v, _ := st.AgentConv(g); len(v.Members) != 3 || !v.Members[1].Gone || v.Members[2].Gone || v.Members[2].Agent != "a3" {
		t.Fatalf("%+v", v)
	}
}

func TestPointsReplaceWhatTheyStandFor(t *testing.T) {
	st := OpenTest(t)
	g, _ := st.NewAgentConv(GroupChat, "", "", []string{"a", "b"})
	for _, p := range []AgentPoint{{Agent: "a", Kind: PointCompact, Upto: 3, Summary: "a1"}, {Agent: "b", Kind: PointCompact, Upto: 3, Summary: "b1"}, {Agent: "a", Kind: PointCompact, Upto: 6, Summary: "a2"}} {
		p.Chat = g
		if err := st.AddAgentPoint(p); err != nil {
			t.Fatal(err)
		}
	}
	if l := st.AgentPoints(g); len(l) != 2 || l[0].Summary != "b1" || l[1].Summary != "a2" {
		t.Fatalf("%+v", l)
	}
	st.AddAgentPoint(AgentPoint{Chat: g, Kind: PointClear, Upto: 9})
	if l := st.AgentPoints(g); len(l) != 1 || l[0].Kind != PointClear || l[0].Upto != 9 {
		t.Fatalf("a clear left a summary: %+v", l)
	}
}

func TestAnswersCutByARestart(t *testing.T) {
	st := OpenTest(t)
	c, _ := st.NewAgentConv(AgentChat, "a", "", nil)
	st.AddAgentMsgs(c, AgentMsg{Role: RoleAgent, Body: "half", State: StateWriting}, AgentMsg{Role: RoleAgent, Body: "whole"})
	if cut := st.CutAgentMsgs("restarted"); len(cut) != 1 || cut[0].Body != "half" {
		t.Fatalf("%+v", cut)
	}
	if l := st.AgentMsgsBefore(c, 0, 9); l[0].State != StateFailed || l[0].Body != "half" || l[0].Error != "restarted" || l[1].State != "" {
		t.Fatalf("%+v", l)
	}
}

// Which phone logins may write to an agent goes with the login: one made again under the same name was not chosen.
func TestALoginMadeAgainIsNotChosen(t *testing.T) {
	st := OpenTest(t)
	a := agent(t, st, "a1", "Ada")
	st.AddSIPUser("n9")
	a.Logins = []string{"n9", "nobody"}
	if err := st.SaveAgent(a); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Agent("a1"); len(got.Logins) != 1 || got.Logins[0] != "n9" {
		t.Fatalf("%v", got.Logins)
	}
	st.AddSIPUser("nobody")
	st.RemoveSIPUser("n9")
	st.AddSIPUser("n9")
	if got, _ := st.Agent("a1"); len(got.Logins) != 0 {
		t.Fatalf("%v", got.Logins)
	}
}

func TestAgentSlug(t *testing.T) {
	for in, want := range map[string]string{"Home server": "home-server", "  Ada! ": "ada", "Köchin": "k-chin", "Αθηνά": "agent", "a--b": "a-b", "abcdefghijklmnopqrstuvwxyz01234 6789": "abcdefghijklmnopqrstuvwxyz01234"} {
		if got := AgentSlug(in); got != want {
			t.Errorf("AgentSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

// A database at schema version 12 opens, keeps its chats and has room for agents.
func TestMigration13AddsAgents(t *testing.T) {
	p := filepath.Join(t.TempDir(), "v12.db")
	st, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	st.AddSIPUser("n9")
	st.ChatLog(ChatLine{Conn: "xmpp:a", Peer: "bob", Dir: "in", Body: "kept", TS: 5})
	st.Close()
	old, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`DROP TABLE agents`, `DROP TABLE agent_logins`, `DROP TABLE agent_chats`, `DROP TABLE agent_members`, `DROP TABLE agent_msgs`, `DROP TABLE agent_points`,
		`DELETE FROM schema_migrations WHERE version=13`} {
		if _, err := old.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	old.Close()
	st, err = Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if l := st.ChatConvs(); len(l) != 1 || l[0].Last != "kept" {
		t.Fatalf("%+v", l)
	}
	agent(t, st, "a1", "Ada")
	if _, err := st.AgentConvOf("a1"); err != nil {
		t.Fatal(err)
	}
}

// A database at schema version 13 opens, keeps its conversations and has room for the AI workspace.
func TestMigration14AddsTheWorkspace(t *testing.T) {
	p := filepath.Join(t.TempDir(), "v12.db")
	st, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	agent(t, st, "a1", "Ada")
	c, _ := st.AgentConvOf("a1")
	st.AddAgentMsgs(c, AgentMsg{Role: RoleUser, Body: "kept"})
	st.Close()
	old, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`DROP TABLE workspace_items`, `DROP TABLE workspace_apps`, `ALTER TABLE agent_msgs DROP COLUMN buttons`, `ALTER TABLE agent_msgs DROP COLUMN kinds`, `DELETE FROM schema_migrations WHERE version=14`} {
		if _, err := old.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	old.Close()
	if st, err = Open(p); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if l := st.AgentMsgsBefore(c, 0, 10); len(l) != 1 || l[0].Body != "kept" || l[0].Buttons != nil {
		t.Fatalf("%+v", l)
	}
	if err := st.AddToWorkspace([]WorkspaceItem{{Kind: "file", Ref: "a.txt"}}, []string{"calendar"}); err != nil || len(st.WorkspaceItems()) != 1 {
		t.Fatal(err)
	}
}

func TestWhatIsInTheWorkspace(t *testing.T) {
	st := OpenTest(t)
	long := strings.Repeat("ä", 20_000)
	if err := st.AddToWorkspace([]WorkspaceItem{{Kind: "file", Ref: "a/ö.txt", Name: "ö.txt", Source: "Files"}, {Kind: "text", Body: long, Name: "ä"}}, []string{"calendar"}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddToWorkspace(nil, []string{"calendar"}); err != nil {
		t.Fatal(err)
	}
	l := st.WorkspaceItems()
	if len(l) != 2 || l[0].Ref != "a/ö.txt" || l[0].Source != "Files" || l[0].Added == 0 || l[1].Body != long || l[0].ID == l[1].ID || len(st.WorkspaceApps()) != 1 {
		t.Fatalf("%+v", l)
	}
	if err := st.TakeOutOfWorkspace([]int64{l[0].ID, 99}, []string{"calendar"}); err != nil || len(st.WorkspaceItems()) != 1 || len(st.WorkspaceApps()) != 0 {
		t.Fatal(err)
	}
	st.AddToWorkspace(nil, []string{"calendar"})
	if err := st.EmptyWorkspace(); err != nil || len(st.WorkspaceItems())+len(st.WorkspaceApps()) != 0 {
		t.Fatal(err)
	}
	agent(t, st, "a1", "Ada")
	c, _ := st.AgentConvOf("a1")
	ms, _ := st.AddAgentMsgs(c, AgentMsg{Role: RoleAgent, Body: "x"})
	if err := st.SetAgentButtons(ms[0].ID, []byte(`[{"button":"1"}]`)); err != nil {
		t.Fatal(err)
	}
	if got := st.AgentMsgsBefore(c, 0, 1); string(got[0].Buttons) != `[{"button":"1"}]` {
		t.Fatalf("%s", got[0].Buttons)
	}
}
