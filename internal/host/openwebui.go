// SPDX-License-Identifier: AGPL-3.0-only
package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// openWebUIAdmin carries a changed admin email or password of the Open WebUI feature into Open WebUI, as portainerPassword does for
// Portainer: Open WebUI makes its admin account from WEBUI_ADMIN_EMAIL and WEBUI_ADMIN_PASSWORD only when it has no account
// yet, so a change is made through its API, signed in with the ones before. The API keys made for phones stay valid.
func (m *Manager) openWebUIAdmin(ctx context.Context, prev, next State, j io.Writer) error {
	was, now := prev.Features["open-webui"], next.Features["open-webui"]
	if was == nil || now == nil || was["password"] == "" || (was["password"] == now["password"] && was["email"] == now["email"]) {
		return nil
	}
	base := m.OpenWebUI
	if base == "" {
		base = "http://127.0.0.1:3000"
	}
	c := &http.Client{Timeout: 10 * time.Second}
	fmt.Fprintln(j, "changing Open WebUI's admin account")
	var who owuSignin
	var err error
	for wait := time.Now().Add(120 * time.Second); ; { // Open WebUI was just started again by compose, and starts slowly
		if _, err = owuSignIn(ctx, c, base, now["email"], now["password"]); err == nil {
			return nil // already the new ones
		}
		if who, err = owuSignIn(ctx, c, base, was["email"], was["password"]); err == nil || err == errOWURefused || time.Now().After(wait) {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	if err == errOWURefused {
		return fmt.Errorf("Open WebUI refused the saved email and password, so they may have been changed in Open WebUI itself: change them back there, then try again")
	}
	if err != nil {
		return fmt.Errorf("couldn't reach Open WebUI: %w", err)
	}
	body := map[string]string{"email": now["email"], "password": now["password"]}
	return owuCall(ctx, c, "POST", base+"/api/v1/users/"+who.ID+"/update", who.Token, body, nil)
}

type owuSignin struct {
	Token string `json:"token"`
	ID    string `json:"id"`
}

var errOWURefused = fmt.Errorf("refused")

func owuSignIn(ctx context.Context, c *http.Client, base, email, password string) (owuSignin, error) {
	var r owuSignin
	err := owuCall(ctx, c, "POST", base+"/api/v1/auths/signin", "", map[string]string{"email": email, "password": password}, &r)
	return r, err
}

func owuCall(ctx context.Context, c *http.Client, method, url, token string, in, out any) error {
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
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return errOWURefused // Open WebUI answers a wrong password with 400
	case res.StatusCode >= 300:
		b, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		return fmt.Errorf("Open WebUI: %s: %s", res.Status, bytes.TrimSpace(b))
	}
	if out != nil {
		return json.NewDecoder(res.Body).Decode(out)
	}
	return nil
}
