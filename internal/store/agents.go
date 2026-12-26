// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"cmp"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
)

// Agents (docs/agents.md, migration 13): contacts that are a model, their conversations with the owner, and what they are given of
// them. They have tables of their own and are never in chat_log: an answer grows and can be tried again, and a group has turns.
//
// Messages are always kept. A point says from where on an agent is given them: a "clear" is for everybody in the conversation, a
// "compact" stands for one agent's older part and holds its summary. internal/agents reads them (Memory).

type Agent struct {
	ID      string
	Name    string
	Slug    string // its name in an address ("agent.<slug>"), no other agent's
	Purpose string // what it is for, in the owner's words
	Model   string // the gateway's id, "openai/gpt-5-mini"
	Picture []byte // a small JPEG or PNG; empty: its initials
	Compact bool
	Logins  []string // the phone logins that may write to it on the SIP and XMPP fronts
	Created int64
}

const (
	AgentChat = "agent" // the one conversation with an agent
	GroupChat = "group"

	RoleUser  = "user"
	RoleAgent = "agent"
	RoleNote  = "note" // a line for the owner, no agent is given it

	StateWriting = "writing"
	StateFailed  = "failed"
	StateFull    = "full" // there is no room for more, and older messages are not summed up by themselves
	StateStopped = "stopped"

	PointClear   = "clear"
	PointCompact = "compact"
)

// AgentConv is a conversation with one agent, or a group of several.
type AgentConv struct {
	ID       int64
	Kind     string
	Agent    string // of an AgentChat
	Title    string // the name the owner gave a group; empty: its members' names
	Archived bool
	Turns    string // who has still to speak in a group (internal/agents, Round)
	Created  int64
	Members  []AgentMember
	// for the list of conversations
	Last       string
	LastRole   string
	LastSender string
	LastTS     int64
	LastKinds  string // AgentMsg.Kinds
	Unread     int
}

// AgentMember is an agent in a conversation; one that is gone keeps its name, for what it wrote there.
type AgentMember struct {
	Agent string
	Name  string
	Gone  bool
}

type AgentMsg struct {
	ID     int64  `json:"id"`
	Chat   int64  `json:"chat"`
	Role   string `json:"role"`
	Sender string `json:"sender,omitempty"` // the agent's id; of the owner's message, the phone login it was written with
	Body   string `json:"body"`
	TS     int64  `json:"ts"`
	State  string `json:"state,omitempty"`
	Error  string `json:"error,omitempty"`
	Via    string `json:"via,omitempty"` // the device or login the owner wrote it on
	// Buttons is what an answer in the AI workspace prepared for the owner to open, as JSON (agents.Button)
	Buttons json.RawMessage `json:"buttons,omitempty"`
	// Kinds are those of the owner's data that it may tell something of, with commas between: who reads it may read all of them
	Kinds string `json:"-"`
}

type AgentPoint struct {
	ID      int64
	Chat    int64
	Agent   string // of a compact in a group: whose memory it is
	Kind    string
	Upto    int64
	Summary string
}

func yes(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ---- agents

func (s *Store) Agents() []Agent {
	l := s.agents("")
	slices.SortStableFunc(l, func(a, b Agent) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return l
}

// Agent returns one agent; ok is false when there is none with that id.
func (s *Store) Agent(id string) (Agent, bool) {
	l := s.agents(" WHERE id=?", id)
	if len(l) == 0 {
		return Agent{}, false
	}
	return l[0], true
}

// AgentBySlug returns the agent with an address.
func (s *Store) AgentBySlug(slug string) (Agent, bool) {
	l := s.agents(" WHERE slug=?", slug)
	if len(l) == 0 {
		return Agent{}, false
	}
	return l[0], true
}

// AgentModels is every agent's model, by its id.
func (s *Store) AgentModels() map[string]string {
	out := map[string]string{}
	rows, err := s.db.Query(`SELECT id, COALESCE(model,'') FROM agents`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, m string
		if rows.Scan(&id, &m) == nil {
			out[id] = m
		}
	}
	return out
}

func (s *Store) agents(where string, args ...any) []Agent {
	logins := map[string][]string{}
	if rows, err := s.db.Query(`SELECT agent, login FROM agent_logins ORDER BY login`); err == nil {
		for rows.Next() {
			var a, l string
			if rows.Scan(&a, &l) == nil {
				logins[a] = append(logins[a], l)
			}
		}
		rows.Close()
	}
	rows, err := s.db.Query(`SELECT id, name, slug, COALESCE(purpose,''), COALESCE(model,''), picture, COALESCE(compact,0), COALESCE(created,0) FROM agents`+where+` ORDER BY created, id`, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []Agent{}
	for rows.Next() {
		var a Agent
		var c int
		if rows.Scan(&a.ID, &a.Name, &a.Slug, &a.Purpose, &a.Model, &a.Picture, &c, &a.Created) == nil {
			a.Compact, a.Logins = c != 0, logins[a.ID]
			out = append(out, a)
		}
	}
	return out
}

// SaveAgent keeps a new agent or the changes to one.
func (s *Store) SaveAgent(a Agent) error {
	if a.ID == "" || a.Name == "" || a.Slug == "" {
		return errors.New("an agent needs an id and a name")
	}
	if a.Created == 0 {
		a.Created = time.Now().Unix()
	}
	return s.inTx(func(tx *Tx) error {
		// MariaDB's upsert would write over the agent that has this address
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM agents WHERE slug=? AND id<>?`, a.Slug, a.ID).Scan(&n); err != nil {
			return err
		} else if n > 0 {
			return errors.New("another agent has that address")
		}
		if _, err := tx.Exec(`INSERT INTO agents(id,name,slug,purpose,model,picture,compact,created) VALUES(?,?,?,?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET name=excluded.name, slug=excluded.slug, purpose=excluded.purpose, model=excluded.model, picture=excluded.picture, compact=excluded.compact`,
			a.ID, a.Name, a.Slug, a.Purpose, a.Model, a.Picture, yes(a.Compact), a.Created); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM agent_logins WHERE agent=?`, a.ID); err != nil {
			return err
		}
		for _, l := range a.Logins { // only logins there are: one made later under the same name was not chosen
			if _, err := tx.Exec(`INSERT INTO agent_logins(agent,login) SELECT ?, name FROM sip_users WHERE name=?`, a.ID, l); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteAgent removes an agent, the conversation with it, and what it remembers of groups. What it wrote in a group stays there,
// under its name.
func (s *Store) DeleteAgent(id string) error {
	return s.inTx(func(tx *Tx) error {
		var own []int64
		rows, err := tx.Query(`SELECT id FROM agent_chats WHERE kind='agent' AND agent=?`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var n int64
			if err := rows.Scan(&n); err != nil {
				rows.Close()
				return err
			}
			own = append(own, n)
		}
		rows.Close()
		for _, c := range own {
			if err := dropAgentChat(tx, c); err != nil {
				return err
			}
		}
		for _, q := range []string{
			`UPDATE agent_members SET gone=1, name=(SELECT a.name FROM agents a WHERE a.id=agent_members.agent) WHERE agent=?`,
			`DELETE FROM agent_points WHERE agent=?`,
			`DELETE FROM agent_logins WHERE agent=?`,
			`DELETE FROM agents WHERE id=?`,
		} {
			if _, err := tx.Exec(q, id); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) inTx(f func(*Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// ---- conversations

const agentConvCols = `c.id, c.kind, COALESCE(c.agent,''), COALESCE(c.title,''), COALESCE(c.archived,0), COALESCE(c.turns,''), COALESCE(c.created,0),
	(SELECT COUNT(*) FROM agent_msgs u WHERE u.chat=c.id AND u.role='agent' AND u.state<>'writing' AND u.id>c.read_upto),
	COALESCE(m.body,''), COALESCE(m.role,''), COALESCE(m.sender,''), COALESCE(m.ts,0), COALESCE(m.kinds,'')
	FROM agent_chats c LEFT JOIN agent_msgs m ON m.id=(SELECT MAX(l.id) FROM agent_msgs l WHERE l.chat=c.id AND l.role<>'note' AND l.body<>'')`

// AgentConvs lists the conversations, the newest message first.
func (s *Store) AgentConvs() []AgentConv { return s.agentConvs("") }

// AgentConv returns one conversation; ok is false when there is none with that id.
func (s *Store) AgentConv(id int64) (AgentConv, bool) {
	l := s.agentConvs(" WHERE c.id=?", id)
	if len(l) == 0 {
		return AgentConv{}, false
	}
	return l[0], true
}

func (s *Store) agentConvs(where string, args ...any) []AgentConv {
	members := map[int64][]AgentMember{}
	rows, err := s.db.Query(`SELECT c.chat, c.agent, COALESCE(a.name, c.name, ''), COALESCE(c.gone,0) FROM agent_members c LEFT JOIN agents a ON a.id=c.agent` +
		` ORDER BY c.chat, c.position`)
	if err != nil {
		return nil
	}
	for rows.Next() {
		var chat int64
		var m AgentMember
		var gone int
		if rows.Scan(&chat, &m.Agent, &m.Name, &gone) == nil {
			m.Gone = gone != 0
			members[chat] = append(members[chat], m)
		}
	}
	rows.Close()
	rows, err = s.db.Query(`SELECT `+agentConvCols+where, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []AgentConv{}
	for rows.Next() {
		var c AgentConv
		var arch int
		if rows.Scan(&c.ID, &c.Kind, &c.Agent, &c.Title, &arch, &c.Turns, &c.Created, &c.Unread, &c.Last, &c.LastRole, &c.LastSender, &c.LastTS, &c.LastKinds) != nil {
			continue
		}
		c.Archived, c.Members = arch != 0, members[c.ID]
		if c.LastTS == 0 {
			c.LastTS = c.Created
		}
		out = append(out, c)
	}
	slices.SortStableFunc(out, func(a, b AgentConv) int {
		return cmp.Or(cmp.Compare(b.LastTS, a.LastTS), cmp.Compare(b.ID, a.ID))
	})
	return out
}

// AgentConvOf returns the id of the conversation with an agent, which is made if there is none.
func (s *Store) AgentConvOf(agent string) (int64, error) {
	var id int64
	if s.db.QueryRow(`SELECT id FROM agent_chats WHERE kind='agent' AND agent=? ORDER BY id LIMIT 1`, agent).Scan(&id) == nil {
		return id, nil
	}
	return s.NewAgentConv(AgentChat, agent, "", []string{agent})
}

// NewAgentConv makes a conversation with its members.
func (s *Store) NewAgentConv(kind, agent, title string, members []string) (id int64, err error) {
	err = s.inTx(func(tx *Tx) error {
		if id, err = tx.insertID(`INSERT INTO agent_chats(kind,agent,title,archived,turns,read_upto,created) VALUES(?,?,?,0,'',0,?)`, kind, agent, title, time.Now().Unix()); err != nil {
			return err
		}
		return addMembers(tx, id, members)
	})
	return id, err
}

func addMembers(tx *Tx, chat int64, members []string) error {
	var at int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(position),0) FROM agent_members WHERE chat=?`, chat).Scan(&at); err != nil {
		return err
	}
	for _, m := range members {
		at++
		if _, err := tx.Exec(`INSERT INTO agent_members(chat,agent,position,gone,name) VALUES(?,?,?,0,'') ON CONFLICT(chat,agent) DO UPDATE SET gone=excluded.gone`, chat, m, at); err != nil {
			return err
		}
	}
	return nil
}

// SetAgentMembers makes these the agents of a group; who is not among them any more keeps what it wrote.
func (s *Store) SetAgentMembers(chat int64, members []string) error {
	return s.inTx(func(tx *Tx) error {
		if _, err := tx.Exec(`UPDATE agent_members SET gone=1 WHERE chat=?`, chat); err != nil {
			return err
		}
		return addMembers(tx, chat, members)
	})
}

func (s *Store) SetAgentConvTitle(chat int64, title string) error {
	_, err := s.db.Exec(`UPDATE agent_chats SET title=? WHERE id=?`, title, chat)
	return err
}

func (s *Store) ArchiveAgentConv(chat int64, on bool) error {
	_, err := s.db.Exec(`UPDATE agent_chats SET archived=? WHERE id=?`, yes(on), chat)
	return err
}

// SetAgentTurns keeps who has still to speak in a group.
func (s *Store) SetAgentTurns(chat int64, turns string) error {
	_, err := s.db.Exec(`UPDATE agent_chats SET turns=? WHERE id=?`, turns, chat)
	return err
}

// ReadAgentConv marks a conversation read; whether anything was unread.
func (s *Store) ReadAgentConv(chat int64) (bool, error) {
	var last int64
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(id),0) FROM agent_msgs WHERE chat=? AND role='agent' AND state<>'writing'`, chat).Scan(&last); err != nil {
		return false, err
	}
	res, err := s.db.Exec(`UPDATE agent_chats SET read_upto=? WHERE id=? AND read_upto<?`, last, chat, last)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// DeleteAgentConv removes a conversation and all that was kept of it.
func (s *Store) DeleteAgentConv(chat int64) error {
	return s.inTx(func(tx *Tx) error { return dropAgentChat(tx, chat) })
}

func dropAgentChat(tx *Tx, chat int64) error {
	for _, t := range []string{"agent_msgs", "agent_points", "agent_members"} {
		if _, err := tx.Exec(`DELETE FROM `+t+` WHERE chat=?`, chat); err != nil {
			return err
		}
	}
	_, err := tx.Exec(`DELETE FROM agent_chats WHERE id=?`, chat)
	return err
}

// ---- messages

const agentMsgCols = `id, chat, role, COALESCE(sender,''), COALESCE(body,''), COALESCE(ts,0), COALESCE(state,''), COALESCE(error,''), COALESCE(via,''), COALESCE(buttons,''), COALESCE(kinds,'') FROM agent_msgs`

func (s *Store) agentMsgs(where string, args ...any) []AgentMsg {
	rows, err := s.db.Query(`SELECT `+agentMsgCols+` WHERE `+where, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []AgentMsg{}
	for rows.Next() {
		var m AgentMsg
		var buttons string
		if rows.Scan(&m.ID, &m.Chat, &m.Role, &m.Sender, &m.Body, &m.TS, &m.State, &m.Error, &m.Via, &buttons, &m.Kinds) == nil {
			if buttons != "" {
				m.Buttons = json.RawMessage(buttons)
			}
			out = append(out, m)
		}
	}
	return out
}

var ErrNoAgentConv = errors.New("no such conversation")

// AddAgentMsgs keeps messages of one conversation, all or none, and returns them with their ids. A conversation that was archived
// is among the others again once the owner writes in it.
func (s *Store) AddAgentMsgs(chat int64, ms ...AgentMsg) ([]AgentMsg, error) {
	err := s.inTx(func(tx *Tx) error {
		var n int
		if tx.QueryRow(`SELECT COUNT(*) FROM agent_chats WHERE id=?`, chat).Scan(&n); n == 0 {
			return ErrNoAgentConv // deleted this moment
		}
		for i := range ms {
			m := &ms[i]
			m.Chat = chat
			if m.TS == 0 {
				m.TS = time.Now().Unix()
			}
			var err error
			if m.ID, err = tx.insertID(`INSERT INTO agent_msgs(chat,role,sender,body,ts,state,error,via,kinds) VALUES(?,?,?,?,?,?,?,?,?)`,
				m.Chat, m.Role, m.Sender, m.Body, m.TS, m.State, m.Error, m.Via, m.Kinds); err != nil {
				return err
			}
			if m.Role == RoleUser {
				if _, err := tx.Exec(`UPDATE agent_chats SET archived=0 WHERE id=?`, chat); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return ms, err
}

// SetAgentMsg changes a message's text and state.
func (s *Store) SetAgentMsg(id int64, body, state, why string) error {
	_, err := s.db.Exec(`UPDATE agent_msgs SET body=?, state=?, error=? WHERE id=?`, body, state, why, id)
	return err
}

// SetAgentButtons keeps what an answer prepared.
func (s *Store) SetAgentButtons(id int64, buttons json.RawMessage) error {
	_, err := s.db.Exec(`UPDATE agent_msgs SET buttons=? WHERE id=?`, string(buttons), id)
	return err
}

// SetAgentKinds keeps of which kinds a message may tell something.
func (s *Store) SetAgentKinds(id int64, kinds string) error {
	_, err := s.db.Exec(`UPDATE agent_msgs SET kinds=? WHERE id=?`, kinds, id)
	return err
}

// AgentKinds are the kinds that a conversation's messages above an id have, each message's own as it is kept.
func (s *Store) AgentKinds(chat, after int64) ([]string, error) {
	rows, err := s.db.Query(`SELECT DISTINCT kinds FROM agent_msgs WHERE chat=? AND id>? AND kinds IS NOT NULL`, chat, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) DeleteAgentMsg(id int64) error {
	_, err := s.db.Exec(`DELETE FROM agent_msgs WHERE id=?`, id)
	return err
}

// AgentMsgsBefore returns the newest messages of a conversation with an id below before (0: the newest of all), oldest first.
func (s *Store) AgentMsgsBefore(chat, before int64, limit int) []AgentMsg {
	if before <= 0 {
		before = math.MaxInt64
	}
	out := s.agentMsgs(`chat=? AND id<? ORDER BY id DESC LIMIT ?`, chat, before, limit)
	slices.Reverse(out)
	return out
}

// AgentMsgsAfter returns a conversation's messages with an id above after, oldest first; the newest of them when there are more than limit.
func (s *Store) AgentMsgsAfter(chat, after int64, limit int) []AgentMsg {
	out := s.agentMsgs(`chat=? AND id>? ORDER BY id DESC LIMIT ?`, chat, after, limit)
	slices.Reverse(out)
	return out
}

// EachAgentMsg gives f the messages of all conversations, the newest first (20,000 at most). f must not use the store.
func (s *Store) EachAgentMsg(f func(chat int64, body, kinds string)) {
	rows, err := s.db.Query(`SELECT chat, COALESCE(body,''), COALESCE(kinds,'') FROM agent_msgs WHERE role<>'note' ORDER BY id DESC LIMIT 20000`)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var chat int64
		var body, kinds string
		if rows.Scan(&chat, &body, &kinds) == nil {
			f(chat, body, kinds)
		}
	}
}

// CutAgentMsgs ends the answers a server that went away was writing, so that none seems to go on, and returns them.
func (s *Store) CutAgentMsgs(why string) []AgentMsg {
	cut := s.agentMsgs(`state='writing' ORDER BY id`)
	for i := range cut {
		cut[i].State, cut[i].Error = StateFailed, why
		s.SetAgentMsg(cut[i].ID, cut[i].Body, StateFailed, why)
	}
	return cut
}

// ---- points

func (s *Store) AgentPoints(chat int64) []AgentPoint {
	rows, err := s.db.Query(`SELECT id, chat, COALESCE(agent,''), kind, COALESCE(upto,0), COALESCE(summary,'') FROM agent_points WHERE chat=? ORDER BY id`, chat)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []AgentPoint{}
	for rows.Next() {
		var p AgentPoint
		if rows.Scan(&p.ID, &p.Chat, &p.Agent, &p.Kind, &p.Upto, &p.Summary) == nil {
			out = append(out, p)
		}
	}
	return out
}

// AddAgentPoint keeps a point. The summaries a clear forgets, and the one a newer summary took in, are deleted with it.
func (s *Store) AddAgentPoint(p AgentPoint) error {
	return s.inTx(func(tx *Tx) error {
		var n int
		if tx.QueryRow(`SELECT COUNT(*) FROM agent_chats WHERE id=?`, p.Chat).Scan(&n); n == 0 {
			return ErrNoAgentConv
		}
		var err error
		if p.Kind == PointClear {
			_, err = tx.Exec(`DELETE FROM agent_points WHERE chat=?`, p.Chat)
		} else {
			_, err = tx.Exec(`DELETE FROM agent_points WHERE chat=? AND kind='compact' AND agent=?`, p.Chat, p.Agent)
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO agent_points(chat,agent,kind,upto,summary,created) VALUES(?,?,?,?,?,?)`, p.Chat, p.Agent, p.Kind, p.Upto, p.Summary, time.Now().Unix())
		return err
	})
}

// insertID is Store.insertID inside a transaction.
func (t *Tx) insertID(q string, args ...any) (id int64, err error) {
	if t.d == Postgres {
		err = t.QueryRow(q+` RETURNING id`, args...).Scan(&id)
		return id, err
	}
	res, err := t.Exec(q, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// AgentSlug is a name as an address can have it: small letters, digits and dashes.
func AgentSlug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 32 {
		s = strings.Trim(s[:32], "-")
	}
	if s == "" {
		return "agent" // a name in other letters
	}
	return s
}
