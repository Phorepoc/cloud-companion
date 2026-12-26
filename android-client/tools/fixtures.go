// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

//go:build ignore

// Writes the frames the Android app's unit tests read (android-client/app/src/test/resources/frames.txt), encoded by the
// server's own protocol definitions (internal/proto), one "name hex" per line. From the repository root:
//
//	go run android-client/tools/fixtures.go > android-client/app/src/test/resources/frames.txt
package main

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/png"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/proto"
)

func out(name string, v any) {
	b, err := proto.Marshal(v)
	if err != nil {
		panic(err)
	}
	fmt.Println(name, hex.EncodeToString(b))
}

// tile is a w x h picture of one colour, as the server cuts a page into.
func tile(w, h int, c color.RGBA) []byte {
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(im.Pix); i += 4 {
		im.Pix[i], im.Pix[i+1], im.Pix[i+2], im.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func main() {
	nonce := []byte("0123456789abcdef")
	key := bytes.Repeat([]byte{0x42}, 32)
	top := 0
	all, some := access.Everything().Map(), access.Ordinary().Map()

	// ---- from the server ----
	out("challenge", proto.Challenge{T: proto.TChallenge, Proto: proto.Version, Nonce: nonce})
	out("welcome-pair", proto.Welcome{T: proto.TWelcome, Dev: "dev-fake-1", Key: key, Server: "phecloud", Manage: true, Admin: true, Access: all, Features: []string{"zoom", "tabs", "viewport", "access"}})
	out("welcome", proto.Welcome{T: proto.TWelcome, Dev: "dev-fake-1", Server: "phecloud", Manage: true, Admin: true, Access: all, Features: []string{"zoom", "tabs", "viewport", "access"}})
	out("welcome-plain", proto.Welcome{T: proto.TWelcome, Dev: "dev-fake-1", Server: "phecloud", Access: some, Features: []string{"zoom", "tabs", "viewport", "access"}})
	// a server from before the lists: it says who is an admin, and nothing else
	out("welcome-before-admin", proto.Welcome{T: proto.TWelcome, Dev: "dev-fake-1", Server: "phecloud", Admin: true, Features: []string{"zoom", "tabs"}})
	out("welcome-before", proto.Welcome{T: proto.TWelcome, Dev: "dev-fake-1", Server: "phecloud", Features: []string{"zoom", "tabs"}})
	out("open-scaled", proto.Open{T: proto.TOpen, V: 1, URL: "https://example.org/", Width: 1080, Height: 2100, DPR: 1, Site: "mobile", Zoom: 250})
	out("error-revoked", proto.Error{T: proto.TError, Msg: proto.ErrRevoked})
	out("error-code", proto.Error{T: proto.TError, Msg: "unknown or expired pairing code"})
	// what a device may do, changed while it is connected: some of it, and nothing at all
	out("access", proto.Access{T: proto.TAccess, Access: map[string]string{"sms": "read", "mail": "read", "photos": "on"}})
	out("access-none", proto.Access{T: proto.TAccess, Access: map[string]string{}})
	out("error-access", proto.Error{T: proto.TError, Msg: (access.List{}).CheckManage().Error(), Code: access.Code})
	out("nodelist", proto.NodeList{T: proto.TNodeList, List: []proto.NodeInfo{
		{Dev: "dev-fake-1", Name: "Test phone", Online: true, Self: true, Caps: []string{"media.play"}, Sync: []string{"sms"}},
		{Dev: "dev-2", Name: "Firefox on laptop", Online: true, Caps: []string{}, Sync: []string{}},
		{Dev: "dev-4", Name: "Tablet", Caps: []string{"media.play"}, Sync: []string{}, Seen: 1700000300},
	}})
	out("hubres-contacts", proto.HubRes{T: proto.THubRes, ID: 1, OK: true, Contacts: []proto.Contact{
		{Href: "/dav/card/owner/default/a.vcf", ETag: "\"1\"", Name: "Ada Lovelace", Given: "Ada", Family: "Lovelace", Org: "Analytical Engines",
			Note: "Wrote the first programme.", Phones: []proto.Labeled{{Type: "cell", Value: "+44 20 7946 0001"}, {Type: "work", Value: "+44 20 7946 0002"}},
			Emails: []proto.Labeled{{Type: "home", Value: "ada@example.org"}}},
		{Href: "/dav/card/owner/default/b.vcf", ETag: "\"2\"", Name: "Åsa Öberg", Phones: []proto.Labeled{{Value: "+46 8 555 0100"}}},
		{Href: "/dav/card/owner/default/c.vcf", ETag: "\"3\"", Name: "Charles Babbage", Emails: []proto.Labeled{{Type: "work", Value: "charles@example.org"}}},
	}})
	out("hubres-empty", proto.HubRes{T: proto.THubRes, ID: 1, OK: true})
	out("hubres-events", proto.HubRes{T: proto.THubRes, ID: 1, OK: true, Events: []proto.Event{
		{Href: "/dav/cal/owner/default/1.ics", ETag: "\"e1\"", Title: "Dentist", Start: "2026-03-10T13:00:00Z", End: "2026-03-10T14:00:00Z", Location: "Main Street 12", TZ: "Europe/Athens"},
		{Href: "/dav/cal/owner/default/2.ics", ETag: "\"e2\"", Title: "Trip", Start: "2026-03-12", End: "2026-03-15", AllDay: true, Notes: "Pack light", Recurs: true},
	}})
	out("hubres-event", proto.HubRes{T: proto.THubRes, ID: 1, OK: true, Event: &proto.Event{Href: "/dav/cal/owner/default/3.ics", ETag: "\"e3\"", Title: "Lunch", Start: "2026-05-04T09:00:00Z"}})
	out("hubres-folders", proto.HubRes{T: proto.THubRes, ID: 1, OK: true, Folders: []proto.MailFolder{
		{ID: "f9", Name: "Zebra"}, {ID: "f3", Name: "Sent", Role: "sent", Total: 1}, {ID: "f1", Name: "Inbox", Role: "inbox", Total: 37, Unread: 2},
		{ID: "f6", Name: "Trash", Role: "trash"}, {ID: "f4", Name: "Archive", Role: "archive", Total: 4}, {ID: "f7", Name: "Work / Inbox", Total: 3, Unread: 1},
	}})
	out("hubres-mails", proto.HubRes{T: proto.THubRes, ID: 1, OK: true, Total: 37, Mails: []proto.MailItem{
		{ID: "m1", Subject: "Lunch on Friday?", From: "Ada Lovelace", FromAddr: "ada@hub.lan", Date: "2026-12-23T09:40:00Z", Preview: "Hi, are you free", Unread: true},
		{ID: "m3", Subject: "The report, as promised", From: "Grace Hopper", FromAddr: "grace@hub.lan", Date: "2026-12-22T08:00:00Z", Preview: "The report is attached.", Attach: true},
	}})
	out("hubres-mail", proto.HubRes{T: proto.THubRes, ID: 1, OK: true, Mail: &proto.MailBody{
		MailItem: proto.MailItem{ID: "m2", Subject: "Your books are due next week", From: "City Library", FromAddr: "news@library.example", Date: "2026-12-23T07:00:00Z", Unread: true},
		To:       []string{"Owner"}, Text: "Your books are due next week.\n\nRenew them on the library's site.", HTML: false,
		Safe:  "<h1>Your books are due</h1><p>Two books are due <b>next week</b>. <a href=\"https://library.example/renew\" rel=\"nofollow noreferrer noopener\">Renew them</a> on the library's site.</p>",
		MsgID: "m2@hub.lan",
	}})
	out("hubres-mail-files", proto.HubRes{T: proto.THubRes, ID: 1, OK: true, Mail: &proto.MailBody{
		MailItem: proto.MailItem{ID: "m3", Subject: "The report, as promised", From: "Grace Hopper", FromAddr: "grace@hub.lan", Date: "2026-12-22T08:00:00Z", Attach: true},
		To:       []string{"Owner"}, Text: "The report is attached.", Safe: "<p>The report is attached.</p><img src=\"data:image/png;base64,iVBORw0KGgo=\" alt=\"Chart\">",
		Files: []proto.MailFile{{ID: "2", Name: "report.pdf", Size: 23456}, {ID: "3", Name: "holidaygpj.html", Size: 50}},
		Pics:  3, PicsIn: true, PicsLeft: 2,
	}})
	out("hubres-accounts", proto.HubRes{T: proto.THubRes, ID: 1, OK: true, Accounts: []proto.MailAccount{{ID: "a1", Name: "Work", From: "me@work.example"}}})
	out("devicelist", proto.DeviceList{T: proto.TDeviceList, List: []proto.DeviceInfo{
		{ID: "dev-fake-1", Name: "Test phone", Created: 1700000000, Seen: 1700003600, Manage: true, Admin: true, Access: all},
		{ID: "dev-2", Name: "Firefox on laptop", Created: 1700000100, Seen: 0, Access: some},
		{ID: "dev-3", Name: "", Created: 1700000200, Seen: 1700000300, Revoked: true},
	}})
	out("hubres-nohub", proto.HubRes{T: proto.THubRes, ID: 1, Err: "the hub is not set up on this server"})
	out("event-sms", proto.Push{T: proto.TEvent, Topic: "sms", Kind: "new", Data: map[string]any{"count": 1}})
	out("event-contacts", proto.Push{T: proto.TEvent, Topic: "contacts", Kind: "changed"})
	// music another device sends to this one, and its pause (internal/webui/files.go: POST /phe/music/cast and /control)
	out("event-play", proto.Push{T: proto.TEvent, Topic: "media.play", Kind: "play", Data: map[string]any{"from": "dev-web-1", "name": "Firefox on laptop",
		"paths": []string{"Music/The Tides/Night Boat/01 Harbour.mp3", "Music/Unlisted/Demo take 2.mp3"}, "index": 1}})
	out("event-control", proto.Push{T: proto.TEvent, Topic: "media.play", Kind: "control", Data: map[string]any{"from": "dev-web-1", "op": "pause"}})
	out("page", proto.Page{T: proto.TPage, V: 1, PID: 3, Seq: 1, URL: "https://example.org/", Title: "Example", W: 360, H: 1400, TileW: 256, TileH: 256, Back: true})
	out("page-zoom", proto.Page{T: proto.TPage, V: 1, PID: 3, Seq: 1, URL: "https://example.org/", Title: "Example", W: 900, H: 3500, TileW: 256, TileH: 256, Zoom: 250, Reset: true})
	out("layers", proto.Layers{T: proto.TLayers, V: 1, PID: 3, Seq: 1, List: []proto.Layer{
		{ID: 1, Kind: "fixed", X: 0, Y: 0, W: 360, H: 48, Z: 10},
		{ID: 2, Kind: "sticky", X: 0, Y: 300, W: 360, H: 40, Z: 5, Top: &top},
		{ID: 3, Kind: "scroll", X: 20, Y: 600, W: 200, H: 100, Z: 1, CW: 200, CH: 400, SY: 10},
	}})
	out("tile", proto.Tile{T: proto.TTile, V: 1, PID: 3, Layer: 0, X: 0, Y: 256, W: 4, H: 2, Fmt: "png", Hash: 0xfedcba9876543210, Data: tile(4, 2, color.RGBA{0x10, 0x80, 0xff, 0xff})})
	out("regions", proto.Regions{T: proto.TRegions, V: 1, PID: 3, Seq: 1, List: []proto.Region{
		{ID: 1, Layer: 0, X: 10, Y: 100, W: 120, H: 20, Kind: "link", Href: "https://example.org/two"},
		{ID: 2, Layer: 0, X: 10, Y: 200, W: 300, H: 32, Kind: "input", Type: "text", Name: "q", Placeholder: "Search", Label: "Search"},
		{ID: 3, Layer: 1, X: 300, Y: 8, W: 40, H: 32, Kind: "button", Label: "Menu"},
		{ID: 4, Layer: 0, X: 10, Y: 260, W: 200, H: 32, Kind: "select", Opts: []proto.Opt{{Label: "One"}, {Label: "Two", Sel: true}}},
	}})
	out("focus", proto.Focus{T: proto.TFocus, V: 1, PID: 3, Seq: 2, ID: 2, Kind: "text", Type: "search", Value: "abc", Start: 3, End: 3, InputMode: "search", Enter: "search"})
	out("focus-none", proto.Focus{T: proto.TFocus, V: 1, PID: 3, Seq: 1, Kind: "none"})
	out("done", proto.Done{T: proto.TDone, V: 1, PID: 3, Seq: 1, Ms: 120, Tiles: 1, Bytes: 70})
	out("done-more", proto.Done{T: proto.TDone, V: 1, PID: 3, Seq: 1, Ms: 120, Tiles: 1, Bytes: 70, More: true})
	out("dialog", proto.Dialog{T: proto.TDialog, V: 1, ID: 7, Kind: "confirm", Message: "Leave this page?"})
	out("tabs", proto.Tabs{T: proto.TTabs, Active: 1, List: []proto.TabInfo{{V: 1, Title: "Example", URL: "https://example.org/"}}})

	// ---- from the app: what the server's definitions say each frame is ----
	out("c-pair", proto.Pair{T: proto.TPair, Code: "ABCD-EFGH", Name: "Pixel"})
	out("c-hello", proto.Hello{T: proto.THello, Dev: "dev-fake-1", Mac: []byte{1, 2, 3}})
	out("c-hub", proto.Hub{T: proto.THub, ID: 4, Op: "contacts.list"})
	out("c-node", proto.Node{T: proto.TNode, Caps: []string{}, Sync: []string{"sms", "contacts"}, Info: map[string]string{"os": "Android", "app": "Cloud Companion"}})
	out("c-open", proto.Open{T: proto.TOpen, V: 1, URL: "https://example.org/", Width: 411, Height: 700, DPR: 1})
	out("c-viewport", proto.Viewport{T: proto.TViewport, V: 1, Width: 411, Height: 700})
	out("c-zoom", proto.Zoom{T: proto.TZoom, V: 1, Pct: 250})
	out("c-navigate", proto.Navigate{T: proto.TNavigate, V: 1, URL: "https://example.org/two"})
	out("c-action", proto.Navigate{T: proto.TNavigate, V: 1, Action: "back"})
	out("c-tap", proto.Input{T: proto.TInput, V: 1, Kind: "tap", Layer: 1, X: 310, Y: 20, SY: 120})
	out("c-scroll", proto.Input{T: proto.TInput, V: 1, Kind: "scroll", Y: 640})
	out("c-text", proto.Input{T: proto.TInput, V: 1, Kind: "text", ID: 2, Text: "hello", Replace: true})
	out("c-key", proto.Input{T: proto.TInput, V: 1, Kind: "key", Text: "Enter"})
	out("c-select", proto.Input{T: proto.TInput, V: 1, Kind: "select", ID: 4, Index: 1})
	out("c-dialogreply", proto.DialogReply{T: proto.TDialogReply, ID: 7, OK: true, Text: "yes"})
}
