// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Command phecloud-node: a device on the /ws API (docs/nodes.md), for scripts and end-to-end tests. It pairs once (the
// key is kept in -state), then runs one action and prints JSON lines:
//
//	phecloud-node -url ws://host:8080/ws -code ABCD-EF12 nodes
//	phecloud-node -url ws://host:8080/ws cmd -to <dev> -cap device.ring -args '{"seconds":5}'
//	phecloud-node -url ws://host:8080/ws listen -sync sms,chat -n 1 -timeout 30s
//	phecloud-node -url ws://host:8080/ws send '{"t":"sms","messages":[]}' -reply smsres
//	phecloud-node -url ws://host:8080/ws rest POST /sms/send '{"device":"<dev>","number":"+491711234567","body":"hi"}'
//
// rest signs a REST call as this device (v2, as the web app does): with a code from `paircode --manage` it reaches the routes that manage the server.
package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/phorepoc/cloud-companion/internal/proto"
	"nhooyr.io/websocket"
)

type state struct {
	Dev string `json:"dev"`
	Key []byte `json:"key"`
}

type link struct {
	c   *websocket.Conn
	ctx context.Context
}

func (l *link) write(v any) error {
	b, err := proto.Marshal(v)
	if err != nil {
		return err
	}
	return l.c.Write(l.ctx, websocket.MessageBinary, b)
}

func (l *link) read() (map[string]any, error) {
	_, b, err := l.c.Read(l.ctx)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := proto.Decode(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func main() {
	url := flag.String("url", "ws://127.0.0.1:8080/ws", "the server's /ws")
	code := flag.String("code", "", "pairing code (first run)")
	name := flag.String("name", "phecloud-node", "device name")
	stf := flag.String("state", "node-state.json", "saved device key")
	timeout := flag.Duration("timeout", 30*time.Second, "how long to wait")
	flag.Parse()
	if flag.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "usage: phecloud-node [flags] nodes | cmd -to DEV -cap CAP [-args JSON] | listen -sync a,b [-n N] | send FRAME -reply TYPE")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	l, err := connect(ctx, *url, *code, *name, *stf)
	if err != nil {
		fail(err)
	}
	defer l.c.Close(websocket.StatusNormalClosure, "")
	args := flag.Args()[1:]
	switch flag.Arg(0) {
	case "nodes":
		must(l.write(proto.Header{T: proto.TNodes}))
		print(waitFor(l, proto.TNodeList, 0))
	case "cmd":
		fs := flag.NewFlagSet("cmd", flag.ExitOnError)
		to, cp, a := fs.String("to", "", "device id"), fs.String("cap", "", "command"), fs.String("args", "", "JSON object")
		fs.Parse(args)
		var am map[string]any
		if *a != "" {
			must(json.Unmarshal([]byte(*a), &am))
		}
		must(l.write(proto.Cmd{T: proto.TCmd, ID: 1, To: *to, Cap: *cp, Args: am}))
		print(waitFor(l, proto.TCmdRes, 1))
	case "listen":
		fs := flag.NewFlagSet("listen", flag.ExitOnError)
		sy, caps, n := fs.String("sync", "", "topics"), fs.String("caps", "", "caps to announce"), fs.Int("n", 1, "events to wait for")
		fs.Parse(args)
		must(l.write(proto.Node{T: proto.TNode, Sync: split(*sy), Caps: split(*caps)}))
		for got := 0; got < *n; {
			m, err := l.read()
			if err != nil {
				fail(err)
			}
			if m["t"] == proto.TEvent && m["topic"] != "nodes" {
				print(m)
				got++
			}
		}
	case "send":
		fs := flag.NewFlagSet("send", flag.ExitOnError)
		reply := fs.String("reply", "", "the answer's frame type")
		sy := fs.String("sync", "", "topics to announce first (a chat frame is answered only for a node that syncs chat)")
		fs.Parse(args[min(1, len(args)):])
		if len(args) < 1 {
			fail(errors.New("send FRAME"))
		}
		var f map[string]any
		must(json.Unmarshal([]byte(args[0]), &f))
		if _, ok := f["id"]; !ok {
			f["id"] = 1
		}
		if *sy != "" {
			must(l.write(proto.Node{T: proto.TNode, Sync: split(*sy)}))
		}
		must(l.write(whole(f)))
		print(waitFor(l, *reply, -1))
	case "rest":
		if len(args) < 2 {
			fail(errors.New("rest METHOD PATH [JSON]"))
		}
		body := ""
		if len(args) > 2 {
			body = args[2]
		}
		var st state
		b, _ := os.ReadFile(*stf)
		json.Unmarshal(b, &st)
		base := strings.TrimSuffix(strings.Replace(strings.Replace(*url, "wss://", "https://", 1), "ws://", "http://", 1), "/ws")
		req, err := http.NewRequestWithContext(ctx, args[0], base+args[1], strings.NewReader(body))
		must(err)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		nb := make([]byte, 16)
		rand.Read(nb)
		nonce, bh := hex.EncodeToString(nb), sha256.Sum256([]byte(body))
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		target := req.URL.EscapedPath()
		if req.URL.RawQuery != "" {
			target += "?" + req.URL.RawQuery
		}
		pre := "v2." + st.Dev + "." + ts + "." + nonce + "." + hex.EncodeToString(bh[:])
		m := hmac.New(sha256.New, st.Key)
		m.Write([]byte(pre + "." + args[0] + " " + target))
		req.Header.Set("X-Phe-Auth", pre+"."+hex.EncodeToString(m.Sum(nil)))
		res, err := http.DefaultClient.Do(req)
		must(err)
		out, _ := io.ReadAll(res.Body)
		fmt.Println(strings.TrimSpace(string(out)))
		if res.StatusCode >= 300 {
			os.Exit(1)
		}
	default:
		fail(errors.New("unknown action " + flag.Arg(0)))
	}
}

func split(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, ",")
}

func connect(ctx context.Context, url, code, name, stf string) (*link, error) {
	c, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		return nil, err
	}
	c.SetReadLimit(proto.MaxFrame)
	l := &link{c: c, ctx: ctx}
	ch, err := l.read()
	if err != nil {
		return nil, err
	}
	nonce, _ := ch["nonce"].([]byte)
	var st state
	if b, err := os.ReadFile(stf); err == nil {
		json.Unmarshal(b, &st)
	}
	if st.Dev == "" {
		if code == "" {
			return nil, errors.New("not paired: give -code")
		}
		must(l.write(proto.Pair{T: proto.TPair, Code: code, Name: name}))
		w, err := l.read()
		if err != nil {
			return nil, err
		}
		if w["t"] != proto.TWelcome {
			return nil, fmt.Errorf("pairing: %v", w["msg"])
		}
		st.Dev, _ = w["dev"].(string)
		st.Key, _ = w["key"].([]byte)
		b, _ := json.Marshal(st)
		must(os.WriteFile(stf, b, 0o600))
		return l, nil
	}
	m := hmac.New(sha256.New, st.Key)
	m.Write(nonce)
	m.Write([]byte("phecloud-v1"))
	must(l.write(proto.Hello{T: proto.THello, Dev: st.Dev, Mac: m.Sum(nil)}))
	w, err := l.read()
	if err != nil {
		return nil, err
	}
	if w["t"] != proto.TWelcome {
		return nil, fmt.Errorf("sign-in: %v", w["msg"])
	}
	return l, nil
}

// waitFor reads until a frame of type t (with that id, unless id is -1 or the frame has none).
func waitFor(l *link, t string, id int) map[string]any {
	for {
		m, err := l.read()
		if err != nil {
			fail(err)
		}
		if m["t"] == proto.TError {
			fail(fmt.Errorf("server: %v", m["msg"]))
		}
		if m["t"] != t {
			continue
		}
		if got, ok := m["id"]; ok && id >= 0 && fmt.Sprint(got) != fmt.Sprint(id) {
			continue
		}
		return m
	}
}

func print(m map[string]any) {
	b, err := json.Marshal(plain(m))
	if err != nil {
		fail(err)
	}
	fmt.Println(string(b))
}

// plain makes decoded CBOR printable as JSON: nested maps have any keys, byte strings become hex.
func plain(v any) any {
	switch x := v.(type) {
	case map[any]any:
		m := map[string]any{}
		for k, e := range x {
			m[fmt.Sprint(k)] = plain(e)
		}
		return m
	case map[string]any:
		m := map[string]any{}
		for k, e := range x {
			m[k] = plain(e)
		}
		return m
	case []any:
		for i := range x {
			x[i] = plain(x[i])
		}
		return x
	case []byte:
		return fmt.Sprintf("%x", x)
	}
	return v
}

func must(err error) {
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "phecloud-node:", err)
	os.Exit(1)
}

// whole turns JSON's numbers that are whole back into integers: the frames' ids, limits and cursors are ints, and CBOR keeps a float a
// float.
func whole(v any) any {
	switch x := v.(type) {
	case float64:
		if x == float64(int64(x)) {
			return int64(x)
		}
	case map[string]any:
		for k, e := range x {
			x[k] = whole(e)
		}
	case []any:
		for i, e := range x {
			x[i] = whole(e)
		}
	}
	return v
}
