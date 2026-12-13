// SPDX-License-Identifier: AGPL-3.0-only

package host

import (
	"bytes"
	"os"
	"path/filepath"
)

// RefreshUnits puts the release's systemd files for phehost in place when they differ from the installed ones, so a board
// set up from an older image gets the flags newer releases need (-binary, -ssh-user) without a reflash. Only files already
// installed are refreshed: board.conf exists only on a board, and a server set up by hand keeps its own unit. It reports
// whether anything changed; the caller then reloads systemd and restarts.
func RefreshUnits(composeDir, systemdDir string) (bool, error) {
	changed := false
	for src, dst := range map[string]string{
		"phehost.service": "phehost.service",
		"board.conf":      "phehost.service.d/board.conf",
	} {
		dst = filepath.Join(systemdDir, dst)
		have, err := os.ReadFile(dst)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return changed, err
		}
		want, err := os.ReadFile(filepath.Join(composeDir, "deploy", "board", src))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return changed, err
		}
		if bytes.Equal(have, want) {
			continue
		}
		if err := replaceBytes(dst, want); err != nil {
			return changed, err
		}
		changed = true
	}
	return changed, nil
}

func replaceBytes(dst string, b []byte) error {
	tmp := dst + ".new"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}
