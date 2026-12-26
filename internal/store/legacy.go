// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package store

// The database stays usable for the versions without access lists (up to schema 11), which only know `admin`: a device that is one
// may do everything, any other everything but text messages, Android and other devices. Going back to one never gives more than the
// list does: `admin` is written along with `manage`, and what has a list that is shorter than that is refused there, each by a value
// those versions take for "no":
//
//	devices.revoked     0 paired, 1 signed out, 2 paired with a shorter list
//	pair_codes.used     0 unused, 1 used, 2 unused with a shorter list
//	sip_users.ha1       a "-" before it: a login with a shorter list
//
// What such a version added has no list (NULL) and gets the one that says what it could do when this version starts again.

import (
	"strings"

	"github.com/phorepoc/cloud-companion/internal/access"
)

const (
	open    = 0
	done    = 1 // signed out, or used
	limited = 2
)

// before is what the versions without lists let a device do.
func before(admin bool) access.List {
	if admin {
		return access.Everything()
	}
	return access.Ordinary()
}

// state is a paired device's `revoked` and an unused code's `used`.
func state(l access.List) int {
	if l.Covers(before(l.Manage)) {
		return open
	}
	return limited
}

// loginHA1 is what is stored for a login; SIPUserHA1 undoes it.
func loginHA1(ha1 string, l access.List) string {
	ha1 = strings.TrimPrefix(ha1, "-")
	if !l.Covers(access.NewLogin()) {
		return "-" + ha1
	}
	return ha1
}

// settleAccess writes the lists of what has none, which is what a version without them made: what each could do, and an ordinary
// device reads text messages. They are written out, so that a later version's defaults change nothing for it. It runs at each start
// and can be interrupted anywhere.
func (s *Store) settleAccess() error {
	all, some := before(true).String(), before(false).String()
	for _, t := range []string{"devices", "pair_codes"} {
		if _, err := s.db.Exec(`UPDATE `+t+` SET manage=1, access=? WHERE access IS NULL AND admin<>0`, all); err != nil {
			return err
		}
		if _, err := s.db.Exec(`UPDATE `+t+` SET manage=0, access=? WHERE access IS NULL`, some); err != nil {
			return err
		}
	}
	_, err := s.db.Exec(`UPDATE sip_users SET access=? WHERE access IS NULL`, access.NewLogin().String())
	return err
}
