// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package proxyproto reads the PROXY protocol, version 2 (haproxy.org/download/3.0/doc/proxy-protocol.txt): a proxy that forwards plain
// TCP says in a few bytes ahead of the connection who its client is. The phone port uses it behind Tailscale (docs/tailscale.md):
// without it every phone on the tailnet would have the address of Tailscale's container.
//
// It is only for a port of its own that nobody but the proxy can reach: whoever connects chooses the address.
package proxyproto

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"
)

// headerWait is how long a connection may take to say who its client is.
const headerWait = 5 * time.Second

const signature = "\r\n\r\n\x00\r\nQUIT\n"

var errHeader = errors.New("no PROXY protocol header")

type conn struct {
	net.Conn
	client net.Addr
}

func (c *conn) RemoteAddr() net.Addr { return c.client }

// Listener gives the connections of another listener with their clients' addresses. One without a header is closed.
type Listener struct {
	net.Listener
	conns chan net.Conn
	done  chan struct{}
	err   error
	once  sync.Once
}

// NewListener reads headers on ln, each connection in its own time, so a slow one holds up nobody.
func NewListener(ln net.Listener) *Listener {
	l := &Listener{Listener: ln, conns: make(chan net.Conn), done: make(chan struct{})}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				l.stop(err)
				return
			}
			go func() {
				c.SetReadDeadline(time.Now().Add(headerWait))
				client, err := readHeader(c)
				if err != nil {
					c.Close()
					return
				}
				c.SetReadDeadline(time.Time{})
				if client == nil { // LOCAL: the proxy's own check
					client = c.RemoteAddr()
				}
				select {
				case l.conns <- &conn{c, client}:
				case <-l.done:
					c.Close()
				}
			}()
		}
	}()
	return l
}

func (l *Listener) stop(err error) { l.once.Do(func() { l.err = err; close(l.done) }) }

func (l *Listener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, l.err
	}
}

func (l *Listener) Close() error {
	l.stop(net.ErrClosed)
	return l.Listener.Close()
}

// readHeader reads exactly the header, nothing of what follows; a nil address: the connection is the proxy's own.
func readHeader(r io.Reader) (net.Addr, error) {
	var h [16]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return nil, err
	}
	if string(h[:12]) != signature || h[12]>>4 != 2 {
		return nil, errHeader
	}
	n := binary.BigEndian.Uint16(h[14:])
	if n > 2048 {
		return nil, errHeader
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	if h[12]&0xf == 0 {
		return nil, nil
	}
	switch { // source address, destination address, source port, destination port
	case h[12]&0xf == 1 && h[13] == 0x11 && n >= 12:
		return net.TCPAddrFromAddrPort(netip.AddrPortFrom(netip.AddrFrom4([4]byte(b[:4])), binary.BigEndian.Uint16(b[8:]))), nil
	case h[12]&0xf == 1 && h[13] == 0x21 && n >= 36:
		return net.TCPAddrFromAddrPort(netip.AddrPortFrom(netip.AddrFrom16([16]byte(b[:16])), binary.BigEndian.Uint16(b[32:]))), nil
	}
	return nil, errHeader
}
