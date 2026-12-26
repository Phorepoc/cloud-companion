// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/catalogue"
	"github.com/phorepoc/cloud-companion/internal/chat"
	"github.com/phorepoc/cloud-companion/internal/connectors"
	"github.com/phorepoc/cloud-companion/internal/davhub"
	fakehub "github.com/phorepoc/cloud-companion/internal/fakes/hub"
	"github.com/phorepoc/cloud-companion/internal/proto"
	"github.com/phorepoc/cloud-companion/internal/server"
	"github.com/phorepoc/cloud-companion/internal/store"
)

// accessRig is the whole server, everything switched on, with the fake Neko and Android bridge it is given.
type accessRig struct {
	t    *testing.T
	st   *store.Store
	srv  *server.Server
	mux  *router
	http *httptest.Server
	dir  string
	m    *connectors.Manager
}

func newAccessRig(t *testing.T, neko, bridge string) *accessRig {
	t.Helper()
	dir := t.TempDir()
	for k, v := range map[string]string{"PHECLOUD_BROWSER_URL": neko, "PHECLOUD_BROWSER_PASSWORD": "p", "PHECLOUD_BROWSER_SECRET": "browsersecret",
		"PHECLOUD_ANDROID_SECRET": "androidsecret", "PHECLOUD_ANDROID_BRIDGE": bridge, "PHECLOUD_FILES_DIR": filepath.Join(dir, "files"), "PHECLOUD_TLSDIR": dir, "PHECLOUD_LINK_LISTS": "off"} {
		t.Setenv(k, v)
	}
	os.MkdirAll(filepath.Join(dir, "files"), 0o755)
	st := store.OpenTest(t)
	fh := httptest.NewServer(fakehub.New())
	t.Cleanup(fh.Close)
	hub := &davhub.Client{URL: fh.URL, Owner: fakehub.Owner, Token: fakehub.Token, HTTP: http.DefaultClient}
	s := &server.Server{Store: st, Log: slog.Default(), Chat: chat.NewHub(st), Hub: hub}
	v, err := connectors.OpenVault(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := connectors.NewManager(st, hub, v)
	m.DataDir = dir
	r := &accessRig{t: t, st: st, srv: s, dir: dir, m: m, mux: routes(s, m, &catalogue.Manager{St: st, Dir: dir})}
	r.http = httptest.NewServer((&Trust{}).withInfo(keepSignedBody(r.mux)))
	t.Cleanup(r.http.Close)
	return r
}

func (r *accessRig) device(l access.List) *fakeDevice {
	r.t.Helper()
	id, key, err := r.st.NewDevice("d", l)
	if err != nil {
		r.t.Fatal(err)
	}
	return &fakeDevice{id, key, r.http}
}

// may is a device's list with these kinds, "sms", "read", "music", "on"...
func may(manage bool, kv ...string) access.List {
	l := access.List{Manage: manage, Kinds: map[access.Kind]access.Level{}}
	for i := 0; i < len(kv); i += 2 {
		l.Kinds[access.Kind(kv[i])] = access.Level(kv[i+1])
	}
	return l
}

// Every route that is registered is in the access table, and the table has none that doesn't exist.
func TestEveryRouteIsInTheTable(t *testing.T) {
	r := newAccessRig(t, "http://127.0.0.1:1", "http://127.0.0.1:1")
	have := map[string]bool{}
	for _, p := range r.mux.patterns {
		have[p] = true
		if _, ok := access.Routes[p]; !ok {
			t.Errorf("%s is not in access.Routes", p)
		}
	}
	for p := range access.Routes {
		if !have[p] {
			t.Errorf("access.Routes has %s, which nothing serves", p)
		}
	}
	// and nothing is served past the router
	fs, _ := filepath.Glob("*.go")
	past := regexp.MustCompile(`NewServeMux\(|http\.HandleFunc\(|http\.Handle\(|DefaultServeMux`)
	verify := regexp.MustCompile(`\.signed\(r\)|\.managing\(r\)`)
	for _, f := range fs {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(f, "_test.go") || f == "gate.go" {
			continue
		}
		if past.Match(b) {
			t.Errorf("%s registers a route without the router (gate.go)", f)
		}
		if f != "auth.go" && verify.Match(b) {
			t.Errorf("%s checks a device by itself: that is the gate's (gate.go)", f)
		}
	}
}

func TestAnUnknownRouteIsRefused(t *testing.T) {
	r := newAccessRig(t, "http://127.0.0.1:1", "http://127.0.0.1:1")
	r.mux.HandleFunc("GET /phe/nobody/thought/of/it", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "secret") })
	if code, j := r.device(access.Everything()).call(t, "GET", "/phe/nobody/thought/of/it", nil); code != 403 {
		t.Fatalf("a route without an entry was served: %d %v", code, j)
	}
}

// request makes one that the pattern matches.
func request(pattern string) (method, path string) {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok {
		method, path = "POST", pattern
	}
	return method, regexp.MustCompile(`\{[^}]*\}`).ReplaceAllString(path, "0")
}

// For every route: a device that has all but what the route needs is refused, with the sentence and the code, and so are an
// unpaired one and (for a kind with levels) one that only reads where it takes more; a device that has just that gets past the gate.
func TestEveryRouteAsksForWhatItNeeds(t *testing.T) {
	r := newAccessRig(t, "http://127.0.0.1:1", "http://127.0.0.1:1")
	// the gate alone: a refused request must not reach the handler, and what passes isn't of interest here
	gate := newRouter(newAuth(r.st))
	var reached string
	for p := range access.Routes {
		gate.HandleFunc(p, func(w http.ResponseWriter, _ *http.Request) { reached = p })
	}
	srv := httptest.NewServer(keepSignedBody(gate))
	defer srv.Close()
	dev := func(l access.List) *fakeDevice { d := r.device(l); d.srv = srv; return d }
	without := func(n access.Need) *fakeDevice {
		l := access.Everything()
		l.Manage = !n.OrManage
		delete(l.Kinds, n.Kind)
		delete(l.Kinds, n.Or)
		return dev(l)
	}
	everything, stranger, nothing := dev(access.Everything()), &fakeDevice{"nobody", []byte("k"), srv}, dev(access.List{})
	ordinary := access.Everything()
	ordinary.Manage = false
	noManage := dev(ordinary)
	n := 0
	try := func(d *fakeDevice, p string) (int, map[string]any, bool) {
		reached = ""
		m, path := request(p)
		var body any
		if m != "GET" {
			body = map[string]any{}
		}
		code, j := d.call(t, m, path, body)
		return code, j, reached == p
	}
	refused := func(d *fakeDevice, p, what, start string) {
		t.Helper()
		n++
		code, j, in := try(d, p)
		msg, _ := j["error"].(string)
		if code != 403 || in || start != "" && (j["code"] != access.Code || !strings.HasPrefix(msg, start) || !strings.HasSuffix(msg, " You can change that in Settings, Devices.")) {
			t.Errorf("%s %s: %d %v (reached: %v)", p, what, code, j, in)
		}
	}
	passes := func(d *fakeDevice, p, what string) {
		t.Helper()
		n++
		if code, j, in := try(d, p); !in {
			t.Errorf("%s %s did not get in: %d %v", p, what, code, j)
		}
	}
	for p, need := range access.Routes {
		switch need.Who {
		case access.Public, access.Token, access.Service, access.Login:
			continue // a handler of its own checks, tested where it is
		case access.Paired:
			if !need.OrKey {
				refused(stranger, p, "for an unpaired device", "")
			}
			passes(nothing, p, "for a paired device")
		case access.Manager:
			refused(stranger, p, "for an unpaired device", "")
			refused(noManage, p, "for a device that can't manage", "This device can't manage Cloud Companion.")
			passes(dev(access.List{Manage: true}), p, "for a device that can only manage")
		case access.Data:
			if !need.OrKey {
				refused(stranger, p, "for an unpaired device", "")
			}
			refused(without(need), p, "without the kind", "This device ")
			if need.Level == access.Change {
				l := access.Everything()
				l.Kinds[need.Kind] = access.Read
				refused(dev(l), p, "with read only", "This device can only read ")
			}
			just := map[access.Kind]access.Level{need.Kind: need.Level}
			if need.And != "" {
				refused(dev(access.List{Kinds: map[access.Kind]access.Level{need.Kind: need.Level}}), p, "without the second kind", "This device ")
				just[need.And] = access.On
			}
			passes(dev(access.List{Kinds: just}), p, "with just the kind")
			if need.Or != "" {
				passes(dev(access.List{Kinds: map[access.Kind]access.Level{need.Or: access.On}}), p, "with the other kind")
			}
			if need.OrManage {
				passes(dev(access.List{Manage: true}), p, "for a device that can only manage")
			}
		}
		passes(everything, p, "for a device with everything")
	}
	t.Logf("%d routes, %d requests", len(access.Routes), n)
}

func get(t *testing.T, u string) (int, string) {
	t.Helper()
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// A ticket is worth what its device may do when it is used, not when it was given out.
func TestTicketsEndWithTheAccess(t *testing.T) {
	r := newAccessRig(t, "http://127.0.0.1:1", "http://127.0.0.1:1")
	os.MkdirAll(filepath.Join(r.dir, "files", "Music"), 0o755)
	os.WriteFile(filepath.Join(r.dir, "files", "letter.txt"), []byte("dear diary"), 0o600)
	os.WriteFile(filepath.Join(r.dir, "files", "cover.jpg"), []byte("my own picture"), 0o600)
	os.WriteFile(filepath.Join(r.dir, "files", "Music", "a.mp3"), []byte("la la"), 0o600)
	os.WriteFile(filepath.Join(r.dir, "files", "Music", "cover.jpg"), []byte("a cover"), 0o600)
	ticket := func(d *fakeDevice, p string) (int, string) {
		code, j := d.call(t, "POST", "/phe/files/ticket", map[string]any{"path": p})
		u, _ := j["url"].(string)
		return code, u
	}

	d := r.device(may(false, "files", "read"))
	code, u := ticket(d, "letter.txt")
	if code != 200 {
		t.Fatalf("ticket: %d", code)
	}
	if c, b := get(t, r.http.URL+u); c != 200 || b != "dear diary" {
		t.Fatalf("a good ticket: %d %q", c, b)
	}
	if err := r.srv.SetAccess(d.id, may(false, "music", "on")); err != nil {
		t.Fatal(err)
	}
	if c, b := get(t, r.http.URL+u); c != 403 || strings.Contains(b, "diary") {
		t.Fatalf("the ticket outlived the access: %d %q", c, b)
	}

	// with music alone: songs and the covers next to them, nothing else
	for p, want := range map[string]int{"Music/a.mp3": 200, "Music/cover.jpg": 200, "letter.txt": 403, "cover.jpg": 403, "Music": 403, "Music/../letter.txt": 403, "Music/a.mp3/../../letter.txt": 403} {
		if code, _ := ticket(d, p); code != want {
			t.Errorf("music alone, a ticket for %s: %d, not %d", p, code, want)
		}
	}
	_, song := ticket(d, "Music/a.mp3")
	if c, _ := get(t, r.http.URL+song); c != 200 {
		t.Fatalf("a song: %d", c)
	}
	if err := r.srv.Revoke(d.id); err != nil {
		t.Fatal(err)
	}
	if c, _ := get(t, r.http.URL+song); c != 403 {
		t.Errorf("a signed-out device's ticket still plays: %d", c)
	}

	// photos
	os.WriteFile(filepath.Join(r.dir, "files", "Photos"), nil, 0o600)
	p := r.device(may(false, "photos", "on"))
	_, j := p.call(t, "GET", "/phe/photos", nil)
	tk, _ := j["ticket"].(string)
	if tk == "" {
		t.Fatalf("photos: %v", j)
	}
	if c, _ := get(t, r.http.URL+"/phe/photos/img?t="+tk+"&src=f&id=nothing.jpg"); c == 403 {
		t.Fatalf("a good photo ticket was refused")
	}
	r.srv.SetAccess(p.id, may(false, "files", "read"))
	if c, _ := get(t, r.http.URL+"/phe/photos/img?t="+tk+"&src=f&id=nothing.jpg"); c != 403 {
		t.Errorf("the photo ticket outlived the access: %d", c)
	}
}

func TestARunningDownloadIsCut(t *testing.T) {
	r := newAccessRig(t, "http://127.0.0.1:1", "http://127.0.0.1:1")
	big := filepath.Join(r.dir, "files", "big.bin")
	f, _ := os.Create(big)
	f.Truncate(1 << 30) // far more than the sockets hold
	f.Close()
	for _, how := range []string{"off", "signed out", "by another process"} {
		d := r.device(may(false, "files", "read"))
		_, j := d.call(t, "POST", "/phe/files/ticket", map[string]any{"path": "big.bin"})
		resp, err := http.Get(r.http.URL + j["url"].(string))
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%v %v", resp, err)
		}
		if _, err := io.ReadFull(resp.Body, make([]byte, 1<<20)); err != nil {
			t.Fatal(err)
		}
		switch how {
		case "off":
			err = r.srv.SetAccess(d.id, may(false, "music", "on"))
		case "signed out":
			err = r.srv.Revoke(d.id)
		default: // `phecloud revoke`: seen within a few seconds
			err = r.st.Revoke(d.id)
		}
		if err != nil {
			t.Fatal(err)
		}
		until(t, how+": the server cuts it", func() bool { return len(r.srv.Live.Who()) == 0 })
		if n, err := io.Copy(io.Discard, resp.Body); err == nil {
			t.Errorf("%s: the download went on to its end (%d bytes more)", how, n)
		}
		resp.Body.Close()
	}
}

// An agent's answer goes on after its request: it ends when the device that asked may no longer use the AI models.
func TestARunningAnswerIsCut(t *testing.T) {
	asked := make(chan struct{}, 9)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			io.WriteString(w, `{"data":[{"id":"small"}]}`)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			http.NotFound(w, r)
			return
		}
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"The first words"}}]}`+"\n\n")
		w.(http.Flusher).Flush()
		asked <- struct{}{}
		<-r.Context().Done()
	}))
	defer up.Close()
	t.Setenv("PHECLOUD_AI_OLLAMA_URL", up.URL)
	r := newAccessRig(t, "http://127.0.0.1:1", "http://127.0.0.1:1")
	owner := r.device(access.Everything())
	_, a := owner.call(t, "POST", "/phe/agents", map[string]any{"name": "Ada", "model": "local/small"})
	_, j := owner.call(t, "POST", "/phe/agents/chats", map[string]any{"agent": a["id"]})
	c := fmt.Sprintf("/phe/agents/chats/%v", j["id"])
	for _, how := range []string{"off", "signed out", "by another process"} {
		d := r.device(may(false, "ai", "on"))
		if code, j := d.call(t, "POST", c+"/send", map[string]any{"text": "Hello"}); code != 200 {
			t.Fatalf("%d %v", code, j)
		}
		<-asked
		var err error
		switch how {
		case "off":
			err = r.srv.SetAccess(d.id, may(false, "mail", "read"))
		case "signed out":
			err = r.srv.Revoke(d.id)
		default: // `phecloud revoke`: seen within a few seconds
			err = r.st.Revoke(d.id)
		}
		if err != nil {
			t.Fatal(err)
		}
		var m store.AgentMsg
		until(t, how+": the answer ends", func() bool {
			m = r.st.AgentMsgsBefore(int64(j["id"].(float64)), 0, 1)[0]
			return m.State != store.StateWriting && len(r.srv.Live.Who()) == 0
		})
		if m.State != store.StateStopped || !strings.Contains(m.Error, "has no access to it now") {
			t.Errorf("%s: %+v", how, m)
		}
	}
}

func TestARunningUploadIsCutAndNotKept(t *testing.T) {
	r := newAccessRig(t, "http://127.0.0.1:1", "http://127.0.0.1:1")
	d := r.device(may(false, "files", "change"))
	pr, pw := io.Pipe()
	u, _ := url.Parse(r.http.URL + "/phe/files/upload?path=")
	req, _ := http.NewRequest("POST", u.String(), pr)
	req.Header.Set("Content-Type", "multipart/form-data; boundary=XX")
	req.Header.Set("X-Phe-Auth", signV2Hash(d.id, d.key, "POST", u, "u"))
	got := make(chan int, 1)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			got <- 0
			return
		}
		resp.Body.Close()
		got <- resp.StatusCode
	}()
	io.WriteString(pw, "--XX\r\nContent-Disposition: form-data; name=\"file\"; filename=\"late.txt\"\r\n\r\nfirst part")
	until(t, "the upload runs", func() bool { return len(r.srv.Live.Who()) == 1 })
	if err := r.srv.SetAccess(d.id, may(false, "files", "read")); err != nil {
		t.Fatal(err)
	}
	io.WriteString(pw, " and the rest\r\n--XX--\r\n") // may fail: the server has hung up
	pw.Close()
	if c := <-got; c == 200 {
		t.Error("the upload was taken")
	}
	left, _ := os.ReadDir(filepath.Join(r.dir, "files"))
	for _, e := range left {
		if strings.Contains(e.Name(), "late") {
			t.Errorf("%s was kept", e.Name())
		}
	}
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("waited in vain: " + what)
		}
	}
}

// The cloud browser's stream and its bridge belong to the device they were opened for: they end when it is switched off, Neko is
// told to sign the device out, and neither the old token nor the old ticket opens anything again.
func TestTheBrowserStreamIsCut(t *testing.T) {
	logouts := make(chan string, 4)
	neko := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			io.WriteString(w, `{"token":"tok1"}`)
		case "/api/logout":
			logouts <- r.Header.Get("Authorization")
		case "/api/ws":
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			c.Write(r.Context(), websocket.MessageText, []byte("hello"))
			c.Read(r.Context())
		default:
			if r.Header.Get("Cookie") != "" {
				w.WriteHeader(500)
				return
			}
			io.WriteString(w, "neko")
		}
	}))
	defer neko.Close()
	r := newAccessRig(t, neko.URL, "http://127.0.0.1:1")
	d := r.device(may(false, "browser", "on"))
	_, j := d.call(t, "GET", "/phe/browser/ticket", nil)
	tok, _ := j["token"].(string)
	tk, _ := j["bridge"].(string)
	if tok != "tok1" || tk == "" {
		t.Fatalf("ticket: %v", j)
	}
	if c, b := get(t, r.http.URL+"/phe/browser/neko/api/x?token="+tok); c != 200 || b != "neko" {
		t.Fatalf("with the token: %d %s", c, b)
	}
	for _, bad := range []string{"", "?token=", "?token=other"} { // Neko's own sign-in can't be reached either
		if c, _ := get(t, r.http.URL+"/phe/browser/neko/api/login"+bad); c != 403 {
			t.Errorf("the stream without a token of ours (%q): %d", bad, c)
		}
	}
	ws := strings.Replace(r.http.URL, "http", "ws", 1)
	ctx := t.Context()
	stream, _, err := websocket.Dial(ctx, ws+"/phe/browser/neko/api/ws?token="+tok, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, b, err := stream.Read(ctx); err != nil || string(b) != "hello" {
		t.Fatalf("the stream: %q %v", b, err)
	}
	bridge, _, err := websocket.Dial(ctx, ws+"/phe/browser/bridge?t="+url.QueryEscape(tk), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := bridge.Read(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.srv.SetAccess(d.id, may(false)); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]*websocket.Conn{"stream": stream, "bridge": bridge} {
		if _, b, err := c.Read(ctx); err == nil {
			t.Errorf("the %s went on: %q", name, b)
		}
	}
	if a := <-logouts; a != "Bearer tok1" {
		t.Errorf("Neko's sign-out came with %q", a)
	}
	if c, _ := get(t, r.http.URL+"/phe/browser/neko/api/x?token="+tok); c != 403 {
		t.Errorf("the old token still opens the stream: %d", c)
	}
	if _, resp, err := websocket.Dial(ctx, ws+"/phe/browser/bridge?t="+url.QueryEscape(tk), nil); err == nil || resp == nil || resp.StatusCode != 403 {
		t.Errorf("the old ticket still opens the bridge: %v", err)
	}
	if code, _ := d.call(t, "GET", "/phe/browser/ticket", nil); code != 403 {
		t.Errorf("a new ticket: %d", code)
	}
}

func TestTheAndroidBridgeIsTold(t *testing.T) {
	cuts := make(chan string, 4)
	bridge := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		cuts <- r.Method + " " + r.URL.Path + " " + deviceTicketDev("androidsecret", "androidcut", string(b), time.Now())
	}))
	defer bridge.Close()
	r := newAccessRig(t, "http://127.0.0.1:1", bridge.URL)
	d, e := r.device(may(false, "android", "on")), r.device(may(false, "android", "on"))
	r.srv.SetAccess(d.id, may(false, "files", "read"))
	if got := <-cuts; got != "POST /cut "+d.id {
		t.Errorf("switched off: %q", got)
	}
	r.srv.Revoke(e.id)
	if got := <-cuts; got != "POST /cut "+e.id {
		t.Errorf("signed out: %q", got)
	}
}

// The list of a device over REST: what is wrong changes nothing, the last device that can manage keeps that until there is
// another way in, and a device can give up managing itself and still get its answer.
func TestSetAccessRoute(t *testing.T) {
	r := newAccessRig(t, "http://127.0.0.1:1", "http://127.0.0.1:1")
	boss, phone := r.device(access.Everything()), r.device(access.Ordinary())
	put := func(d *fakeDevice, id string, in map[string]any) (int, map[string]any) {
		return d.call(t, "PUT", "/phe/devices/"+id+"/access", in)
	}
	for _, bad := range []map[string]any{{}, {"manage": true}, {"access": map[string]string{}}, {"manage": false, "access": map[string]string{"flies": "read"}},
		{"manage": false, "access": map[string]string{"files": "write"}}, {"manage": false, "access": map[string]string{"photos": "read"}}} {
		if code, _ := put(boss, phone.id, bad); code != 400 {
			t.Errorf("%v: %d", bad, code)
		}
	}
	if l, _ := r.st.Access(phone.id); !l.Same(access.Ordinary()) {
		t.Fatalf("a wrong request changed the list: %+v", l)
	}
	if code, _ := put(phone, phone.id, map[string]any{"manage": true, "access": access.Everything().Map()}); code != 403 {
		t.Fatalf("a device gave itself access: %d", code)
	}
	if code, j := put(boss, phone.id, map[string]any{"manage": false, "access": map[string]string{"files": "read", "mail": "off"}}); code != 200 || len(j["access"].(map[string]any)) != 1 {
		t.Fatalf("a change: %d %v", code, j)
	}
	if l, _ := r.st.Access(phone.id); !l.Same(may(false, "files", "read")) {
		t.Fatalf("kept: %+v", l)
	}
	if code, _ := put(boss, "nobody", map[string]any{"manage": false, "access": map[string]string{}}); code != 404 {
		t.Errorf("an unknown device: %d", code)
	}
	less := map[string]any{"manage": false, "access": access.Ordinary().Map()}
	if code, j := put(boss, boss.id, less); code != 409 || !strings.HasPrefix(j["error"].(string), "This is the last device") {
		t.Fatalf("the last device that can manage: %d %v", code, j)
	}
	if err := r.srv.Revoke(boss.id); err != server.ErrLastManager {
		t.Fatalf("signing the last one out: %v", err)
	}
	// a password is a way back in
	if err := r.st.SetOwnerPassword("kim", "a long password"); err != nil {
		t.Fatal(err)
	}
	if code, j := put(boss, boss.id, less); code != 200 || j["manage"] != false {
		t.Fatalf("with another way in: %d %v", code, j)
	}
	if code, _ := put(boss, boss.id, map[string]any{"manage": true, "access": map[string]string{}}); code != 403 {
		t.Error("it still manages")
	}
}

// The web app's own state: a kind's keys go by the kind.
func TestPrefsGoByTheirKind(t *testing.T) {
	r := newAccessRig(t, "http://127.0.0.1:1", "http://127.0.0.1:1")
	all, reads, none := r.device(access.Everything()), r.device(may(false, "feeds", "read")), r.device(may(false, "files", "read"))
	for _, k := range []string{"feeds.starred", "desktop.dock"} {
		if code, j := all.call(t, "PUT", "/phe/prefs/"+k, map[string]any{"value": "x"}); code != 200 {
			t.Fatalf("%s: %d %v", k, code, j)
		}
	}
	if code, _ := reads.call(t, "PUT", "/phe/prefs/feeds.starred", map[string]any{"value": ""}); code != 403 {
		t.Errorf("a device that only reads feeds starred one: %d", code)
	}
	if code, _ := none.call(t, "PUT", "/phe/prefs/desktop.dock", map[string]any{"value": ""}); code != 200 {
		t.Errorf("the desktop's own state: %d", code)
	}
	has := func(d *fakeDevice, k string) bool {
		_, j := d.call(t, "GET", "/phe/prefs", nil)
		_, ok := j["prefs"].(map[string]any)[k]
		return ok
	}
	if !has(reads, "feeds.starred") || has(none, "feeds.starred") || !has(none, "desktop.dock") {
		t.Error("the keys a device is given don't follow its kinds")
	}
}

// Who a number belongs to is from the contacts: without them the conversations carry no names.
func TestNamesNeedContacts(t *testing.T) {
	r := newAccessRig(t, "http://127.0.0.1:1", "http://127.0.0.1:1")
	if _, err := r.srv.Hub.SaveContact(proto.Contact{Name: "Ada Lovelace", Phones: []proto.Labeled{{Type: "cell", Value: "+358401234567"}}}); err != nil {
		t.Fatal(err)
	}
	r.st.SMSUpload("p", []store.SMS{{DevMsgID: "1", Number: "+358401234567", Dir: "in", Body: "x", TS: 1}})
	for l, want := range map[string]bool{"off": false, "read": true} {
		_, j := r.device(may(false, "sms", "read", "contacts", l)).call(t, "GET", "/sms/conversations", nil)
		b, _ := json.Marshal(j)
		if !strings.Contains(string(b), "+358401234567") || strings.Contains(string(b), "Ada") != want {
			t.Errorf("contacts %s: %s", l, b)
		}
	}
}

// A phone login: files over WebDAV follow its level, on the next request and on one that runs.
func TestLoginAccess(t *testing.T) {
	r := newAccessRig(t, "http://127.0.0.1:1", "http://127.0.0.1:1")
	boss := r.device(access.Everything())
	code, j := boss.call(t, "POST", "/phe/sip/logins", map[string]any{"name": "e7", "access": map[string]string{"files": "read"}})
	pw, _ := j["password"].(string)
	if code != 200 || pw == "" {
		t.Fatalf("a login: %d %v", code, j)
	}
	big := filepath.Join(r.dir, "files", "big.bin")
	f, _ := os.Create(big)
	f.Truncate(1 << 30)
	f.Close()
	dav := func(method, p, body string) *http.Response {
		req, _ := http.NewRequest(method, r.http.URL+"/dav/"+p, strings.NewReader(body))
		req.SetBasicAuth("e7", pw)
		if method == "MOVE" || method == "COPY" {
			req.Header.Set("Destination", r.http.URL+"/dav/other.bin")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	for m, want := range map[string]bool{"PROPFIND": true, "OPTIONS": true, "HEAD": true, "PUT": false, "DELETE": false, "MKCOL": false, "MOVE": false, "COPY": false, "PROPPATCH": false, "LOCK": false, "UNLOCK": false, "POST": false, "PATCH": false} {
		p := "big.bin"
		if m == "PUT" || m == "MKCOL" {
			p = "new"
		}
		resp := dav(m, p, "")
		resp.Body.Close()
		if in := resp.StatusCode != 403; in != want {
			t.Errorf("%s with files read only: %d", m, resp.StatusCode)
		}
	}
	if l, _ := os.ReadDir(filepath.Join(r.dir, "files")); len(l) != 1 {
		t.Errorf("something changed: %v", l)
	}
	resp := dav("GET", "big.bin", "")
	io.ReadFull(resp.Body, make([]byte, 1<<20))
	if code, _ := boss.call(t, "PUT", "/phe/sip/logins/e7/access", map[string]any{"access": map[string]string{"sms": "read"}}); code != 200 {
		t.Fatalf("a change: %d", code)
	}
	if _, err := io.Copy(io.Discard, resp.Body); err == nil {
		t.Error("the running download went on")
	}
	resp.Body.Close()
	if resp := dav("GET", "big.bin", ""); resp.StatusCode != 403 {
		t.Errorf("files are off: %d", resp.StatusCode)
	}
	for _, bad := range []map[string]any{{}, {"access": map[string]string{"mail": "read"}}, {"access": map[string]string{"files": "on"}}} {
		if code, _ := boss.call(t, "PUT", "/phe/sip/logins/e7/access", bad); code != 400 {
			t.Errorf("%v: %d", bad, code)
		}
	}
	if code, _ := boss.call(t, "PUT", "/phe/sip/logins/nobody/access", map[string]any{"access": map[string]string{}}); code != 404 {
		t.Error("a login that isn't there")
	}
}

// A feed on the home network makes this server fetch from it: only a device that can manage may add one, whichever way.
func TestFeedsOnThisNetwork(t *testing.T) {
	inside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `<rss version="2.0"><channel><title>In</title><item><title>a</title><guid>1</guid></item></channel></rss>`)
	}))
	defer inside.Close()
	r := newAccessRig(t, "http://127.0.0.1:1", "http://127.0.0.1:1")
	d := r.device(may(false, "feeds", "change"))
	if code, _ := d.call(t, "POST", "/phe/feeds/add", map[string]any{"url": inside.URL}); code != 403 {
		t.Errorf("add: %d", code)
	}
	if code, _ := d.call(t, "POST", "/phe/feeds", map[string]any{"feeds": []map[string]any{{"name": "x", "url": inside.URL}}}); code != 403 {
		t.Errorf("the whole list: %d", code)
	}
	if code, j := r.device(access.Everything()).call(t, "POST", "/phe/feeds/add", map[string]any{"url": inside.URL}); code != 200 {
		t.Errorf("a device that can manage: %d %v", code, j)
	}
}

// What Cloud Companion may do on a connected account is set on Connections, only by a device that can manage.
func TestAccountAccess(t *testing.T) {
	r := newAccessRig(t, "http://127.0.0.1:1", "http://127.0.0.1:1")
	boss := r.device(access.Everything())
	mail, err := r.m.Add("imap", "generic", "Mail", `{"smtp":{"host":"127.0.0.1","port":1,"tls":"plain"},"from":"me@example.org"}`, "x")
	if err != nil {
		t.Fatal(err)
	}
	r.m.Add("webdav", "generic", "Folder", `{}`, "x")
	shown := func() string {
		_, j := boss.call(t, "GET", "/phe/connections", nil)
		var out []string // made in the same second: in either order
		for _, a := range j["accounts"].([]any) {
			m := a.(map[string]any)
			out = append(out, fmt.Sprint(m["kind"], " ", m["access"], " ", m["writes"], ";"))
		}
		slices.Sort(out)
		return strings.Join(out, "")
	}
	if got := shown(); got != "imap change true;webdav change false;" {
		t.Fatalf("new accounts: %s", got)
	}
	p := "/phe/connections/" + mail.ID + "/access"
	less := access.Everything()
	less.Manage = false
	if code, j := r.device(less).call(t, "PUT", p, map[string]any{"access": "read"}); code != 403 || j["code"] != access.Code {
		t.Errorf("a device that can't manage: %d %v", code, j)
	}
	if code, _ := boss.call(t, "PUT", p, map[string]any{"access": "read"}); code != 200 {
		t.Fatalf("read only: %d", code)
	}
	if got := shown(); got != "imap read true;webdav change false;" {
		t.Errorf("after the change: %s", got)
	}
	for _, bad := range []any{"on", "off", ""} {
		if code, _ := boss.call(t, "PUT", p, map[string]any{"access": bad}); code != 400 {
			t.Errorf("%q: %d", bad, code)
		}
	}
}
