// SPDX-License-Identifier: AGPL-3.0-only
package host

import "testing"

func TestSettingCleanIP(t *testing.T) {
	s := Setting{Label: "Address", Kind: "ip"}
	for in, want := range map[string]string{
		"192.168.1.248":              "192.168.1.248",
		" 192.168.1.248 ":            "192.168.1.248",
		"https://192.168.1.248":      "192.168.1.248",
		"https://192.168.1.248:443/": "192.168.1.248",
		"192.168.1.248:8443":         "192.168.1.248",
		"192.168.1.248/browser":      "192.168.1.248",
		"http://[fd00::5]:80/":       "fd00::5",
		"":                           "",
	} {
		got, err := s.Clean(in)
		if err != nil || got != want {
			t.Errorf("Clean(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"cloud-companion.local", "https://example.com", "192.168.1"} {
		if _, err := s.Clean(bad); err == nil {
			t.Errorf("Clean(%q) took a name for an address", bad)
		}
	}
	if got, _ := (Setting{}).Clean("https://x/"); got != "https://x/" {
		t.Errorf("a setting without a kind was changed: %q", got)
	}
}
