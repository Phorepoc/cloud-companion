// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package davhub

import (
	"errors"
	"log/slog"
	"net/http"
)

// The kinds of Problem an app acts on (proto.HubRes.Code).
const (
	Conflict = "conflict" // changed on another device since it was read: nothing was saved or deleted
	Gone     = "gone"     // deleted on another device
	Away     = "away"     // the hub does not answer
)

// Problem is a failure of the hub in words for the person using an app, with its kind for the app itself, which then has no need
// to read the words.
type Problem struct{ Code, Text string }

func (p *Problem) Error() string { return p.Text }

// Code is the kind of a hub failure, "" for any other error.
func Code(err error) string {
	var p *Problem
	if errors.As(err, &p) {
		return p.Code
	}
	return ""
}

var (
	errAway        = &Problem{Away, "Mail, contacts and calendar can't be reached right now. Try again in a moment"}
	errGone        = &Problem{Gone, "This was deleted on another device, so this edit wasn't saved"}
	errGoneAlready = &Problem{Gone, "This was already deleted on another device"}
)

// reach sends one request to the hub: every request of this package goes through here. A hub that does not answer (no such
// host, nothing listening, no answer in time, or a proxy in front of it saying so with 502, 503 or 504) is told to the person
// in plain words; what went wrong exactly is for whoever runs the server, in its log.
func (c *Client) reach(hc *http.Client, req *http.Request) (*http.Response, error) {
	resp, err := hc.Do(req)
	if err != nil {
		slog.Warn("the hub can't be reached", "err", err)
		return nil, errAway
	}
	if st := resp.StatusCode; st == 502 || st == 503 || st == 504 {
		resp.Body.Close()
		slog.Warn("the hub can't be reached", "request", req.Method+" "+req.URL.Path, "status", st)
		return nil, errAway
	}
	return resp, nil
}
