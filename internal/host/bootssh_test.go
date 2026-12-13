// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package host

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBootSSH(t *testing.T) {
	chpasswd, started := "", false
	m := &Manager{StateDir: t.TempDir(), SSHUser: "cloud", Host: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name == "sh" {
			b, _ := os.ReadFile(args[2])
			chpasswd = string(b)
		}
		if name == "systemctl" && strings.Contains(strings.Join(args, " "), "enable --now ssh") {
			started = true
		}
		return nil, nil
	}}
	f := filepath.Join(t.TempDir(), "cloud-setup.txt")
	os.WriteFile(f, []byte("code=PINE-APPLE-42\nssh=look-inside-1\n"), 0o644)
	if err := m.BootSSH(context.Background(), f); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(f)
	if !started || chpasswd != "cloud:look-inside-1\n" || !m.SSH().On {
		t.Fatalf("SSH not switched on: started=%v chpasswd=%q", started, chpasswd)
	}
	if strings.Contains(string(b), "look-inside-1") || !strings.Contains(string(b), "code=PINE-APPLE-42") {
		t.Fatalf("the password stayed on the card or the code went: %q", b)
	}

	started = false
	os.WriteFile(f, []byte("ssh=short\n"), 0o644)
	if err := m.BootSSH(context.Background(), f); err == nil || started {
		t.Fatal("a short password was used")
	}
	if b, _ := os.ReadFile(f); strings.Contains(string(b), "ssh=short") {
		t.Fatal("the short password stayed on the card")
	}
}
