// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package host

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"
)

// The HTTPS feature (deploy/features/tls.yaml, deploy/Caddyfile.board): Caddy in phe-caddy signs the board's certificates with
// its own root, kept in its data volume. The setup page offers that root for download and shows its fingerprint.
const (
	TLSFeature = "tls"
	caddyRoot  = "/data/caddy/pki/authorities/local/root.crt"
)

// On says whether a feature is on (chosen, or required by one that is).
func (m *Manager) On(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	on, _ := m.Cat.Closure(m.enabled(m.state))
	return slices.Contains(on, id)
}

// CARoot is Caddy's root certificate (PEM) and its SHA-256 fingerprint (AA:BB:...). Caddy makes the root when it first needs a
// certificate: when it is not there yet, one connection to port 443 asks for one.
func (m *Manager) CARoot(ctx context.Context) ([]byte, string, error) {
	read := func() ([]byte, error) {
		var out bytes.Buffer
		if err := m.Run.Run(ctx, m.ComposeDir, []string{"exec", "phe-caddy", "cat", caddyRoot}, &out); err != nil {
			return nil, fmt.Errorf("the board's certificate is not there yet: %s", strings.TrimSpace(out.String()))
		}
		return out.Bytes(), nil
	}
	b, err := read()
	if err != nil && m.TLSAddr != "" {
		d := &tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second}, Config: &tls.Config{InsecureSkipVerify: true, ServerName: "cloud-companion.local"}}
		if c, derr := d.DialContext(ctx, "tcp", m.TLSAddr); derr == nil {
			c.Close()
		}
		b, err = read()
	}
	if err != nil {
		return nil, "", err
	}
	fp, err := Fingerprint(b)
	return b, fp, err
}

// Fingerprint is the SHA-256 of a PEM certificate, as browsers and phones show it (AA:BB:...).
func Fingerprint(pemCert []byte) (string, error) {
	blk, _ := pem.Decode(pemCert)
	if blk == nil || blk.Type != "CERTIFICATE" {
		return "", errors.New("not a certificate")
	}
	if _, err := x509.ParseCertificate(blk.Bytes); err != nil {
		return "", err
	}
	sum := sha256.Sum256(blk.Bytes)
	parts := make([]string, len(sum))
	for i, x := range sum {
		parts[i] = fmt.Sprintf("%02X", x)
	}
	return strings.Join(parts, ":"), nil
}

// BoardIP is the board's own address on its network (IPv4, not Docker's, not the loopback), "" when there is none: the name
// of the certificate a browser gets when it asks for none (an address typed in).
func BoardIP() string {
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || strings.HasPrefix(i.Name, "docker") || strings.HasPrefix(i.Name, "br-") || strings.HasPrefix(i.Name, "veth") {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsGlobalUnicast() {
				return n.IP.String()
			}
		}
	}
	return ""
}
