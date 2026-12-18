// SPDX-License-Identifier: AGPL-3.0-only
package host

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// portainerPassword carries a changed admin password of the Portainer feature into Portainer: Portainer reads the password it
// is started with only the first time, so a new one is set through its API, signed in with the one before. Nothing happens when
// the feature is off, newly on, or its password is unchanged.
func (m *Manager) portainerPassword(ctx context.Context, prev, next State, j io.Writer) error {
	was, now := prev.Features["portainer"], next.Features["portainer"]
	if was == nil || now == nil || was["password"] == "" || was["password"] == now["password"] {
		return nil
	}
	base := m.Portainer
	if base == "" {
		base = "https://127.0.0.1:9443"
	}
	c := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} // its own certificate, on this machine
	fmt.Fprintln(j, "changing the password of Portainer's admin account")
	var jwt string
	var err error
	for wait := time.Now().Add(90 * time.Second); ; { // Portainer was just started again by compose
		if _, err = portainerAuth(ctx, c, base, now["password"]); err == nil {
			return nil // already the new one
		}
		if jwt, err = portainerAuth(ctx, c, base, was["password"]); err == nil || err == errPortainerRefused || time.Now().After(wait) {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	if err == errPortainerRefused {
		return fmt.Errorf("Portainer refused the saved password, so it may have been changed in Portainer itself: change it back there, then try again")
	}
	if err != nil {
		return fmt.Errorf("couldn't reach Portainer: %w", err)
	}
	var users []struct {
		ID       int    `json:"Id"`
		Username string `json:"Username"`
	}
	if err := portainerCall(ctx, c, "GET", base+"/api/users", jwt, nil, &users); err != nil {
		return err
	}
	id := 0
	for _, u := range users {
		if u.Username == "admin" {
			id = u.ID
		}
	}
	if id == 0 {
		return fmt.Errorf("Portainer has no admin account")
	}
	body := map[string]string{"password": was["password"], "newPassword": now["password"]}
	return portainerCall(ctx, c, "PUT", fmt.Sprintf("%s/api/users/%d/passwd", base, id), jwt, body, nil)
}

var errPortainerRefused = fmt.Errorf("refused")

func portainerAuth(ctx context.Context, c *http.Client, base, password string) (string, error) {
	var r struct {
		JWT string `json:"jwt"`
	}
	err := portainerCall(ctx, c, "POST", base+"/api/auth", "", map[string]string{"username": "admin", "password": password}, &r)
	return r.JWT, err
}

func portainerCall(ctx context.Context, c *http.Client, method, url, jwt string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if jwt != "" {
		req.Header.Set("Authorization", "Bearer "+jwt)
	}
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnprocessableEntity || res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return errPortainerRefused
	case res.StatusCode >= 300:
		b, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		return fmt.Errorf("Portainer: %s: %s", res.Status, bytes.TrimSpace(b))
	}
	if out != nil {
		return json.NewDecoder(res.Body).Decode(out)
	}
	return nil
}
