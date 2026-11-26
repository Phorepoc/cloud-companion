// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// The fake against the app's own IRC client (internal/irc): a password for no account is refused, the nick alone connects, and a
// second client with the same nick gets another one.
package irc

import (
	"context"
	"bufio"
	"crypto/tls"
	"net"
	"strings"
	"testing"
	"time"

	app "github.com/phorepoc/cloud-companion/internal/irc"
)

func TestLogin(t *testing.T) {
	tc, err := TLSConfig()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", tc)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go New().Serve(ctx, ln)
	cfg := app.Cfg{Server: ln.Addr().String(), Nick: "cc", Insecure: true, Channels: []string{"#team"}}
	if _, err := app.Test(ctx, cfg, "definitely-wrong"); err == nil || !strings.Contains(err.Error(), "login refused") {
		t.Fatalf("wrong password: %v", err)
	}
	if msg, err := app.Test(ctx, cfg, ""); err != nil || msg != "connected as cc" {
		t.Fatalf("nick alone: %q %v", msg, err)
	}

	// a nick in use: the client is told and takes another
	// (the server frees the nick of the client before when it sees that one go: try again for a moment, as a person would)
	var held *tls.Conn
	for i := 0; ; i++ {
		c, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{InsecureSkipVerify: true})
		if err != nil {
			t.Fatal(err)
		}
		c.Write([]byte("NICK cc\r\nUSER cc s e :x\r\n"))
		buf := make([]byte, 512)
		n, _ := c.Read(buf)
		if strings.Contains(string(buf[:n]), " 001 cc ") {
			held = c
			break
		}
		c.Close()
		if i == 50 {
			t.Fatalf("no welcome: %q", buf[:n])
		}
		time.Sleep(20 * time.Millisecond)
	}
	defer held.Close()
	if msg, err := app.Test(ctx, cfg, ""); err != nil || !strings.Contains(msg, "cc is taken") {
		t.Fatalf("taken nick: %q %v", msg, err)
	}
}

// Two people on the fake network: a private message reaches the other's client with who sent it; a nick no one has is answered 401.
func TestPrivateMessagesAreRelayed(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go New().Serve(ctx, ln)
	join := func(nick string) (net.Conn, *bufio.Reader) {
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		c.Write([]byte("NICK " + nick + "\r\nUSER " + nick + " s e :x\r\n"))
		r := bufio.NewReader(c)
		until(t, c, r, " 001 "+nick+" ")
		return c, r
	}
	a, ar := join("alice")
	defer a.Close()
	b, br := join("bob")
	defer b.Close()
	a.Write([]byte("PRIVMSG bob :hello there\r\n"))
	until(t, b, br, ":alice!alice@fake PRIVMSG bob :hello there")
	b.Write([]byte("PRIVMSG Alice :hi\r\n"))
	until(t, a, ar, ":bob!bob@fake PRIVMSG Alice :hi")
	a.Write([]byte("PRIVMSG nobody :anyone?\r\n"))
	until(t, a, ar, " 401 alice nobody ")
}

// until reads lines until one holds want (2 s at most).
func until(t *testing.T, c net.Conn, r *bufio.Reader, want string) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	for {
		l, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("no %q: %v", want, err)
		}
		if strings.Contains(l, want) {
			return
		}
	}
}
