// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"math"
	"slices"
	"time"
)

// Chat history (2026-11-26, docs/nodes.md): every message on a chat connection, both ways, kept so a device that syncs
// "chat" (the phone's Messaging) shows whole conversations, not only what arrived while it listened. The inbox
// (chat_inbox) stays what the SIP and XMPP fronts deliver from; this is what nodes read.

type ChatLine struct {
	ID       int64  `json:"id"`
	Conn     string `json:"conn"`
	Peer     string `json:"peer"`
	PeerName string `json:"peer_name,omitempty"`
	Dir      string `json:"dir"` // in | out
	Body     string `json:"body"`
	TS       int64  `json:"ts"`
	Unread   bool   `json:"unread,omitempty"`
	Via      string `json:"via,omitempty"` // for out: the device or login that wrote it
}

// ChatLog records a message; an incoming one is unread until read on any device. Returns its id.
func (s *Store) ChatLog(m ChatLine) (int64, error) {
	if m.TS == 0 {
		m.TS = time.Now().Unix()
	}
	unread := 0
	if m.Dir == "in" {
		unread = 1
	}
	var id int64
	err := s.insertID(&id, `INSERT INTO chat_log(conn,peer,peer_name,dir,body,ts,unread,via) VALUES(?,?,?,?,?,?,?,?)`,
		m.Conn, m.Peer, m.PeerName, m.Dir, m.Body, m.TS, unread, m.Via)
	return id, err
}

// ChatConv is one conversation: the last message, how many are unread, the newest name the peer had.
type ChatConv struct {
	Conn     string `json:"conn"`
	Peer     string `json:"peer"`
	PeerName string `json:"peer_name"`
	Last     string `json:"last"`
	LastDir  string `json:"last_dir"`
	LastTS   int64  `json:"last_ts"`
	LastID   int64  `json:"last_id"`
	Unread   int    `json:"unread"`
}

// ChatConvs lists the conversations, newest first, leaving out the connections named in [skip].
func (s *Store) ChatConvs(skip ...string) []ChatConv {
	rows, err := s.db.Query(`SELECT l.conn, l.peer, COALESCE(l.body,''), l.dir, COALESCE(l.ts,0), l.id,
		(SELECT COUNT(*) FROM chat_log u WHERE u.conn=l.conn AND u.peer=l.peer AND u.unread=1),
		COALESCE((SELECT n.peer_name FROM chat_log n WHERE n.conn=l.conn AND n.peer=l.peer AND n.peer_name IS NOT NULL AND n.peer_name!='' ORDER BY n.id DESC LIMIT 1),'')
		FROM chat_log l WHERE l.id IN (SELECT MAX(id) FROM chat_log GROUP BY conn, peer) ORDER BY l.id DESC`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []ChatConv{}
	for rows.Next() {
		var c ChatConv
		if rows.Scan(&c.Conn, &c.Peer, &c.Last, &c.LastDir, &c.LastTS, &c.LastID, &c.Unread, &c.PeerName) != nil {
			continue
		}
		keep := true
		for _, k := range skip {
			if c.Conn == k {
				keep = false
			}
		}
		if keep {
			out = append(out, c)
		}
	}
	return out
}

// ChatThread returns a conversation's messages after the id [after], oldest first, at most [limit].
func (s *Store) ChatThread(conn, peer string, after int64, limit int) []ChatLine {
	rows, err := s.db.Query(`SELECT id,conn,peer,COALESCE(peer_name,''),dir,COALESCE(body,''),COALESCE(ts,0),COALESCE(unread,0),COALESCE(via,'')
		FROM chat_log WHERE conn=? AND peer=? AND id>? ORDER BY id LIMIT ?`, conn, peer, after, limit)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []ChatLine{}
	for rows.Next() {
		var m ChatLine
		var u int
		if rows.Scan(&m.ID, &m.Conn, &m.Peer, &m.PeerName, &m.Dir, &m.Body, &m.TS, &u, &m.Via) == nil {
			m.Unread = u == 1
			out = append(out, m)
		}
	}
	return out
}

// ChatBefore returns the newest [limit] messages of a conversation with an id below [before], oldest first; with a
// [before] that is not positive, the newest of all.
func (s *Store) ChatBefore(conn, peer string, before int64, limit int) []ChatLine {
	if before <= 0 {
		before = math.MaxInt64
	}
	rows, err := s.db.Query(`SELECT id,conn,peer,COALESCE(peer_name,''),dir,COALESCE(body,''),COALESCE(ts,0),COALESCE(unread,0),COALESCE(via,'')
		FROM chat_log WHERE conn=? AND peer=? AND id<? ORDER BY id DESC LIMIT ?`, conn, peer, before, limit)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []ChatLine{}
	for rows.Next() {
		var m ChatLine
		var u int
		if rows.Scan(&m.ID, &m.Conn, &m.Peer, &m.PeerName, &m.Dir, &m.Body, &m.TS, &u, &m.Via) == nil {
			m.Unread = u == 1
			out = append(out, m)
		}
	}
	slices.Reverse(out)
	return out
}

// ChatRead marks a conversation read; returns whether anything was unread.
func (s *Store) ChatRead(conn, peer string) (bool, error) {
	res, err := s.db.Exec(`UPDATE chat_log SET unread=0 WHERE conn=? AND peer=? AND unread=1`, conn, peer)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// insertID runs an INSERT and puts the new row's id in [id] (pgx has no LastInsertId: RETURNING there).
func (s *Store) insertID(id *int64, q string, args ...any) error {
	if s.d == Postgres {
		return s.db.QueryRow(q+` RETURNING id`, args...).Scan(id)
	}
	res, err := s.db.Exec(q, args...)
	if err != nil {
		return err
	}
	*id, err = res.LastInsertId()
	return err
}
