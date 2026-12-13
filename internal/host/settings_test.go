// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// a fake board: hostname, timedatectl and raspi-config answer from memory
func fakeBoard(pi bool) (*Manager, *[]string) {
	name, zone, country := "cloud-companion", "Etc/UTC", "GB"
	var calls []string
	m := &Manager{StateDir: "", SSHUser: "cloud", Host: func(ctx context.Context, cmd string, args ...string) ([]byte, error) {
		c := cmd + " " + strings.Join(args, " ")
		calls = append(calls, c)
		switch {
		case cmd == "hostname":
			return []byte(name + "\n"), nil
		case c == "timedatectl show -p Timezone --value":
			return []byte(zone), nil
		case c == "timedatectl list-timezones":
			return []byte("Etc/UTC\nEurope/Athens\nEurope/London\n"), nil
		case strings.HasPrefix(c, "timedatectl set-timezone "):
			zone = args[1]
		case strings.HasPrefix(c, "hostnamectl set-hostname "):
			name = args[1]
		case cmd == "raspi-config" && !pi:
			return nil, errors.New("not found")
		case c == "raspi-config nonint get_wifi_country":
			return []byte(country), nil
		case strings.HasPrefix(c, "raspi-config nonint do_wifi_country "):
			country = args[2]
		}
		return nil, nil
	}}
	return m, &calls
}

func TestBoardSettings(t *testing.T) {
	hostsFile = filepath.Join(t.TempDir(), "hosts")
	os.WriteFile(hostsFile, []byte("127.0.0.1\tlocalhost\n127.0.1.1\tcloud-companion\n"), 0o644)
	m, calls := fakeBoard(true)
	ctx := context.Background()
	s, err := m.Settings(ctx)
	if err != nil || s.Hostname != "cloud-companion" || s.Timezone != "Etc/UTC" || !s.HasWifi || s.WifiCountry != "GB" || len(s.Timezones) != 3 {
		t.Fatalf("read: %+v %v", s, err)
	}
	for _, bad := range []BoardSettings{{Hostname: "-x"}, {Hostname: "my server"}, {Timezone: "Mars/Base"}, {WifiCountry: "Greece"}} {
		if _, err := m.SetSettings(ctx, bad); err == nil {
			t.Errorf("%+v taken", bad)
		}
	}
	s, err = m.SetSettings(ctx, BoardSettings{Hostname: "Home-Cloud", Timezone: "Europe/Athens", WifiCountry: "gr"})
	if err != nil || s.Hostname != "home-cloud" || s.Timezone != "Europe/Athens" || s.WifiCountry != "GR" {
		t.Fatalf("set: %+v %v", s, err)
	}
	all := strings.Join(*calls, "\n")
	if !strings.Contains(all, "systemctl restart avahi-daemon") {
		t.Errorf("avahi not restarted: %s", all)
	}
	if b, _ := os.ReadFile(hostsFile); string(b) != "127.0.0.1\tlocalhost\n127.0.1.1\thome-cloud\n" {
		t.Errorf("hosts = %q", b)
	}
	*calls = nil
	if _, err := m.SetSettings(ctx, BoardSettings{Hostname: "home-cloud", Timezone: "Europe/Athens", WifiCountry: "GR"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range *calls {
		if strings.Contains(c, "set-") || strings.Contains(c, "do_wifi") {
			t.Errorf("unchanged settings set again: %s", c)
		}
	}
}

func TestBoardSettingsWithoutRaspiConfig(t *testing.T) {
	m, _ := fakeBoard(false)
	ctx := context.Background()
	s, err := m.Settings(ctx)
	if err != nil || s.HasWifi {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := m.SetSettings(ctx, BoardSettings{WifiCountry: "GR"}); err == nil {
		t.Error("Wi-Fi country set without raspi-config")
	}
	m.SSHUser = ""
	if _, err := m.SetSettings(ctx, BoardSettings{Hostname: "x"}); err == nil {
		t.Error("changed on a server set up by hand")
	}
}
