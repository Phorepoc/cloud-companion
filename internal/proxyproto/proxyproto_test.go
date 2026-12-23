// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package proxyproto

import (
	"io"
	"net"
	"testing"
)

const v4 = signature + "\x21\x11\x00\x0c" + "\x64\x40\x00\x07" + "\x64\x40\x00\x01" + "\xc3\x50" + "\x1c\xe8" // 100.64.0.7:50000 to 100.64.0.1:7400

func TestListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := NewListener(ln)
	defer l.Close()
	dial := func(s string) net.Conn {
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		io.WriteString(c, s)
		return c
	}
	dial("") // says nothing: must not hold up the others
	for name, bad := range map[string]string{
		"no header":      "GET / HTTP/1.1\r\nHost: x\r\n\r\n",
		"version 1":      "PROXY TCP4 100.64.0.7 100.64.0.1 50000 7400\r\n",
		"too long":       signature + "\x21\x11\xff\xff",
		"short address":  signature + "\x21\x11\x00\x04\x64\x40\x00\x07",
		"unix addresses": signature + "\x21\x31\x00\x00",
	} {
		c := dial(bad)
		if _, err := c.Read(make([]byte, 1)); err == nil { // closed by the listener
			t.Errorf("%s: kept open", name)
		}
	}
	for _, c := range []struct{ name, header, want string }{
		{"IPv4", v4, "100.64.0.7:50000"},
		{"IPv6", signature + "\x21\x21\x00\x24" + "\xfd\x7a\x11\x5c\xa1\xe0\x00\x00\x00\x00\x00\x00\x00\x00\x00\x07" +
			"\xfd\x7a\x11\x5c\xa1\xe0\x00\x00\x00\x00\x00\x00\x00\x00\x00\x01" + "\xc3\x50\x1c\xe8", "[fd7a:115c:a1e0::7]:50000"},
	} {
		dial(c.header + "hello")
		got, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		b := make([]byte, 5)
		if _, err := io.ReadFull(got, b); err != nil || string(b) != "hello" || got.RemoteAddr().String() != c.want {
			t.Errorf("%s: %s %q %v", c.name, got.RemoteAddr(), b, err)
		}
	}
	d := dial(signature + "\x20\x00\x00\x00") // LOCAL
	if got, err := l.Accept(); err != nil || got.RemoteAddr().String() != d.LocalAddr().String() {
		t.Errorf("local: %v %v", got, err)
	}
	l.Close()
	if _, err := l.Accept(); err == nil {
		t.Error("accepts after Close")
	}
}
