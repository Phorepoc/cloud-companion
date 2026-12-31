// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"time"
)

// A phone's backup (the Android backup app writes it over WebDAV): a folder on the server and one login that reaches only that
// folder. It belongs to a paired device. When that device is signed out, the login stops and the backup stays, so that another
// device can take it over, with a new password.

type PhoneBackup struct {
	ID      string // the login's name and the folder's
	Name    string
	Dev     string
	Created int64
	Used    int64 // when its login was last used; 0: never
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// The password is random and long, so a plain hash keeps it.
func backupHash(password string) string {
	h := sha256.Sum256([]byte(password))
	return hex.EncodeToString(h[:])
}

// NewPhoneBackup makes a backup for a device and returns its password, which is not kept.
func (s *Store) NewPhoneBackup(dev, name string) (PhoneBackup, string, error) {
	b := PhoneBackup{ID: "phone-" + randomHex(6), Name: name, Dev: dev, Created: time.Now().Unix()}
	pw := randomHex(16)
	_, err := s.db.Exec(`INSERT INTO phone_backups(id,name,dev,pass,created,used) VALUES(?,?,?,?,?,0)`, b.ID, b.Name, b.Dev, backupHash(pw), b.Created)
	return b, pw, err
}

// TakePhoneBackup gives a backup to a device with a new password; the old one stops working.
func (s *Store) TakePhoneBackup(id, dev string) (string, error) {
	pw := randomHex(16)
	res, err := s.db.Exec(`UPDATE phone_backups SET dev=?,pass=? WHERE id=?`, dev, backupHash(pw), id)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", ErrUnknown
	}
	return pw, nil
}

func (s *Store) RemovePhoneBackup(id string) error {
	_, err := s.db.Exec(`DELETE FROM phone_backups WHERE id=?`, id)
	return err
}

// PhoneBackups lists every backup, the oldest first.
func (s *Store) PhoneBackups() ([]PhoneBackup, error) {
	rows, err := s.db.Query(`SELECT id,COALESCE(name,''),dev,COALESCE(created,0),COALESCE(used,0) FROM phone_backups ORDER BY created,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PhoneBackup{}
	for rows.Next() {
		var b PhoneBackup
		if err := rows.Scan(&b.ID, &b.Name, &b.Dev, &b.Created, &b.Used); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// PhoneBackupLogin says whether a name and password open a backup: the password is right and its device is still paired.
func (s *Store) PhoneBackupLogin(id, password string) bool {
	var pass, dev string
	var used int64
	if s.db.QueryRow(`SELECT pass,dev,COALESCE(used,0) FROM phone_backups WHERE id=?`, id).Scan(&pass, &dev, &used) != nil ||
		subtle.ConstantTimeCompare([]byte(pass), []byte(backupHash(password))) != 1 {
		return false
	}
	if _, err := s.Access(dev); err != nil {
		return false
	}
	if now := time.Now().Unix(); now-used >= 60 { // a backup is thousands of requests
		s.db.Exec(`UPDATE phone_backups SET used=? WHERE id=?`, now, id)
	}
	return true
}
