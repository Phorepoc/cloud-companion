// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package store

// The owner's name and password (migration 10): Cloud Companion has one owner, so there is one row. The password is kept as an
// Argon2id hash (PHC string: $argon2id$v=19$m=..,t=..,p=..$salt$hash); the authenticator-app (TOTP) secret is kept as the caller
// gives it (sealed by the connectors vault when the server has one) and is never handed out again. An install from before this
// has no row: its owner signs in by passkey or pairing as before, and is offered to set a password.

import (
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

// The Argon2id cost: OWASP's minimum (19 MiB, two passes, one lane), light enough for a small board.
const (
	argonMem  = 19 * 1024
	argonTime = 2
	argonPar  = 1
	argonLen  = 32
)

// HashPassword makes the PHC string for a password.
func HashPassword(pw string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	h := argon2.IDKey([]byte(pw), salt, argonTime, argonMem, argonPar, argonLen)
	e := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMem, argonTime, argonPar, e.EncodeToString(salt), e.EncodeToString(h))
}

// dummyHash is checked against when there is no password, so a wrong name takes as long as a wrong password.
var dummyHash = HashPassword("no password is set: this hash only spends the same time")

// CheckPassword compares a password with a PHC string in constant time.
func CheckPassword(pw, encoded string) bool {
	p := strings.Split(encoded, "$")
	if len(p) != 6 || p[1] != "argon2id" {
		return false
	}
	var v int
	var m, t uint32
	var par uint8
	if _, err := fmt.Sscanf(p[2], "v=%d", &v); err != nil || v != argon2.Version {
		return false
	}
	if _, err := fmt.Sscanf(p[3], "m=%d,t=%d,p=%d", &m, &t, &par); err != nil || m == 0 || m > 1<<20 || t == 0 || t > 16 || par == 0 {
		return false
	}
	e := base64.RawStdEncoding
	salt, err1 := e.DecodeString(p[4])
	want, err2 := e.DecodeString(p[5])
	if err1 != nil || err2 != nil || len(want) == 0 || len(want) > 128 {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, par, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// NormUsername is how names are compared: trimmed, lower case.
func NormUsername(u string) string { return strings.ToLower(strings.TrimSpace(u)) }

// ValidUsername: 1 to 64 letters, digits, '.', '_', '-' or '@'.
func ValidUsername(u string) error {
	u = NormUsername(u)
	if u == "" || len(u) > 64 {
		return errors.New("Choose a user name of 1 to 64 characters.")
	}
	for _, r := range u {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("._-@", r)) {
			return errors.New("A user name may have letters, digits, '.', '_', '-' and '@'.")
		}
	}
	return nil
}

// ValidPassword: 10 to 256 characters.
func ValidPassword(pw string) error {
	if n := len([]rune(pw)); n < 10 || len(pw) > 256 {
		return errors.New("Choose a password of at least 10 characters.")
	}
	return nil
}

// OwnerLogin is what may be said about the owner's sign-in (never the hash or the secret).
type OwnerLogin struct {
	Username    string `json:"username"`
	HasPassword bool   `json:"password"`
	HasTOTP     bool   `json:"totp"`
}

func (s *Store) OwnerLogin() OwnerLogin {
	var o OwnerLogin
	var totp []byte
	if s.db.QueryRow(`SELECT username, totp FROM owner_login WHERE id=1`).Scan(&o.Username, &totp) == nil {
		o.HasPassword = true
		o.HasTOTP = len(totp) > 0
	}
	return o
}

// CheckOwnerPassword says whether username and password are the owner's. It spends the same time whether or not there is a
// password or the name is right, and does not say which of the two was wrong.
func (s *Store) CheckOwnerPassword(username, pw string) bool {
	var name, hash string
	if s.db.QueryRow(`SELECT username, pw_hash FROM owner_login WHERE id=1`).Scan(&name, &hash) != nil {
		CheckPassword(pw, dummyHash)
		return false
	}
	ok := CheckPassword(pw, hash)
	return subtle.ConstantTimeCompare([]byte(NormUsername(username)), []byte(name)) == 1 && ok
}

// SetOwnerPassword stores the name and a new hash of the password (the TOTP setting stays).
func (s *Store) SetOwnerPassword(username, pw string) error {
	if err := ValidUsername(username); err != nil {
		return err
	}
	if err := ValidPassword(pw); err != nil {
		return err
	}
	_, err := s.db.Exec(`INSERT INTO owner_login(id,username,pw_hash,totp_last,updated) VALUES(1,?,?,0,?) ON CONFLICT(id) DO UPDATE SET username=excluded.username, pw_hash=excluded.pw_hash, updated=excluded.updated`,
		NormUsername(username), HashPassword(pw), time.Now().Unix())
	return err
}

var ErrNoPassword = errors.New("the owner has no password yet")

// SetOwnerTOTP stores the (sealed) TOTP secret; nil removes it. The owner must have a password.
func (s *Store) SetOwnerTOTP(sealed []byte) error {
	var v any
	if len(sealed) > 0 {
		v = sealed
	}
	res, err := s.db.Exec(`UPDATE owner_login SET totp=?, totp_last=0, updated=? WHERE id=1`, v, time.Now().Unix())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoPassword
	}
	return nil
}

// OwnerTOTP returns the stored (sealed) secret, or nil.
func (s *Store) OwnerTOTP() []byte {
	var b []byte
	if err := s.db.QueryRow(`SELECT totp FROM owner_login WHERE id=1`).Scan(&b); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return b
}

// UseTOTPStep records that the code of a time step was used: each step's code is good once, and never an older one after it.
func (s *Store) UseTOTPStep(step int64) bool {
	res, err := s.db.Exec(`UPDATE owner_login SET totp_last=? WHERE id=1 AND COALESCE(totp_last,0) < ?`, step, step)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}
