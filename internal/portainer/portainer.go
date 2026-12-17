// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package portainer talks to a Portainer server (CE 2.x) for the Services page: its environments, the containers and stacks
// of one, a container's start, stop and restart, and its recent logs. It signs in with an access token (X-API-Key) or with a
// user name and password (POST /api/auth, then the JWT, taken again when it runs out).
//
// Docker's own API is reached through Portainer's proxy, /api/endpoints/{id}/docker/..., so this needs nothing on the host.
package portainer

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Config is where Portainer is and how to sign in: Token, or Username and Password.
type Config struct {
	URL      string `json:"url"`
	Token    string `json:"-"`
	Username string `json:"-"`
	Password string `json:"-"`
	Insecure bool   `json:"insecure"` // accept a certificate nobody vouches for (Portainer's own, on port 9443)
}

// Check says what is missing from a configuration.
func (c Config) Check() error {
	u, err := url.Parse(strings.TrimSpace(c.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("enter Portainer's address, such as https://192.168.1.20:9443")
	}
	if c.Token == "" && (c.Username == "" || c.Password == "") {
		return errors.New("enter an access token")
	}
	return nil
}

// ErrAuth is a refused sign-in or token.
var ErrAuth = errors.New("Portainer refused the access token or password")

// Client is one Portainer server. It is safe for concurrent use.
type Client struct {
	cfg  Config
	base string
	HTTP *http.Client

	mu  sync.Mutex
	jwt string
}

// New makes a client; cfg should pass Check.
func New(cfg Config) *Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.Insecure {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // the owner's choice, for Portainer's self-signed certificate
	}
	return &Client{cfg: cfg, base: strings.TrimRight(strings.TrimSpace(cfg.URL), "/"), HTTP: &http.Client{Transport: tr, Timeout: 30 * time.Second}}
}

// Endpoint is one of Portainer's environments.
type Endpoint struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Up   bool   `json:"up"`
}

// Port is one published port of a container.
type Port struct {
	IP      string `json:"ip,omitempty"`
	Private int    `json:"private"`
	Public  int    `json:"public,omitempty"`
	Type    string `json:"type"`
}

// Container is one container of an environment.
type Container struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Image    string `json:"image"`
	State    string `json:"state"`  // running, exited, paused, restarting, created, dead
	Status   string `json:"status"` // Docker's words: "Up 3 hours", "Exited (0) 2 days ago"
	Created  int64  `json:"created"`
	Ports    []Port `json:"ports"`
	Stack    string `json:"stack,omitempty"` // its compose project or swarm stack
	Official bool   `json:"official"`        // part of Cloud Companion itself
}

// Stack is one of Portainer's stacks.
type Stack struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Endpoint int    `json:"endpoint"`
	Active   bool   `json:"active"`
}

// Actions are what can be done to a container.
var Actions = []string{"start", "stop", "restart"}

var idRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

// ValidID says whether s can be a container's ID or name in a path.
func ValidID(s string) bool { return idRe.MatchString(s) }

func (c *Client) do(ctx context.Context, method, path string, body any, out any) ([]byte, error) {
	for try := 0; ; try++ {
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
		if err != nil {
			return nil, err
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if c.cfg.Token != "" {
			req.Header.Set("X-API-Key", c.cfg.Token)
		} else {
			tok, err := c.login(ctx)
			if err != nil {
				return nil, err
			}
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		res, err := c.HTTP.Do(req)
		if err != nil {
			return nil, fmt.Errorf("Portainer is not reachable: %w", err)
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
		res.Body.Close()
		if err != nil {
			return nil, err
		}
		if res.StatusCode == 401 {
			if c.cfg.Token == "" && try == 0 { // the JWT ran out: sign in again, once
				c.mu.Lock()
				c.jwt = ""
				c.mu.Unlock()
				continue
			}
			return nil, ErrAuth
		}
		if res.StatusCode/100 != 2 {
			return nil, apiError(res.StatusCode, b)
		}
		if out != nil {
			if err := json.Unmarshal(b, out); err != nil {
				return nil, fmt.Errorf("Portainer's answer could not be read: %w", err)
			}
		}
		return b, nil
	}
}

// apiError is Portainer's or Docker's message ({"message": ...} or {"details": ...}).
func apiError(code int, b []byte) error {
	var m struct{ Message, Details string }
	_ = json.Unmarshal(b, &m)
	msg := m.Message
	if m.Details != "" {
		msg = m.Details
	}
	if msg == "" {
		msg = http.StatusText(code)
	}
	return &Error{Code: code, Msg: msg}
}

// Error is an answer of Portainer's other than success.
type Error struct {
	Code int
	Msg  string
}

func (e *Error) Error() string { return fmt.Sprintf("Portainer: %s (%d)", e.Msg, e.Code) }

func (c *Client) login(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.jwt != "" {
		return c.jwt, nil
	}
	b, _ := json.Marshal(map[string]string{"username": c.cfg.Username, "password": c.cfg.Password})
	req, err := http.NewRequestWithContext(ctx, "POST", c.base+"/api/auth", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("Portainer is not reachable: %w", err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	if res.StatusCode == 401 || res.StatusCode == 422 {
		return "", ErrAuth
	}
	if res.StatusCode != 200 {
		return "", apiError(res.StatusCode, body)
	}
	var v struct {
		JWT string `json:"jwt"`
	}
	if json.Unmarshal(body, &v) != nil || v.JWT == "" {
		return "", errors.New("Portainer's sign-in answer could not be read")
	}
	c.jwt = v.JWT
	return v.JWT, nil
}

// Endpoints lists the environments.
func (c *Client) Endpoints(ctx context.Context) ([]Endpoint, error) {
	var in []struct {
		ID     int `json:"Id"`
		Name   string
		Status int // 1 up, 2 down
	}
	if _, err := c.do(ctx, "GET", "/api/endpoints", nil, &in); err != nil {
		return nil, err
	}
	out := make([]Endpoint, 0, len(in))
	for _, e := range in {
		out = append(out, Endpoint{ID: e.ID, Name: e.Name, Up: e.Status == 1})
	}
	return out, nil
}

// Containers lists every container of an environment, running or not, by name; the ones of Cloud Companion itself (named
// phe-*, or in the same compose project as one) are marked Official.
func (c *Client) Containers(ctx context.Context, endpoint int) ([]Container, error) {
	var in []struct {
		ID      string `json:"Id"`
		Names   []string
		Image   string
		State   string
		Status  string
		Created int64
		Ports   []struct {
			IP          string
			PrivatePort int
			PublicPort  int
			Type        string
		}
		Labels map[string]string
	}
	if _, err := c.do(ctx, "GET", "/api/endpoints/"+strconv.Itoa(endpoint)+"/docker/containers/json?all=1", nil, &in); err != nil {
		return nil, err
	}
	out := make([]Container, 0, len(in))
	ours := map[string]bool{} // compose projects with a phe-* container
	for _, x := range in {
		n := ""
		if len(x.Names) > 0 {
			n = strings.TrimPrefix(x.Names[0], "/")
		}
		ct := Container{ID: x.ID, Name: n, Image: x.Image, State: x.State, Status: x.Status, Created: x.Created, Ports: []Port{}}
		ct.Stack = x.Labels["com.docker.compose.project"]
		if ct.Stack == "" {
			ct.Stack = x.Labels["com.docker.stack.namespace"]
		}
		seen := map[string]bool{}
		for _, p := range x.Ports {
			k := fmt.Sprint(p.PrivatePort, p.PublicPort, p.Type)
			if seen[k] { // Docker lists a port once for IPv4 and once for IPv6
				continue
			}
			seen[k] = true
			ct.Ports = append(ct.Ports, Port{IP: p.IP, Private: p.PrivatePort, Public: p.PublicPort, Type: p.Type})
		}
		if strings.HasPrefix(n, "phe-") {
			ct.Official = true
			if p := x.Labels["com.docker.compose.project"]; p != "" {
				ours[p] = true
			}
		}
		out = append(out, ct)
	}
	for i := range out {
		if out[i].Stack != "" && ours[out[i].Stack] {
			out[i].Official = true
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Stacks lists Portainer's stacks (of every environment).
func (c *Client) Stacks(ctx context.Context) ([]Stack, error) {
	var in []struct {
		ID         int `json:"Id"`
		Name       string
		EndpointID int `json:"EndpointId"`
		Status     int // 1 active, 2 inactive
	}
	if _, err := c.do(ctx, "GET", "/api/stacks", nil, &in); err != nil {
		return nil, err
	}
	out := make([]Stack, 0, len(in))
	for _, s := range in {
		out = append(out, Stack{ID: s.ID, Name: s.Name, Endpoint: s.EndpointID, Active: s.Status == 1})
	}
	return out, nil
}

// Act starts, stops or restarts a container.
func (c *Client) Act(ctx context.Context, endpoint int, id, action string) error {
	ok := false
	for _, a := range Actions {
		ok = ok || a == action
	}
	if !ok || !ValidID(id) {
		return errors.New("no such action")
	}
	_, err := c.do(ctx, "POST", "/api/endpoints/"+strconv.Itoa(endpoint)+"/docker/containers/"+id+"/"+action, nil, nil)
	var e *Error
	if errors.As(err, &e) && e.Code == http.StatusNotModified {
		return nil // already in that state
	}
	return err
}

// Logs is the last tail lines a container wrote (both streams, in order).
func (c *Client) Logs(ctx context.Context, endpoint int, id string, tail int) (string, error) {
	if !ValidID(id) {
		return "", errors.New("no such container")
	}
	q := url.Values{"stdout": {"1"}, "stderr": {"1"}, "tail": {strconv.Itoa(tail)}}
	b, err := c.do(ctx, "GET", "/api/endpoints/"+strconv.Itoa(endpoint)+"/docker/containers/"+id+"/logs?"+q.Encode(), nil, nil)
	if err != nil {
		return "", err
	}
	return Demux(b), nil
}

// Demux turns Docker's multiplexed log stream (an 8-byte header before each frame: stream, 0, 0, 0, length) into text. A
// container with a terminal writes plain text, which is returned as it is.
func Demux(b []byte) string {
	var out bytes.Buffer
	r := b
	for len(r) > 0 {
		if len(r) < 8 || r[0] > 2 || r[1] != 0 || r[2] != 0 || r[3] != 0 {
			if out.Len() == 0 {
				return string(b) // not multiplexed
			}
			out.Write(r)
			break
		}
		n := int(binary.BigEndian.Uint32(r[4:8]))
		r = r[8:]
		n = min(n, len(r))
		out.Write(r[:n])
		r = r[n:]
	}
	return out.String()
}
