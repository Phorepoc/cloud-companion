// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package agents

import (
	"context"
	"slices"
	"strings"

	"github.com/phorepoc/cloud-companion/internal/chat"
	"github.com/phorepoc/cloud-companion/internal/store"
)

// Conn is the agents as a chat connection: a phone on the SIP or XMPP front writes to "agent.<name>" and has the answer as a message
// from there. Which logins may is chosen for each agent, none at first; to any other login the address does not exist.
//
// No message goes round in circles. Only chat.Hub.Send comes here, with what a signed-in login wrote; what arrives on a connection goes
// through Hub.In, which leads to logins and never here, whatever its text or its sender looks like. The answer goes to the login that
// asked, once, and an agent has no way to send anything itself.
type Conn struct {
	E   *Engine
	hub *chat.Hub
}

const connID = "agent"

func (*Conn) ID() string           { return connID }
func (*Conn) Label() string        { return "Agents" }
func (c *Conn) SetHub(h *chat.Hub) { c.hub = h }

// Reached says whether the owner chose the login for the agent with the address peer.
func (c *Conn) Reached(login, peer string) bool {
	a, ok := c.E.St.AgentBySlug(strings.ToLower(peer))
	return ok && slices.Contains(a.Logins, login)
}

// Send has the agent with the address peer answer what the login from wrote.
func (c *Conn) Send(_ context.Context, from, peer, body, _ string) error {
	if !c.Reached(from, peer) {
		return chat.ErrNoRoute
	}
	a, _ := c.E.St.AgentBySlug(strings.ToLower(peer))
	id, err := c.E.Open(a.ID)
	if err != nil {
		return chat.ErrUnavailable
	}
	err = c.E.Send(id, body, Origin{Via: from, Login: from, Done: func(agent, text string) {
		a, ok := c.E.St.Agent(agent)
		if !ok || !slices.Contains(a.Logins, from) { // the login is gone, or not chosen any more
			return
		}
		if err := c.hub.In(store.ChatMessage{Conn: connID, Peer: a.Slug, PeerName: a.Name, ToLogin: from, Body: text}); err != nil {
			c.E.Log.Warn("agents: an answer did not reach its login", "err", err)
		}
	}})
	if err != nil {
		return chat.ErrUnavailable
	}
	return nil
}
