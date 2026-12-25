// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package store keeps paired devices and one-shot pairing codes in SQLite.
package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/phorepoc/cloud-companion/internal/proto"
)

type Store struct {
	db *DB
	d  Dialect
}

const alphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

func nowUnix() int64 { return time.Now().Unix() }

// Open opens the database named by dsn: a SQLite file path, a postgres:// URL or a mysql:// URL (see db.go), and brings its schema up to date.
func Open(dsn string) (*Store, error) {
	d, driver, ddsn, err := parseDSN(dsn)
	if err != nil {
		return nil, err
	}
	sdb, err := sql.Open(driver, ddsn)
	if err != nil {
		return nil, err
	}
	if d == SQLite {
		sdb.SetMaxOpenConns(1) // one writer; WAL keeps readers out of the way
	} else {
		sdb.SetMaxOpenConns(10)
		sdb.SetConnMaxLifetime(30 * time.Minute)
	}
	st := &Store{db: &DB{sdb, d}, d: d}
	var perr error
	for i := 0; i < 30; i++ { // a database container that starts together with phecloud needs a moment
		if perr = sdb.Ping(); perr == nil || d == SQLite {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if perr != nil {
		sdb.Close()
		return nil, fmt.Errorf("cannot reach the %s database: %w", d, perr)
	}
	if err := st.migrate(); err != nil {
		sdb.Close()
		return nil, err
	}
	return st, nil
}

// Dialect says which database this store talks to.
func (s *Store) Dialect() Dialect { return s.d }

func (s *Store) Close() error { return s.db.Close() }

// NewPairCode makes a single-use short code (8 chars, 10 minutes).
func (s *Store) NewPairCode(ttl time.Duration, admin bool) (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	c := make([]byte, 8)
	for i := range c {
		c[i] = alphabet[int(b[i])%len(alphabet)]
	}
	code := string(c[:4]) + "-" + string(c[4:])
	a := 0
	if admin {
		a = 1
	}
	_, err := s.db.Exec(`INSERT INTO pair_codes(code,expires,admin) VALUES(?,?,?)`, code, time.Now().Add(ttl).Unix(), a)
	return code, err
}

var ErrBadCode = errors.New("invalid or expired pairing code")

// Pair consumes a code and creates a device with a fresh 32-byte key.
func (s *Store) Pair(code, name string) (id string, key []byte, admin bool, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", nil, false, err
	}
	defer tx.Rollback()
	var codeAdmin int
	if err := tx.QueryRow(`SELECT admin FROM pair_codes WHERE code=? AND used=0 AND expires>?`, code, time.Now().Unix()).Scan(&codeAdmin); err != nil {
		// not a pairing code: maybe the first-owner code of an uninitialised server; that device is the admin
		if consumeFirst(tx, code) != nil {
			return "", nil, false, ErrBadCode
		}
		codeAdmin = 1
	} else if res, err := tx.Exec(`UPDATE pair_codes SET used=1 WHERE code=? AND used=0`, code); err != nil {
		return "", nil, false, err
	} else if n, _ := res.RowsAffected(); n == 0 {
		return "", nil, false, ErrBadCode
	}
	var n int
	tx.QueryRow(`SELECT COUNT(*) FROM devices`).Scan(&n)
	admin = codeAdmin != 0 || n == 0 // the first paired device is the admin
	ib := make([]byte, 8)
	key = make([]byte, 32)
	rand.Read(ib)
	rand.Read(key)
	id = hex.EncodeToString(ib)
	a := 0
	if admin {
		a = 1
	}
	if _, err = tx.Exec(`INSERT INTO devices(id,name,key,created,admin) VALUES(?,?,?,?,?)`, id, name, key, time.Now().Unix(), a); err != nil {
		return "", nil, false, err
	}
	return id, key, admin, tx.Commit()
}

var ErrUnknown = errors.New(proto.ErrRevoked)

// Key returns the device key and whether the device is an admin (may list and revoke devices).
func (s *Store) Key(id string) ([]byte, bool, error) {
	var key []byte
	var revoked, admin int
	err := s.db.QueryRow(`SELECT key,revoked,admin FROM devices WHERE id=?`, id).Scan(&key, &revoked, &admin)
	if err != nil || revoked != 0 {
		return nil, false, ErrUnknown
	}
	s.db.Exec(`UPDATE devices SET last_seen=? WHERE id=?`, time.Now().Unix(), id)
	return key, admin != 0, nil
}

func (s *Store) Revoke(id string) error {
	_, err := s.db.Exec(`UPDATE devices SET revoked=1 WHERE id=?`, id)
	if err == nil {
		s.PushForget(id) // its addresses for other apps' messages stop working with it
	}
	return err
}

type Device struct {
	ID, Name      string
	Created, Seen int64
	Revoked       bool
	Admin         bool
}

func (s *Store) List() ([]Device, error) {
	rows, err := s.db.Query(`SELECT id,COALESCE(name,''),created,COALESCE(last_seen,0),revoked,admin FROM devices ORDER BY created`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		var d Device
		var r, a int
		if err := rows.Scan(&d.ID, &d.Name, &d.Created, &d.Seen, &r, &a); err != nil {
			return nil, err
		}
		d.Revoked, d.Admin = r != 0, a != 0
		out = append(out, d)
	}
	return out, rows.Err()
}

// SaveCookies / LoadCookies keep one opaque cookie jar (JSON) per device.
func (s *Store) SaveCookies(dev string, data []byte) error {
	_, err := s.db.Exec(`INSERT INTO cookies(dev,data,updated) VALUES(?,?,?) ON CONFLICT(dev) DO UPDATE SET data=excluded.data,updated=excluded.updated`, dev, data, time.Now().Unix())
	return err
}

func (s *Store) LoadCookies(dev string) []byte {
	var b []byte
	s.db.QueryRow(`SELECT data FROM cookies WHERE dev=?`, dev).Scan(&b)
	return b
}

// SaveSettings / LoadSettings keep the per-device byte budget (JSON) so it survives reconnects.
func (s *Store) SaveSettings(dev string, data []byte) error {
	_, err := s.db.Exec(`INSERT INTO settings(dev,data) VALUES(?,?) ON CONFLICT(dev) DO UPDATE SET data=excluded.data`, dev, data)
	return err
}

func (s *Store) LoadSettings(dev string) []byte {
	var b []byte
	s.db.QueryRow(`SELECT data FROM settings WHERE dev=?`, dev).Scan(&b)
	return b
}

// DeviceName returns the name a device was paired with.
func (s *Store) DeviceName(id string) string {
	var n string
	s.db.QueryRow(`SELECT COALESCE(name,'') FROM devices WHERE id=?`, id).Scan(&n)
	return n
}

// Snapshot writes a consistent copy of a SQLite database to path (VACUUM INTO; safe while the server runs). An external database returns
// ErrExternalDB: back it up with pg_dump / mariadb-dump.
func (s *Store) Snapshot(path string) error {
	if s.d != SQLite {
		return ErrExternalDB
	}
	_, err := s.db.Exec(`VACUUM INTO ?`, path)
	return err
}
