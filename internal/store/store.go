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

	"github.com/phorepoc/cloud-companion/internal/access"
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

func flag(b bool) int {
	if b {
		return 1
	}
	return 0
}

// NewPairCode makes a single-use short code (8 chars). The device that pairs with it gets the access it carries.
func (s *Store) NewPairCode(ttl time.Duration, l access.List) (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	c := make([]byte, 8)
	for i := range c {
		c[i] = alphabet[int(b[i])%len(alphabet)]
	}
	code := string(c[:4]) + "-" + string(c[4:])
	_, err := s.db.Exec(`INSERT INTO pair_codes(code,expires,used,admin,manage,access) VALUES(?,?,?,?,?,?)`, code, time.Now().Add(ttl).Unix(), state(l), flag(l.Manage), flag(l.Manage), l.String())
	return code, err
}

var ErrBadCode = errors.New("invalid or expired pairing code")

// Pair consumes a code and creates a device with a fresh 32-byte key and the access the code carries.
func (s *Store) Pair(code, name string) (id string, key []byte, l access.List, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", nil, l, err
	}
	defer tx.Rollback()
	var manage int
	var kinds string
	if err := tx.QueryRow(`SELECT manage,COALESCE(access,'{}') FROM pair_codes WHERE code=? AND used<>1 AND expires>?`, code, time.Now().Unix()).Scan(&manage, &kinds); err != nil {
		// not a pairing code: maybe the first-owner code of an uninitialised server; that device manages it
		if consumeFirst(tx, code) != nil {
			return "", nil, access.List{}, ErrBadCode
		}
		l = access.Everything()
	} else if res, err := tx.Exec(`UPDATE pair_codes SET used=1 WHERE code=? AND used<>1`, code); err != nil {
		return "", nil, access.List{}, err
	} else if n, _ := res.RowsAffected(); n == 0 {
		return "", nil, access.List{}, ErrBadCode
	} else {
		l = access.Parse(manage != 0, kinds)
	}
	var n int
	tx.QueryRow(`SELECT COUNT(*) FROM devices`).Scan(&n)
	if n == 0 {
		l = access.Everything() // the first paired device manages the server
	}
	ib := make([]byte, 8)
	key = make([]byte, 32)
	rand.Read(ib)
	rand.Read(key)
	id = hex.EncodeToString(ib)
	if err = newDevice(tx, id, name, key, l); err != nil {
		return "", nil, access.List{}, err
	}
	return id, key, l, tx.Commit()
}

var ErrUnknown = errors.New(proto.ErrRevoked)

func newDevice(q queryer, id, name string, key []byte, l access.List) error {
	_, err := q.Exec(`INSERT INTO devices(id,name,key,created,revoked,admin,manage,access) VALUES(?,?,?,?,?,?,?,?)`, id, name, key, time.Now().Unix(), state(l), flag(l.Manage), flag(l.Manage), l.String())
	return err
}

// Key returns the device's key and what it may do (package access).
func (s *Store) Key(id string) ([]byte, access.List, error) {
	var key []byte
	var revoked, manage int
	var kinds string
	err := s.db.QueryRow(`SELECT key,revoked,manage,COALESCE(access,'{}') FROM devices WHERE id=?`, id).Scan(&key, &revoked, &manage, &kinds)
	if err != nil || revoked == done {
		return nil, access.List{}, ErrUnknown
	}
	s.db.Exec(`UPDATE devices SET last_seen=? WHERE id=?`, time.Now().Unix(), id)
	return key, access.Parse(manage != 0, kinds), nil
}

// Access returns what a device may do: nothing (and ErrUnknown) for one that is not paired any more.
func (s *Store) Access(id string) (access.List, error) {
	var revoked, manage int
	var kinds string
	if err := s.db.QueryRow(`SELECT revoked,manage,COALESCE(access,'{}') FROM devices WHERE id=?`, id).Scan(&revoked, &manage, &kinds); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrUnknown
		}
		return access.List{}, err
	}
	if revoked == done {
		return access.List{}, ErrUnknown
	}
	return access.Parse(manage != 0, kinds), nil
}

// SetAccess sets what a paired device may do.
func (s *Store) SetAccess(id string, l access.List) error {
	if _, err := s.Access(id); err != nil {
		return err
	}
	_, err := s.db.Exec(`UPDATE devices SET revoked=?,admin=?,manage=?,access=? WHERE id=? AND revoked<>1`, state(l), flag(l.Manage), flag(l.Manage), l.String(), id)
	return err
}

// LastManager says whether a device is the only one left that can manage Cloud Companion.
func (s *Store) LastManager(id string) bool {
	l, err := s.Access(id)
	if err != nil || !l.Manage {
		return false
	}
	var n int
	return s.db.QueryRow(`SELECT COUNT(*) FROM devices WHERE manage=1 AND revoked<>1 AND id<>?`, id).Scan(&n) != nil || n == 0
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
	Access        access.List
}

func (s *Store) List() ([]Device, error) {
	rows, err := s.db.Query(`SELECT id,COALESCE(name,''),created,COALESCE(last_seen,0),revoked,manage,COALESCE(access,'{}') FROM devices ORDER BY created`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		var d Device
		var r, m int
		var kinds string
		if err := rows.Scan(&d.ID, &d.Name, &d.Created, &d.Seen, &r, &m, &kinds); err != nil {
			return nil, err
		}
		d.Revoked, d.Access = r == done, access.Parse(m != 0, kinds)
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
