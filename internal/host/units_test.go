// SPDX-License-Identifier: AGPL-3.0-only

package host

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRefreshUnits(t *testing.T) {
	compose, sd := t.TempDir(), t.TempDir()
	write := func(p, s string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(compose, "deploy/board/phehost.service"), "unit\n")
	write(filepath.Join(compose, "deploy/board/board.conf"), "new flags\n")
	write(filepath.Join(sd, "phehost.service"), "unit\n")
	write(filepath.Join(sd, "phehost.service.d/board.conf"), "old flags\n")

	changed, err := RefreshUnits(compose, sd)
	if err != nil || !changed {
		t.Fatalf("first refresh: changed=%v err=%v", changed, err)
	}
	if b, _ := os.ReadFile(filepath.Join(sd, "phehost.service.d/board.conf")); string(b) != "new flags\n" {
		t.Fatalf("board.conf = %q", b)
	}
	if changed, err = RefreshUnits(compose, sd); err != nil || changed {
		t.Fatalf("second refresh must change nothing: changed=%v err=%v", changed, err)
	}
}

func TestRefreshUnitsLeavesHandSetUpServers(t *testing.T) {
	compose, sd := t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(compose, "deploy/board"), 0o755)
	os.WriteFile(filepath.Join(compose, "deploy/board/board.conf"), []byte("flags\n"), 0o644)
	if changed, err := RefreshUnits(compose, sd); err != nil || changed {
		t.Fatalf("no installed files: changed=%v err=%v", changed, err)
	}
	if _, err := os.Stat(filepath.Join(sd, "phehost.service.d/board.conf")); !os.IsNotExist(err) {
		t.Fatal("board.conf was created on a server without one")
	}
}
