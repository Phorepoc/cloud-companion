// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package store

import "encoding/json"

// NodeState is what a device last announced (proto.Node): the commands others may run on it and the topics it syncs. Kept so
// other devices see what an offline device allows, and so a reconnect needs nothing but the next announcement.
type NodeState struct {
	Dev     string
	Caps    []string
	Sync    []string
	Info    map[string]string
	Updated int64
}

func (s *Store) SaveNode(n NodeState) error {
	c, _ := json.Marshal(n.Caps)
	y, _ := json.Marshal(n.Sync)
	i, _ := json.Marshal(n.Info)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM device_nodes WHERE dev=?`, n.Dev); err != nil {
		tx.Rollback()
		return err
	}
	if _, err := tx.Exec(`INSERT INTO device_nodes(dev,caps,sync,info,updated) VALUES(?,?,?,?,?)`, n.Dev, string(c), string(y), string(i), nowUnix()); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Nodes returns every announced node, by device id.
func (s *Store) Nodes() (map[string]NodeState, error) {
	rows, err := s.db.Query(`SELECT dev,COALESCE(caps,''),COALESCE(sync,''),COALESCE(info,''),COALESCE(updated,0) FROM device_nodes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]NodeState{}
	for rows.Next() {
		var n NodeState
		var c, y, i string
		if err := rows.Scan(&n.Dev, &c, &y, &i, &n.Updated); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(c), &n.Caps)
		json.Unmarshal([]byte(y), &n.Sync)
		json.Unmarshal([]byte(i), &n.Info)
		out[n.Dev] = n
	}
	return out, rows.Err()
}
