// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package portainer

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	fake "github.com/phorepoc/cloud-companion/internal/fakes/portainer"
)

func TestClient(t *testing.T) {
	for _, mode := range []string{"token", "password"} {
		t.Run(mode, func(t *testing.T) {
			f := fake.New()
			srv := httptest.NewServer(f)
			defer srv.Close()
			cfg := Config{URL: srv.URL + "/"}
			if mode == "token" {
				cfg.Token = fake.Token
			} else {
				cfg.Username, cfg.Password = fake.User, fake.Password
			}
			if err := cfg.Check(); err != nil {
				t.Fatal(err)
			}
			c := New(cfg)
			ctx := context.Background()

			eps, err := c.Endpoints(ctx)
			if err != nil || len(eps) != 1 || eps[0] != (Endpoint{ID: 1, Name: "local", Up: true}) {
				t.Fatalf("endpoints: %v %+v", err, eps)
			}
			cs, err := c.Containers(ctx, 1)
			if err != nil || len(cs) != 5 {
				t.Fatalf("containers: %v %+v", err, cs)
			}
			by := map[string]Container{}
			for _, x := range cs {
				by[x.Name] = x
			}
			if !by["phe-cloud"].Official || !by["phecloud-worker"].Official || by["whoami"].Official || by["backup-job"].Official {
				t.Errorf("official: %+v", cs)
			}
			if w := by["whoami"]; w.Stack != "tools" || w.State != "running" || len(w.Ports) != 1 || w.Ports[0].Public != 8000 || w.Created == 0 {
				t.Errorf("whoami: %+v", w)
			}
			if b := by["backup-job"]; b.State != "exited" || len(b.Ports) != 0 || b.Ports == nil {
				t.Errorf("backup-job: %+v", b)
			}
			if cs[0].Name != "backup-job" {
				t.Errorf("not sorted by name: %v", cs[0].Name)
			}
			st, err := c.Stacks(ctx)
			if err != nil || len(st) != 1 || st[0] != (Stack{ID: 3, Name: "tools", Endpoint: 1, Active: true}) {
				t.Fatalf("stacks: %v %+v", err, st)
			}

			for _, a := range []string{"stop", "stop", "start", "restart"} { // a second stop is Docker's 304: not an error
				if err := c.Act(ctx, 1, "beef0001", a); err != nil {
					t.Fatalf("%s: %v", a, err)
				}
			}
			if got := f.Calls(); !slices.Equal(got, []string{"stop whoami", "stop whoami", "start whoami", "restart whoami"}) {
				t.Errorf("calls: %v", got)
			}
			if err := c.Act(ctx, 1, "beef0001", "remove"); err == nil {
				t.Error("an unknown action was sent")
			}
			if err := c.Act(ctx, 1, "../../api/users", "stop"); err == nil {
				t.Error("a path was taken for an ID")
			}
			var pe *Error
			if err := c.Act(ctx, 1, "nosuch", "start"); !errors.As(err, &pe) || pe.Code != 404 || !strings.Contains(err.Error(), "No such container") {
				t.Errorf("a missing container: %v", err)
			}
			logs, err := c.Logs(ctx, 1, "beef0001", 100)
			if err != nil || logs != "whoami started\nwhoami warning: nothing to do\nwhoami ready\n" {
				t.Errorf("logs: %v %q", err, logs)
			}
			if mode == "password" && f.Logins() != 1 {
				t.Errorf("signed in %d times, not once", f.Logins())
			}
		})
	}
}

func TestClientRefused(t *testing.T) {
	srv := httptest.NewServer(fake.New())
	defer srv.Close()
	for _, cfg := range []Config{{URL: srv.URL, Token: "wrong"}, {URL: srv.URL, Username: "admin", Password: "wrong"}} {
		if _, err := New(cfg).Endpoints(context.Background()); !errors.Is(err, ErrAuth) {
			t.Errorf("%+v: %v", cfg, err)
		}
	}
	for _, cfg := range []Config{{URL: "", Token: "x"}, {URL: "ftp://h", Token: "x"}, {URL: "https://h:9443"}, {URL: "https://h", Username: "admin"}} {
		if cfg.Check() == nil {
			t.Errorf("%+v passes the check", cfg)
		}
	}
}

// A JWT that runs out is taken again, once.
func TestClientSignsInAgain(t *testing.T) {
	f := fake.New()
	expired := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/endpoints" && expired {
			expired = false
			w.WriteHeader(401)
			return
		}
		f.ServeHTTP(w, r)
	}))
	defer srv.Close()
	c := New(Config{URL: srv.URL, Username: fake.User, Password: fake.Password})
	if _, err := c.Endpoints(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.Logins() != 2 {
		t.Errorf("signed in %d times", f.Logins())
	}
}

func TestDemux(t *testing.T) {
	if got := Demux([]byte("plain text\nfrom a tty\n")); got != "plain text\nfrom a tty\n" {
		t.Errorf("tty: %q", got)
	}
	if got := Demux([]byte{1, 0, 0, 0, 0, 0, 0, 3, 'a', 'b', '\n', 2, 0, 0, 0, 0, 0, 0, 2, 'c', '\n'}); got != "ab\nc\n" {
		t.Errorf("multiplexed: %q", got)
	}
	if got := Demux([]byte{1, 0, 0, 0, 0, 0, 0, 9, 'a'}); got != "a" {
		t.Errorf("cut short: %q", got)
	}
	if Demux(nil) != "" {
		t.Error("empty")
	}
}
