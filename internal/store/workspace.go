// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package store

import "time"

// What is in the AI workspace (migration 14): things of the owner's that its agents may read, and apps whose smart feature they may
// use. The agents themselves are the members of its conversation. A thing is what it points to; only text that came from outside is
// kept itself.

type WorkspaceItem struct {
	ID     int64
	Kind   string // event | mail | file | post | chat | text
	Ref    string // which one: an address, an id, a path
	Name   string // as it was called when it was put in
	Source string // where it is from, for a person: "Calendar", a folder, a feed's name
	Body   string // of text
	Added  int64
}

func (s *Store) WorkspaceItems() []WorkspaceItem {
	rows, err := s.db.Query(`SELECT id, kind, ref, COALESCE(name,''), COALESCE(source,''), COALESCE(body,''), COALESCE(added,0) FROM workspace_items ORDER BY id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []WorkspaceItem
	for rows.Next() {
		var i WorkspaceItem
		if rows.Scan(&i.ID, &i.Kind, &i.Ref, &i.Name, &i.Source, &i.Body, &i.Added) == nil {
			out = append(out, i)
		}
	}
	return out
}

func (s *Store) WorkspaceApps() []string {
	rows, err := s.db.Query(`SELECT app FROM workspace_apps ORDER BY added, app`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		if rows.Scan(&a) == nil {
			out = append(out, a)
		}
	}
	return out
}

// AddToWorkspace puts things and apps in, all or none.
func (s *Store) AddToWorkspace(items []WorkspaceItem, apps []string) error {
	return s.inTx(func(tx *Tx) error {
		now := time.Now().Unix()
		for _, i := range items {
			if _, err := tx.Exec(`INSERT INTO workspace_items(kind,ref,name,source,body,added) VALUES(?,?,?,?,?,?)`, i.Kind, i.Ref, i.Name, i.Source, i.Body, now); err != nil {
				return err
			}
		}
		for _, a := range apps {
			if _, err := tx.Exec(`INSERT INTO workspace_apps(app,added) VALUES(?,?) ON CONFLICT(app) DO UPDATE SET added=excluded.added`, a, now); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) TakeOutOfWorkspace(items []int64, apps []string) error {
	return s.inTx(func(tx *Tx) error {
		for _, i := range items {
			if _, err := tx.Exec(`DELETE FROM workspace_items WHERE id=?`, i); err != nil {
				return err
			}
		}
		for _, a := range apps {
			if _, err := tx.Exec(`DELETE FROM workspace_apps WHERE app=?`, a); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) EmptyWorkspace() error {
	return s.inTx(func(tx *Tx) error {
		_, err := tx.Exec(`DELETE FROM workspace_items`)
		if err == nil {
			_, err = tx.Exec(`DELETE FROM workspace_apps`)
		}
		return err
	})
}
