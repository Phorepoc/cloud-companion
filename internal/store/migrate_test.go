// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
)

func TestMigrateTwice(t *testing.T) {
	st := OpenTest(t)
	var n int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil || n != len(migrations) {
		t.Fatalf("migrations recorded: %d %v", n, err)
	}
	if err := st.migrate(); err != nil { // a second run is a no-op
		t.Fatal(err)
	}
	if _, err := st.NewPairCode(60, access.Everything()); err != nil {
		t.Fatal(err)
	}
}

// A SQLite file from before migrations existed (no schema_migrations, devices without the later columns) must open and keep its data.
func TestLegacySQLiteFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "old.db")
	old, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE devices(id TEXT PRIMARY KEY, name TEXT, key BLOB NOT NULL, created INTEGER, revoked INTEGER DEFAULT 0, last_seen INTEGER)`,
		`CREATE TABLE pair_codes(code TEXT PRIMARY KEY, expires INTEGER NOT NULL, used INTEGER DEFAULT 0)`,
		`INSERT INTO devices(id,name,key,created) VALUES('dev1','Old phone',x'0102',1)`,
	} {
		if _, err := old.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()
	st, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if st.DeviceName("dev1") != "Old phone" {
		t.Fatal("the old device is gone")
	}
	if _, _, err := st.Key("dev1"); err != nil {
		t.Fatal("the later columns were not added: ", err)
	}
	if l, err := st.Access("dev1"); err != nil || !l.Same(access.Ordinary()) {
		t.Fatalf("what the old device may do: %+v %v", l, err)
	}
}

func TestRewrite(t *testing.T) {
	q := `INSERT INTO synced(account,key,value) VALUES(?,?,?) ON CONFLICT(account,key) DO UPDATE SET value=excluded.value`
	if got := rewrite(Postgres, q); got != `INSERT INTO synced(account,key,value) VALUES($1,$2,$3) ON CONFLICT(account,key) DO UPDATE SET value=excluded.value` {
		t.Fatal(got)
	}
	if got := rewrite(MySQL, q); got != "INSERT INTO synced(account,`key`,value) VALUES(?,?,?) ON DUPLICATE KEY UPDATE value=VALUES(value)" {
		t.Fatal(got)
	}
	if got := rewrite(Postgres, `INSERT OR IGNORE INTO sms(a) VALUES(?)`); got != `INSERT INTO sms(a) VALUES($1) ON CONFLICT DO NOTHING` {
		t.Fatal(got)
	}
	if got := rewrite(MySQL, `INSERT OR IGNORE INTO sms(a) VALUES(?)`); got != `INSERT IGNORE INTO sms(a) VALUES(?)` {
		t.Fatal(got)
	}
	if got := rewrite(Postgres, `SELECT GROUP_CONCAT(DISTINCT device) FROM sms`); got != `SELECT string_agg(DISTINCT device, ',') FROM sms` {
		t.Fatal(got)
	}
}

// A database at schema version 3 with hosted releases opens, and the releases are in the library, published, untouched in the old table.
func TestMigration4MovesReleases(t *testing.T) {
	p := filepath.Join(t.TempDir(), "v3.db")
	old, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, name VARCHAR(255), applied BIGINT)`,
		`INSERT INTO schema_migrations VALUES(1,'a',1),(2,'b',1),(3,'c',1)`,
		// what migration 1 made (later migrations alter it)
		`CREATE TABLE sms(id INTEGER PRIMARY KEY AUTOINCREMENT, device TEXT NOT NULL, dev_msg_id TEXT, number TEXT NOT NULL, key TEXT NOT NULL, dir TEXT NOT NULL, body TEXT, ts INTEGER, status TEXT, error TEXT)`,
		`CREATE TABLE catalogues(id TEXT PRIMARY KEY, name TEXT, public INTEGER DEFAULT 0, token TEXT, priority INTEGER DEFAULT 100, sync_interval INTEGER DEFAULT 21600, created INTEGER)`,
		`CREATE TABLE cat_releases(catalogue TEXT NOT NULL, app_id TEXT NOT NULL, version TEXT NOT NULL, data TEXT, created INTEGER, PRIMARY KEY(catalogue, app_id, version))`,
		`CREATE TABLE devices(id TEXT PRIMARY KEY, name TEXT, key BLOB NOT NULL, created INTEGER, revoked INTEGER DEFAULT 0, last_seen INTEGER, admin INTEGER DEFAULT 0)`,
		`CREATE TABLE pair_codes(code TEXT PRIMARY KEY, expires INTEGER NOT NULL, used INTEGER DEFAULT 0, admin INTEGER DEFAULT 0)`,
		`CREATE TABLE accounts(id TEXT PRIMARY KEY, kind TEXT NOT NULL, provider TEXT, name TEXT, config TEXT, secret BLOB, status TEXT, last_sync INTEGER, last_error TEXT, created INTEGER)`,
		`INSERT INTO catalogues VALUES('c1','C one',1,'',100,0,1)`,
		`INSERT INTO cat_releases VALUES('c1','app','1.0','{"file":{"sha256":"` + strings.Repeat("a", 64) + `","size":3},"icon":{"sha256":"` + strings.Repeat("b", 64) + `"}}',42)`,
	}
	for _, q := range stmts {
		if _, err := old.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	old.Close()
	st, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	fs := st.CatFiles()
	if len(fs) != 1 || fs[0].Kind != "stored" || fs[0].SHA256 != strings.Repeat("a", 64) || fs[0].IconSHA != strings.Repeat("b", 64) || fs[0].Size != 3 {
		t.Fatalf("%+v", fs)
	}
	if pub := st.CatPublished("c1"); pub[fs[0].ID] != 42 {
		t.Fatalf("%v", pub)
	}
	if n := len(st.CatReleases("c1")); n != 1 {
		t.Fatalf("the old rows must stay: %d", n)
	}
}

// from11 is a database as version 11 left it: a device that managed the server, one that didn't, one that was signed out, codes not
// used yet, a phone login and a connected account.
func from11(t *testing.T) *Store {
	t.Helper()
	all := migrations
	migrations = all[:11]
	st := func() *Store { defer func() { migrations = all }(); return OpenTest(t) }()
	later := time.Now().Add(time.Hour).Unix()
	key := []byte("0123456789abcdef")
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO devices(id,name,key,created,admin) VALUES('laptop','Laptop',?,1,1)`, []any{key}},
		{`INSERT INTO devices(id,name,key,created,last_seen,admin) VALUES('phone','Κινητό του σπιτιού',?,2,1766000000,0)`, []any{key}},
		{`INSERT INTO devices(id,name,key,created) VALUES('n9','Nokia N9',?,3)`, []any{key}},
		{`INSERT INTO devices(id,name,key,created,admin) VALUES('old',NULL,?,4,NULL)`, []any{key}},
		{`INSERT INTO devices(id,name,key,created,admin,revoked) VALUES('gone','Old laptop',?,5,1,1)`, []any{key}},
		{`INSERT INTO pair_codes(code,expires,admin) VALUES('AAAA-1111',?,1)`, []any{later}},
		{`INSERT INTO pair_codes(code,expires,admin) VALUES('BBBB-2222',?,0)`, []any{later}},
		{`INSERT INTO pair_codes(code,expires,used,admin) VALUES('CCCC-3333',?,1,1)`, []any{later}},
		{`INSERT INTO sip_users(name,ha1,created,inbox_cursor) VALUES('n9',?,1,7)`, []any{SIPHA1("n9", "secret")}},
		{`INSERT INTO accounts(id,kind,provider,name,config,secret,status,last_sync,last_error,created) VALUES('a1','imap','generic','Mail','{}',?,'ok',0,'',1)`, []any{[]byte("x")}},
	} {
		if _, err := st.db.Exec(q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

// afterUpdate checks that each of from11 may do what it could, and that an ordinary device reads text messages.
func afterUpdate(t *testing.T, st *Store) {
	t.Helper()
	for id, want := range map[string]access.List{"laptop": access.Everything(), "phone": access.Ordinary(), "n9": access.Ordinary(), "old": access.Ordinary()} {
		key, l, err := st.Key(id)
		if err != nil || string(key) != "0123456789abcdef" || !l.Same(want) {
			t.Errorf("%s: %+v %q %v", id, l, key, err)
		}
	}
	if l, _ := st.Access("phone"); !l.Allows(access.SMS, access.Read) || l.Allows(access.SMS, access.Change) || l.Manage {
		t.Errorf("the phone: %+v", l)
	}
	if _, _, err := st.Key("gone"); err == nil {
		t.Error("a signed-out device is back")
	}
	if !st.LastManager("laptop") {
		t.Error("a signed-out device counts as one that can manage")
	}
	for code, want := range map[string]access.List{"AAAA-1111": access.Everything(), "BBBB-2222": access.Ordinary()} {
		if _, _, l, err := st.Pair(code, "new"); err != nil || !l.Same(want) {
			t.Errorf("a code from before: %+v %v", l, err)
		}
		if _, _, _, err := st.Pair(code, "again"); err != ErrBadCode {
			t.Errorf("a code twice: %v", err)
		}
	}
	if _, _, _, err := st.Pair("CCCC-3333", "new"); err != ErrBadCode {
		t.Errorf("a used code: %v", err)
	}
	if st.SIPUserHA1("n9") != SIPHA1("n9", "secret") || !st.LoginAccess("n9").Same(access.NewLogin()) {
		t.Errorf("the phone login: %+v", st.LoginAccess("n9"))
	}
	if a, ok := st.Account("a1"); !ok || a.Access != access.Change || a.Name != "Mail" {
		t.Errorf("the account: %+v", a)
	}
	var n int
	if st.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version=12`).Scan(&n); n != 1 {
		t.Errorf("migration 12 is recorded %d times", n)
	}
}

func TestMigration12KeepsWhatEachCould(t *testing.T) {
	st := from11(t)
	if err := st.migrate(); err != nil {
		t.Fatal(err)
	}
	// a second start changes nothing, also not what was set since
	less := access.Ordinary()
	delete(less.Kinds, access.Mail)
	if err := st.SetAccess("n9", less); err != nil {
		t.Fatal(err)
	}
	if err := st.migrate(); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.Access("n9"); !l.Same(less) {
		t.Errorf("the second start changed a list: %+v", l)
	}
	st.SetAccess("n9", access.Ordinary())
	afterUpdate(t, st)
}

// A start that ends after any of the steps is finished by the next one. MySQL keeps each step that ran; the others undo them all.
func TestMigration12Interrupted(t *testing.T) {
	steps := 0
	for _, m := range migrations {
		if m.version == 12 {
			steps = len(m.stmts[SQLite])
		}
	}
	for n := 0; n <= steps; n++ {
		st := from11(t)
		tx, err := st.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range migrations[11].stmts[st.d][:n] {
			if _, err := tx.Tx.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		tx.Rollback()
		if err := st.migrate(); err != nil {
			t.Fatalf("after %d steps: %v", n, err)
		}
		afterUpdate(t, st)
	}
	// ended after the columns, before the lists were written: none may do anything until they are
	st := from11(t)
	if err := st.migrate(); err != nil {
		t.Fatal(err)
	}
	st.db.Exec(`UPDATE devices SET access=NULL, manage=0`)
	if _, l, err := st.Key("laptop"); err != nil || l.Manage || len(l.Kinds) != 0 {
		t.Errorf("without a list: %+v %v", l, err)
	}
	if err := st.migrate(); err != nil {
		t.Fatal(err)
	}
	afterUpdate(t, st)
}

// What the version before reads of a device, a code and a login (its own statements): never more than the list allows, and a device
// that can do all it could has what it had.
func TestGoingBackGivesNoMore(t *testing.T) {
	st := from11(t)
	if err := st.migrate(); err != nil {
		t.Fatal(err)
	}
	oldKey := func(id string) (admin, in bool) {
		var key []byte
		var revoked, a int
		if err := st.db.QueryRow(`SELECT key,revoked,admin FROM devices WHERE id=?`, id).Scan(&key, &revoked, &a); err != nil {
			t.Fatal(err)
		}
		return a != 0, revoked == 0
	}
	oldCode := func(code string) (admin, in bool) {
		var a int
		err := st.db.QueryRow(`SELECT admin FROM pair_codes WHERE code=? AND used=0 AND expires>?`, code, time.Now().Unix()).Scan(&a)
		return a != 0, err == nil
	}
	without := func(l access.List, k access.Kind) access.List { delete(l.Kinds, k); return l }
	readsSMS := access.Ordinary()
	readsMail := access.Ordinary()
	readsMail.Kinds[access.Mail] = access.Read
	more := access.Ordinary()
	more.Kinds[access.SMS] = access.Change
	onlyManages := access.List{Manage: true, Kinds: map[access.Kind]access.Level{}}
	for name, c := range map[string]struct {
		l         access.List
		admin, in bool
	}{
		"everything":               {access.Everything(), true, true},
		"ordinary":                 {readsSMS, false, true},
		"ordinary and sends texts": {more, false, true},
		"without mail":             {without(access.Ordinary(), access.Mail), false, false},
		"mail read only":           {readsMail, false, false},
		"manages, no Android":      {without(access.Everything(), access.Android), true, false},
		"manages and nothing else": {onlyManages, true, false},
		"nothing at all":           {access.List{}, false, false},
	} {
		id, _, err := st.NewDevice(name, c.l)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.SetAccess("phone", c.l); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{id, "phone"} {
			if admin, in := oldKey(id); admin != c.admin || in != c.in {
				t.Errorf("%s: the version before lets it in: %v, as an admin: %v", name, in, admin)
			}
			if _, l, err := st.Key(id); err != nil || !l.Same(c.l) {
				t.Errorf("%s: this version: %+v %v", name, l, err)
			}
		}
		code, err := st.NewPairCode(time.Minute, c.l)
		if err != nil {
			t.Fatal(err)
		}
		if admin, in := oldCode(code); in != c.in || (in && admin != c.admin) {
			t.Errorf("%s: a code pairs with the version before: %v, as an admin: %v", name, in, admin)
		}
		if _, _, l, err := st.Pair(code, "x"); err != nil || !l.Same(c.l) {
			t.Errorf("%s: a code: %+v %v", name, l, err)
		}
		if _, _, _, err := st.Pair(code, "x"); err != ErrBadCode {
			t.Errorf("%s: a code twice: %v", name, err)
		}
	}
	// signed out there or here, it stays signed out
	st.SetAccess("phone", access.List{})
	st.db.Exec(`UPDATE devices SET revoked=1 WHERE id='phone'`)
	if _, _, err := st.Key("phone"); err != ErrUnknown || st.SetAccess("phone", access.Everything()) == nil {
		t.Errorf("a device signed out there: %v", err)
	}
	// a login with less than all is refused there and keeps its password
	oldHA1 := func() (h string) { st.db.QueryRow(`SELECT ha1 FROM sip_users WHERE name='n9'`).Scan(&h); return }
	right := SIPHA1("n9", "secret")
	if oldHA1() != right {
		t.Error("a login with everything doesn't sign in there")
	}
	files := access.List{Kinds: map[access.Kind]access.Level{access.Files: access.Read}}
	for range 2 {
		if err := st.SetLoginAccess("n9", files); err != nil {
			t.Fatal(err)
		}
	}
	if oldHA1() == right || st.SIPUserHA1("n9") != right {
		t.Error("a login that may only read files")
	}
	st.SetLoginAccess("n9", access.NewLogin())
	if oldHA1() != right || st.SIPUserHA1("n9") != right {
		t.Error("a login with everything again")
	}
	// what was made there meanwhile gets its list at the next start here
	st.db.Exec(`INSERT INTO devices(id,name,key,created,admin) VALUES('meanwhile','Tablet',?,9,0)`, []byte("k"))
	st.db.Exec(`INSERT INTO devices(id,name,key,created,admin) VALUES('meanwhile2','Desktop',?,9,1)`, []byte("k"))
	st.db.Exec(`INSERT INTO sip_users(name,ha1,created,inbox_cursor) VALUES('e7','x',1,7)`)
	if err := st.migrate(); err != nil {
		t.Fatal(err)
	}
	a, _ := st.Access("meanwhile")
	b, _ := st.Access("meanwhile2")
	if !a.Same(access.Ordinary()) || !b.Same(access.Everything()) || !st.LoginAccess("e7").Same(access.NewLogin()) {
		t.Errorf("made meanwhile: %+v %+v %+v", a, b, st.LoginAccess("e7"))
	}
}
