// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/connectors"
	fake "github.com/phorepoc/cloud-companion/internal/fakes/portainer"
	"github.com/phorepoc/cloud-companion/internal/store"
)

type servicesRig struct {
	f            *fake.Server
	up           *httptest.Server
	st           *store.Store
	owner, phone *fakeDevice
}

func newServicesRig(t *testing.T, env map[string]string) *servicesRig {
	f := fake.New()
	up := httptest.NewServer(f)
	t.Cleanup(up.Close)
	st := store.OpenTest(t)
	v, err := connectors.OpenVault(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sa := newServicesAPI(newAuth(st), st, v)
	sa.env = func(k string) string { return strings.ReplaceAll(env[k], "$UP", up.URL) }
	mux := newRouter(newAuth(st))
	sa.routes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	mk := func(manage bool) *fakeDevice {
		id, key, err := st.NewDevice("d", listOf(manage))
		if err != nil {
			t.Fatal(err)
		}
		return &fakeDevice{id, key, srv}
	}
	return &servicesRig{f, up, st, mk(true), mk(false)}
}

// On a server of your own: the owner enters Portainer's address and a token; it is tried, sealed, and the page lists and acts.
func TestServicesStandalone(t *testing.T) {
	g := newServicesRig(t, nil)
	if code, _ := g.phone.call(t, "GET", "/phe/services", nil); code != 403 {
		t.Fatal("a device that is not the owner sees the services")
	}
	if code, _ := g.phone.call(t, "POST", "/phe/services/config", map[string]any{"url": g.up.URL, "token": fake.Token}); code != 403 {
		t.Fatal("a device that is not the owner sets Portainer")
	}
	if code, j := g.owner.call(t, "GET", "/phe/services", nil); code != 200 || j["configured"] != false {
		t.Fatalf("nothing set: %d %v", code, j)
	}
	if code, j := g.owner.call(t, "POST", "/phe/services/config", map[string]any{"url": g.up.URL, "token": "ptr_wrong"}); code != 502 || !strings.Contains(j["error"].(string), "refused") {
		t.Fatalf("a wrong token: %d %v", code, j)
	}
	if code, j := g.owner.call(t, "POST", "/phe/services/config", map[string]any{"url": "portainer", "token": fake.Token}); code != 400 {
		t.Fatalf("an address without a scheme: %d %v", code, j)
	}
	if code, j := g.owner.call(t, "GET", "/phe/services/config", nil); code != 200 || j["configured"] != false {
		t.Fatalf("a refused setting was kept: %v", j)
	}
	if code, j := g.owner.call(t, "POST", "/phe/services/config", map[string]any{"url": g.up.URL, "token": fake.Token}); code != 200 || j["configured"] != true {
		t.Fatalf("saving: %d %v", code, j)
	}
	if s := g.st.Setting(portainerKeySetting) + g.st.Setting(portainerSetting); strings.Contains(s, fake.Token) {
		t.Fatal("the token is stored in the clear")
	}
	code, j := g.owner.call(t, "GET", "/phe/services/config", nil)
	if code != 200 || j["configured"] != true || j["fromEnv"] != false || j["hasToken"] != true || j["url"] != g.up.URL || j["token"] != nil {
		t.Fatalf("config: %v", j)
	}
	// a new address keeps the stored token when none is typed
	if code, j := g.owner.call(t, "POST", "/phe/services/config", map[string]any{"url": g.up.URL + "/"}); code != 200 {
		t.Fatalf("keeping the token: %d %v", code, j)
	}

	code, j = g.owner.call(t, "GET", "/phe/services", nil)
	cs, _ := j["containers"].([]any)
	if code != 200 || j["open"] != g.up.URL || j["endpoint"] != 1.0 || len(cs) != 5 || len(j["stacks"].([]any)) != 1 {
		t.Fatalf("services: %d %v", code, j)
	}
	official := 0
	for _, c := range cs {
		if c.(map[string]any)["official"] == true {
			official++
		}
	}
	if official != 3 {
		t.Errorf("%d official containers, not 3", official)
	}

	if code, j := g.owner.call(t, "POST", "/phe/services/1/beef0001/stop", nil); code != 200 {
		t.Fatalf("stop: %d %v", code, j)
	}
	if code, _ := g.phone.call(t, "POST", "/phe/services/1/beef0001/start", nil); code != 403 {
		t.Fatal("a device that is not the owner starts a container")
	}
	if code, _ := g.owner.call(t, "POST", "/phe/services/1/beef0001/remove", nil); code != 400 {
		t.Fatal("an unknown action")
	}
	if code, _ := g.owner.call(t, "POST", "/phe/services/1/nosuch/start", nil); code != 404 {
		t.Fatal("a missing container")
	}
	if got := g.f.Calls(); !slices.Equal(got, []string{"stop whoami"}) {
		t.Errorf("calls: %v", got)
	}
	code, j = g.owner.call(t, "GET", "/phe/services/1/beef0001/logs", nil)
	if code != 200 || !strings.Contains(j["logs"].(string), "whoami ready") || strings.ContainsRune(j["logs"].(string), 0) {
		t.Fatalf("logs: %d %v", code, j)
	}

	if code, _ := g.owner.call(t, "POST", "/phe/services/config", map[string]any{"clear": true}); code != 200 {
		t.Fatal("clearing")
	}
	if _, j := g.owner.call(t, "GET", "/phe/services", nil); j["configured"] != false {
		t.Fatalf("cleared: %v", j)
	}
}

// On a board: the Portainer feature sets the address and the admin's password; the page cannot change them, and the link to
// Portainer's own pages is this server's name on Portainer's port.
func TestServicesFromEnv(t *testing.T) {
	g := newServicesRig(t, map[string]string{"PHECLOUD_PORTAINER_URL": "$UP", "PHECLOUD_PORTAINER_PASSWORD": fake.Password, "PHECLOUD_PORTAINER_PUBLIC_PORT": "9443"})
	code, j := g.owner.call(t, "GET", "/phe/services/config", nil)
	if code != 200 || j["configured"] != true || j["fromEnv"] != true {
		t.Fatalf("config: %v", j)
	}
	if code, _ := g.owner.call(t, "POST", "/phe/services/config", map[string]any{"url": g.up.URL, "token": fake.Token}); code != 409 {
		t.Fatalf("the page changed the environment's Portainer: %d", code)
	}
	code, j = g.owner.call(t, "GET", "/phe/services", nil)
	if code != 200 || len(j["containers"].([]any)) != 5 || j["open"] != "https://127.0.0.1:9443" {
		t.Fatalf("services: %d %v", code, j)
	}
	g.owner.call(t, "GET", "/phe/services", nil)
	if g.f.Logins() != 1 {
		t.Errorf("signed in %d times, not once (the client is kept)", g.f.Logins())
	}

	g = newServicesRig(t, map[string]string{"PHECLOUD_PORTAINER_URL": "$UP", "PHECLOUD_PORTAINER_PASSWORD": "wrong"})
	if code, j := g.owner.call(t, "GET", "/phe/services", nil); code != 502 || !strings.Contains(j["error"].(string), "refused") {
		t.Fatalf("a wrong password: %d %v", code, j)
	}
}
