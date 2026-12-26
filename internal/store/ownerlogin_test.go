// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"strings"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/access"
)

func TestPasswordHash(t *testing.T) {
	h := HashPassword("correct horse battery")
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") || strings.Contains(h, "correct") {
		t.Fatalf("the PHC string: %s", h)
	}
	if !CheckPassword("correct horse battery", h) || CheckPassword("correct horse batterY", h) || CheckPassword("", h) {
		t.Fatal("the compare")
	}
	if HashPassword("correct horse battery") == h {
		t.Fatal("no salt")
	}
	for _, bad := range []string{"", "$argon2i$v=19$m=1,t=1,p=1$AA$AA", "$argon2id$v=19$m=99999999,t=1,p=1$AA$AA", "plain"} {
		if CheckPassword("x", bad) {
			t.Fatalf("accepted %q", bad)
		}
	}
}

// An install from before passwords: the owner exists (a passkey, a managing device) with no password, and nothing changes for it.
func TestOwnerLoginMigration(t *testing.T) {
	st := OpenTest(t)
	id, _, _ := st.NewDevice("old browser", access.Everything())
	if o := st.OwnerLogin(); o.HasPassword || o.HasTOTP || o.Username != "" {
		t.Fatalf("an owner without a password: %+v", o)
	}
	if st.CheckOwnerPassword("", "") || st.CheckOwnerPassword("owner", "anything at all") {
		t.Fatal("signed in with no password set")
	}
	if _, _, err := st.Key(id); err != nil {
		t.Fatal("the signed-in device was logged out:", err)
	}
	if st.SetOwnerTOTP([]byte("x")) != ErrNoPassword {
		t.Fatal("TOTP without a password")
	}
}

func TestOwnerPassword(t *testing.T) {
	st := OpenTest(t)
	if err := st.SetOwnerPassword("Bad Name", "long enough pw"); err == nil {
		t.Fatal("a space in the name")
	}
	if err := st.SetOwnerPassword("me", "short"); err == nil {
		t.Fatal("a short password")
	}
	if err := st.SetOwnerPassword(" Kim@Home ", "long enough pw"); err != nil {
		t.Fatal(err)
	}
	if o := st.OwnerLogin(); !o.HasPassword || o.Username != "kim@home" || o.HasTOTP {
		t.Fatalf("%+v", o)
	}
	if !st.CheckOwnerPassword("KIM@home", "long enough pw") || st.CheckOwnerPassword("kim@home", "long enough PW") || st.CheckOwnerPassword("other", "long enough pw") {
		t.Fatal("the check")
	}
	if err := st.SetOwnerTOTP([]byte("sealed")); err != nil {
		t.Fatal(err)
	}
	if !st.UseTOTPStep(100) || st.UseTOTPStep(100) || st.UseTOTPStep(99) || !st.UseTOTPStep(101) {
		t.Fatal("each step once, never an older one")
	}
	if err := st.SetOwnerPassword("kim", "another long pw"); err != nil { // a new password keeps the authenticator app
		t.Fatal(err)
	}
	if o := st.OwnerLogin(); !o.HasTOTP || string(st.OwnerTOTP()) != "sealed" || o.Username != "kim" {
		t.Fatalf("%+v", o)
	}
	st.SetOwnerTOTP(nil)
	if st.OwnerLogin().HasTOTP || st.OwnerTOTP() != nil {
		t.Fatal("the secret stayed")
	}
}
