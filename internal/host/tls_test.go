// SPDX-License-Identifier: AGPL-3.0-only

package host

import (
	"crypto/sha256"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The board's certificate (deploy/Caddyfile.board) outlives being accepted once in a browser, stays within what Apple's
// systems accept from an authority the user added (825 days), and is signed by the root people have installed.
func TestBoardCertificateLifetime(t *testing.T) {
	b, err := os.ReadFile("../../deploy/Caddyfile.board")
	if err != nil {
		t.Fatal(err)
	}
	var conf []string // without the comments, which talk about the same words
	for _, l := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "#") {
			conf = append(conf, l)
		}
	}
	c := strings.Join(conf, "\n")
	m := regexp.MustCompile(`(?m)^\s*lifetime (\d+)h$`).FindStringSubmatch(c)
	if m == nil {
		t.Fatal("no certificate lifetime in hours: Caddy's own is 12 hours, and each new certificate brings the browser's warning back")
	}
	if h, _ := strconv.Atoi(m[1]); h < 365*24 || h > 825*24 {
		t.Fatalf("a certificate of %d hours: under a year brings the warning back too often, over 825 days Apple's systems refuse it", h)
	}
	if !regexp.MustCompile(`(?m)^\s*sign_with_root$`).MatchString(c) {
		t.Fatal("not signed by the root: Caddy cuts a certificate's life to its intermediate's, 7 days")
	}
	if !regexp.MustCompile(`(?m)^\s*on_demand$`).MatchString(c) || !strings.Contains(c, "default_sni {$PHECLOUD_BOARD_IP}") {
		t.Fatal("a certificate for whatever name the browser uses, and for the board's address, is gone")
	}
}

// Caddy reads its Caddyfile only when it starts, and an update's `docker compose up` leaves a container alone whose service
// did not change: the caddy service's label carries the file's checksum, so a changed file is a changed service.
func TestCaddyStartsAgainWhenItsFileChanges(t *testing.T) {
	b, err := os.ReadFile("../../deploy/Caddyfile.board")
	if err != nil {
		t.Fatal(err)
	}
	compose, err := os.ReadFile("../../docker-compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("%x", sha256.Sum256(b))[:12]
	m := regexp.MustCompile(`(?m)^\s*org\.phorepoc\.caddyfile: "([0-9a-f]+)"$`).FindStringSubmatch(string(compose))
	if m == nil || m[1] != want {
		t.Fatalf(`deploy/Caddyfile.board changed: set the caddy service's label in docker-compose.yml to org.phorepoc.caddyfile: "%s", or boards keep running the old file after an update`, want)
	}
}
