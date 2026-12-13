// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package host

import (
	"context"
	"errors"
	"os"
	"strings"
)

// BootSSH turns SSH on from the card: a line ssh=PASSWORD in cloud-setup.txt switches on SSH for the board's account
// (Settings, System shows it) with that password, so a board whose pages don't come up can still be looked into. The line is
// then taken out of the file, which anyone with the card can read, and a note left in its place.
func (m *Manager) BootSSH(ctx context.Context, file string) error {
	if file == "" || m.SSHUser == "" {
		return nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	lines := strings.Split(string(b), "\n")
	pass, at := "", -1
	for i, l := range lines {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "ssh="); ok {
			pass, at = strings.TrimSpace(v), i
		}
	}
	if at < 0 {
		return nil
	}
	note := "# ssh=: SSH was switched on for the account " + m.SSH().User + " (turn it off in Settings, System)"
	if len([]rune(pass)) < 8 {
		note = "# ssh=: not used, the password must be at least 8 characters"
		err = errors.New("ssh= in the setup file: the password must be at least 8 characters")
	} else if _, err = m.SetSSH(ctx, true, "", pass); err != nil {
		note = "# ssh=: couldn't switch SSH on: " + strings.ReplaceAll(err.Error(), "\n", " ")
	}
	lines[at] = note
	if werr := os.WriteFile(file, []byte(strings.Join(lines, "\n")), 0o600); werr != nil && err == nil {
		err = werr
	}
	return err
}
