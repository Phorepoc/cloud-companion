// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package host

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
)

// The board's own settings, the ones raspi-config offers that matter to a server: its name on the network (name.local), its
// time zone, and the Wi-Fi country (the channels and power the law allows there; without it a Pi's Wi-Fi stays off). On a
// board only (SSHUser set, like the SSH switch); the Wi-Fi country only where raspi-config is (the Raspberry Pi image).

type BoardSettings struct {
	Hostname    string   `json:"hostname"`
	Timezone    string   `json:"timezone"`
	WifiCountry string   `json:"wifiCountry,omitempty"`
	HasWifi     bool     `json:"hasWifi"`             // the Wi-Fi country can be set (raspi-config)
	Timezones   []string `json:"timezones,omitempty"` // the choices (timedatectl list-timezones)
}

var (
	hostLabel   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	countryCode = regexp.MustCompile(`^[A-Z]{2}$`)
)

func (m *Manager) out(ctx context.Context, name string, args ...string) (string, error) {
	b, err := m.host(ctx, name, args...)
	if err != nil {
		return "", fmt.Errorf("%s: %v: %s", name, err, strings.TrimSpace(string(b)))
	}
	return strings.TrimSpace(string(b)), nil
}

// Settings reads the board's settings.
func (m *Manager) Settings(ctx context.Context) (BoardSettings, error) {
	var s BoardSettings
	var err error
	if s.Hostname, err = m.out(ctx, "hostname"); err != nil {
		return s, err
	}
	if s.Timezone, err = m.out(ctx, "timedatectl", "show", "-p", "Timezone", "--value"); err != nil {
		return s, err
	}
	if z, err := m.out(ctx, "timedatectl", "list-timezones"); err == nil {
		s.Timezones = strings.Fields(z)
	}
	if c, err := m.out(ctx, "raspi-config", "nonint", "get_wifi_country"); err == nil {
		s.HasWifi, s.WifiCountry = true, c
	}
	return s, nil
}

// SetSettings changes what differs from the board's current settings.
func (m *Manager) SetSettings(ctx context.Context, in BoardSettings) (BoardSettings, error) {
	if m.SSHUser == "" {
		return BoardSettings{}, errors.New("These settings can only be changed here on servers installed from a Cloud Companion image")
	}
	m.smu.Lock()
	defer m.smu.Unlock()
	cur, err := m.Settings(ctx)
	if err != nil {
		return cur, err
	}
	in.Hostname = strings.ToLower(strings.TrimSpace(in.Hostname))
	in.WifiCountry = strings.ToUpper(strings.TrimSpace(in.WifiCountry))
	if in.Hostname != "" && in.Hostname != cur.Hostname {
		if !hostLabel.MatchString(in.Hostname) {
			return cur, errors.New("The name can only use lowercase letters, numbers and -, and can't start or end with -.")
		}
		if _, err := m.out(ctx, "hostnamectl", "set-hostname", in.Hostname); err != nil {
			return cur, err
		}
		// the name in /etc/hosts too, or sudo and others wait on a lookup of the old one
		if err := renameInHosts(hostsFile, in.Hostname); err != nil {
			return cur, fmt.Errorf("%s: %w", hostsFile, err)
		}
		m.host(ctx, "systemctl", "restart", "avahi-daemon") // name.local follows
	}
	if in.Timezone != "" && in.Timezone != cur.Timezone {
		if len(cur.Timezones) > 0 && !slices.Contains(cur.Timezones, in.Timezone) {
			return cur, errors.New("Choose a time zone from the list.")
		}
		if _, err := m.out(ctx, "timedatectl", "set-timezone", in.Timezone); err != nil {
			return cur, err
		}
	}
	if in.WifiCountry != "" && in.WifiCountry != cur.WifiCountry {
		if !cur.HasWifi {
			return cur, errors.New("The Wi-Fi country can't be set on this server.")
		}
		if !countryCode.MatchString(in.WifiCountry) {
			return cur, errors.New("Choose a country.")
		}
		if _, err := m.out(ctx, "raspi-config", "nonint", "do_wifi_country", in.WifiCountry); err != nil {
			return cur, err
		}
	}
	return m.Settings(ctx)
}

// hostsFile is /etc/hosts; tests point it elsewhere.
var hostsFile = "/etc/hosts"

// renameInHosts points the 127.0.1.1 line at name (Debian's line for the machine's own name), or adds one. Written in place, not
// replaced: /etc/hosts can be a mount.
func renameInHosts(file, name string) error {
	b, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	found := false
	for i, l := range lines {
		if f := strings.Fields(l); len(f) > 0 && f[0] == "127.0.1.1" {
			lines[i], found = "127.0.1.1\t"+name, true
		}
	}
	if !found {
		lines = append(lines, "127.0.1.1\t"+name)
	}
	return os.WriteFile(file, []byte(strings.TrimLeft(strings.Join(lines, "\n"), "\n")+"\n"), 0o644)
}
