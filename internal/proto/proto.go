// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package proto is the phone protocol: one TCP connection carrying length-prefixed CBOR frames.
//
// Frame = 4-byte big-endian length N, then N bytes of CBOR. Every frame is a CBOR map whose "t" key names its type.
package proto

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/fxamacker/cbor/v2"
)

const (
	Version  = 1
	MaxFrame = 8 << 20
)

// Frame types.
const (
	TChallenge   = "challenge" // S->C  first frame
	TPair        = "pair"      // C->S  pairing code -> new device key
	THello       = "hello"     // C->S  device id + HMAC(key, nonce)
	TWelcome     = "welcome"   // S->C
	TError       = "error"     // S->C
	TOpen        = "open"      // C->S
	TNavigate    = "navigate"  // C->S
	TInput       = "input"     // C->S
	TPage        = "page"      // S->C  page geometry (new page or resized)
	TTile        = "tile"      // S->C
	TLayers      = "layers"    // S->C  full list of fixed/sticky layers
	TRegions     = "regions"   // S->C  full list of tap regions
	TDone        = "done"      // S->C  end of one update
	TPing        = "ping"
	TPong        = "pong"
	TBeat        = "beat"        // both  a device that stays connected asks for a frame at intervals and answers each (Beat)
	TFocus       = "focus"       // S->C  what has keyboard focus after an update
	TDialog      = "dialog"      // S->C  a JavaScript alert/confirm/prompt/beforeunload is waiting
	TDialogReply = "dialogreply" // C->S
	TDownload    = "download"    // S->C  a download was refused
	TSettings    = "settings"    // C->S  per-device byte budget: JPEG quality, grayscale
	TDevices     = "devices"     // C->S  list devices (from a device that can manage Cloud Companion)
	TDeviceList  = "devicelist"  // S->C
	TRevoke      = "revoke"      // C->S  sign a device out (likewise)
	TAccess      = "access"      // S->C  what this device may do changed (Access)
	TSessions    = "sessions"    // C->S  the connected devices and their tabs
	TSessionList = "sessionlist" // S->C
	TRemote      = "remote"      // C->S  close a tab on / open a tab on / send a page to another connected device
	TSent        = "sent"        // S->C  a page another device sent here
	TTab         = "tab"         // C->S  new | close | switch | list a view
	THub         = "hub"         // C->S  contacts / calendar request (the personal hub)
	THubRes      = "hubres"      // S->C  its answer
	TSMS         = "sms"         // C->S  a phone's SMS service: upload messages, report on outbound ones (the device is the authenticated connection)
	TSMSRes      = "smsres"      // S->C  its answer: how many were new, the phone's pending outbound queue
	TTabs        = "tabs"        // S->C  the views of this connection
	TZoom        = "zoom"        // C->S  re-render the view at a scale (percent; needs the "zoom" feature)
	TViewport    = "viewport"    // C->S  the size of the window the page is shown in (css px; needs the "viewport" feature): the page is laid out at that size
)

type Header struct {
	T string `cbor:"t"`
}

// Beat keeps an idle connection alive at a pace its device chooses (docs/nodes.md). The device sends Every, in seconds, and
// from then on the server sends an empty beat that often; the device answers each with Ack. Every 0 stops them.
type Beat struct {
	T     string `cbor:"t"`
	Every int    `cbor:"every,omitempty"`
	Ack   bool   `cbor:"ack,omitempty"`
}

type Challenge struct {
	T     string `cbor:"t"`
	Proto int    `cbor:"proto"`
	Nonce []byte `cbor:"nonce"`
}

type Pair struct {
	T    string `cbor:"t"`
	Code string `cbor:"code"`
	Name string `cbor:"name"`
}

type Hello struct {
	T   string `cbor:"t"`
	Dev string `cbor:"dev"`
	Mac []byte `cbor:"mac"` // HMAC-SHA256(key, nonce || "phecloud-v1")
}

type Welcome struct {
	T      string `cbor:"t"`
	Dev    string `cbor:"dev"`
	Key    []byte `cbor:"key,omitempty"` // only in reply to pair
	Server string `cbor:"server"`
	// what this device may do (package access): whether it can manage Cloud Companion, and the level of each kind ("read",
	// "change" or "on"); a kind that is off isn't there. An Access frame follows when it changes.
	Manage   bool              `cbor:"manage,omitempty"`
	Access   map[string]string `cbor:"access,omitempty"`
	Admin    bool              `cbor:"admin,omitempty"`    // deprecated: the same as manage, for apps that don't know it
	Features []string          `cbor:"features,omitempty"` // optional capabilities of this server (none yet; "zoom" = renders at a requested scale)
}

// Access tells a device what it may do now, after its list was changed (or its owner changed what it may manage). It replaces
// what Welcome said.
type Access struct {
	T      string            `cbor:"t"`
	Manage bool              `cbor:"manage,omitempty"`
	Access map[string]string `cbor:"access"`
}

// ErrAccess is the code of a refusal: the device's access list doesn't allow what it asked for. The message says what is missing
// and where to change it. Every answer that can carry an error has it as its code.
const ErrAccess = "access"

type Error struct {
	T    string `cbor:"t"`
	Msg  string `cbor:"msg"`
	Code string `cbor:"code,omitempty"`
}

type Open struct {
	T      string  `cbor:"t"`
	V      int     `cbor:"v,omitempty"` // view (tab) id; 0 = view 1
	URL    string  `cbor:"url"`
	Width  int     `cbor:"width"`
	Height int     `cbor:"height,omitempty"` // 0 = 640
	DPR    float64 `cbor:"dpr"`
	Site   string  `cbor:"site,omitempty"` // "desktop" or "mobile": which site the page asks for; "" = by the window's width
	Zoom   int     `cbor:"zoom,omitempty"` // the scale the page is drawn at from its first picture (percent, as in Zoom; the "openzoom" feature); 0 = the view's own
}

// Navigate: URL, or Action = back | forward | reload.
type Navigate struct {
	T      string `cbor:"t"`
	V      int    `cbor:"v,omitempty"` // view (tab) id; 0 = view 1
	URL    string `cbor:"url,omitempty"`
	Action string `cbor:"action,omitempty"`
}

// Input: Kind = tap | scroll | text.
//
//	tap:    Layer (0 = page), X,Y in that layer's coordinates, SY = the client's current scroll position (page layer)
//	scroll: Y = new scroll position
//	text:   ID = region id, Text, Submit = press Enter afterwards
type Input struct {
	T       string `cbor:"t"`
	V       int    `cbor:"v,omitempty"` // view (tab) id; 0 = view 1
	Kind    string `cbor:"kind"`
	Layer   int    `cbor:"layer,omitempty"`
	X       int    `cbor:"x,omitempty"`
	Y       int    `cbor:"y,omitempty"`
	SY      int    `cbor:"sy,omitempty"`
	ID      int    `cbor:"id,omitempty"`
	Text    string `cbor:"text,omitempty"`
	Submit  bool   `cbor:"submit,omitempty"`
	Replace bool   `cbor:"replace,omitempty"` // text: select the field's content first
	Index   int    `cbor:"index,omitempty"`   // select: option index
}

type Page struct {
	T     string `cbor:"t"`
	V     int    `cbor:"v,omitempty"` // view (tab) id; 0 = view 1
	PID   int    `cbor:"pid"`
	Seq   int    `cbor:"seq"`
	URL   string `cbor:"url"`
	Title string `cbor:"title"`
	W     int    `cbor:"w"`
	H     int    `cbor:"h"`
	TileW int    `cbor:"tw"`
	TileH int    `cbor:"th"`
	Trunc bool   `cbor:"trunc,omitempty"` // the page was cut at the height cap
	Zoom  int    `cbor:"zoom,omitempty"`  // render scale in percent (0 = 100); tiles, regions and layers are in device pixels at this scale
	Reset bool   `cbor:"reset,omitempty"` // same page re-rendered at another scale: drop all cached tiles
	Back  bool   `cbor:"back,omitempty"`  // history: can go back
	Fwd   bool   `cbor:"fwd,omitempty"`   // history: can go forward
}

type Tile struct {
	T     string `cbor:"t"`
	V     int    `cbor:"v,omitempty"` // view (tab) id; 0 = view 1
	PID   int    `cbor:"pid"`
	Layer int    `cbor:"layer"`
	X     int    `cbor:"x"`
	Y     int    `cbor:"y"`
	W     int    `cbor:"w"`
	H     int    `cbor:"h"`
	Fmt   string `cbor:"fmt"` // png | jpeg
	Hash  uint64 `cbor:"hash"`
	Data  []byte `cbor:"data"`
}

// Layer. Kind fixed: X,Y = viewport position. Kind sticky: X,Y = natural document position at scroll 0,
// Top/Bottom = the CSS offset the element sticks at (px).
type Layer struct {
	T      string `cbor:"t,omitempty"`
	ID     int    `cbor:"id"`
	Kind   string `cbor:"kind"`
	X      int    `cbor:"x"`
	Y      int    `cbor:"y"`
	W      int    `cbor:"w"`
	H      int    `cbor:"h"`
	Z      int    `cbor:"z"`
	Top    *int   `cbor:"top,omitempty"`
	Bottom *int   `cbor:"bottom,omitempty"`
	// kind scroll (an inner overflow:auto box): X,Y,W,H = the visible box in document coordinates; CW,CH = the content
	// size (the layer tiles cover CW x CH); SX,SY = the initial scroll offset.
	CW int `cbor:"cw,omitempty"`
	CH int `cbor:"ch,omitempty"`
	SX int `cbor:"sx,omitempty"`
	SY int `cbor:"sy,omitempty"`
}

type Layers struct {
	T    string  `cbor:"t"`
	V    int     `cbor:"v,omitempty"` // view (tab) id; 0 = view 1
	PID  int     `cbor:"pid"`
	Seq  int     `cbor:"seq"`
	List []Layer `cbor:"list"`
}

// Region: a tap target. Layer 0 = page (document coordinates); else relative to that layer's top-left.
type Region struct {
	ID          int    `cbor:"id"`
	Layer       int    `cbor:"layer"`
	X           int    `cbor:"x"`
	Y           int    `cbor:"y"`
	W           int    `cbor:"w"`
	H           int    `cbor:"h"`
	Kind        string `cbor:"kind"` // link | button | input | select | textarea
	Href        string `cbor:"href,omitempty"`
	Type        string `cbor:"type,omitempty"`
	Name        string `cbor:"name,omitempty"`
	Placeholder string `cbor:"ph,omitempty"`
	Value       string `cbor:"value,omitempty"`
	Label       string `cbor:"label,omitempty"`
	Opts        []Opt  `cbor:"opts,omitempty"` // select: the options
}

type Regions struct {
	T    string   `cbor:"t"`
	V    int      `cbor:"v,omitempty"` // view (tab) id; 0 = view 1
	PID  int      `cbor:"pid"`
	Seq  int      `cbor:"seq"`
	List []Region `cbor:"list"`
}

type Done struct {
	T     string `cbor:"t"`
	V     int    `cbor:"v,omitempty"` // view (tab) id; 0 = view 1
	PID   int    `cbor:"pid"`
	Seq   int    `cbor:"seq"`
	Ms    int    `cbor:"ms"` // server render time
	Tiles int    `cbor:"tiles"`
	Bytes int    `cbor:"bytes"`          // tile payload bytes in this update
	More  bool   `cbor:"more,omitempty"` // progressive load: another `done` follows (the first one marks the first screenful)
}

// Write encodes v and writes one frame.
func Write(w io.Writer, v any) (int, error) {
	b, err := cbor.Marshal(v)
	if err != nil {
		return 0, err
	}
	if len(b) > MaxFrame {
		return 0, fmt.Errorf("frame too large: %d", len(b))
	}
	buf := make([]byte, 4+len(b))
	binary.BigEndian.PutUint32(buf, uint32(len(b)))
	copy(buf[4:], b)
	return w.Write(buf)
}

// Read reads one frame and returns its type and raw CBOR payload.
func Read(r io.Reader) (string, []byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return "", nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n == 0 || n > MaxFrame {
		return "", nil, errors.New("bad frame length")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", nil, err
	}
	var h Header
	if err := cbor.Unmarshal(b, &h); err != nil {
		return "", nil, err
	}
	return h.T, b, nil
}

// Decode decodes a raw payload into v.
func Decode(raw []byte, v any) error { return cbor.Unmarshal(raw, v) }

// Opt is one <select> option.
type Opt struct {
	Label string `cbor:"l"`
	Sel   bool   `cbor:"s,omitempty"`
}

// Focus is sent after every update. Kind: none | text | textarea | select (a focused <select>); Type is the HTML input
// type (text, search, email, url, tel, number, password, ...). Value is empty for password fields.
type Focus struct {
	T         string `cbor:"t"`
	V         int    `cbor:"v,omitempty"` // view (tab) id; 0 = view 1
	PID       int    `cbor:"pid"`
	Seq       int    `cbor:"seq"`
	ID        int    `cbor:"id,omitempty"`
	Kind      string `cbor:"kind"`
	Type      string `cbor:"type,omitempty"`
	Value     string `cbor:"value,omitempty"`
	Start     int    `cbor:"start"`
	End       int    `cbor:"end"`
	InputMode string `cbor:"im,omitempty"`
	Enter     string `cbor:"enter,omitempty"` // enterkeyhint
}

// Dialog: Kind = alert | confirm | prompt | beforeunload. The page stays blocked until the phone sends DialogReply
// (or 60 s pass, then it is dismissed).
type Dialog struct {
	T       string `cbor:"t"`
	V       int    `cbor:"v,omitempty"` // view (tab) id; 0 = view 1
	ID      int    `cbor:"id"`
	Kind    string `cbor:"kind"`
	Message string `cbor:"msg"`
	Default string `cbor:"def,omitempty"`
	URL     string `cbor:"url,omitempty"`
}

type DialogReply struct {
	T    string `cbor:"t"`
	ID   int    `cbor:"id"`
	OK   bool   `cbor:"ok"`
	Text string `cbor:"text,omitempty"`
	Pass string `cbor:"pass,omitempty"` // auth dialogs: Text = user name, Pass = password
}

// Download is informational: v1 never downloads in the cloud.
type Download struct {
	T       string `cbor:"t"`
	V       int    `cbor:"v,omitempty"` // view (tab) id; 0 = view 1
	URL     string `cbor:"url"`
	Name    string `cbor:"name"`
	Refused bool   `cbor:"refused"`
}

// Settings is the per-device byte budget (stored by the server per device and applied to every later tile).
// Quality 0 = default (70); Gray = grayscale tiles.
type Settings struct {
	T       string `cbor:"t"`
	Quality int    `cbor:"q,omitempty"`
	Gray    bool   `cbor:"gray,omitempty"`
}

type DeviceInfo struct {
	ID      string            `cbor:"id"`
	Name    string            `cbor:"name"`
	Created int64             `cbor:"created"`
	Seen    int64             `cbor:"seen"`
	Revoked bool              `cbor:"revoked,omitempty"`
	Manage  bool              `cbor:"manage,omitempty"`
	Access  map[string]string `cbor:"access,omitempty"`
	Admin   bool              `cbor:"admin,omitempty"` // deprecated: the same as manage
}

type DeviceList struct {
	T    string       `cbor:"t"`
	List []DeviceInfo `cbor:"list"`
}

type Revoke struct {
	T  string `cbor:"t"`
	ID string `cbor:"id"`
}

// Marshal encodes one frame without the TCP length prefix (a WebSocket message is one frame).
func Marshal(v any) ([]byte, error) { return cbor.Marshal(v) }

// TypeOf returns the "t" of an encoded frame.
func TypeOf(b []byte) (string, error) {
	var h Header
	err := cbor.Unmarshal(b, &h)
	return h.T, err
}

// MaxTabs is the per-device cap on views (tabs).
const MaxTabs = 3

// ErrRevoked is the error a device gets when it was removed from the server, at sign-in or while connected: the app forgets
// its key and goes back to pairing on it.
const ErrRevoked = "unknown or revoked device"

// ZoomLadder lists the render scales in percent. Each divides 360 exactly (layout width 360/scale css px), so a tile row stays
// 360 device pixels wide.
var ZoomLadder = []int{100, 125, 150, 200, 250, 300}

// SnapZoom returns the ladder entry nearest to pct.
func SnapZoom(pct int) int {
	best := ZoomLadder[0]
	for _, z := range ZoomLadder {
		if abs(z-pct) < abs(best-pct) {
			best = z
		}
	}
	return best
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// Tab: Action = new | close | switch | list; V = the view (new: omitted, the server picks the next free id).
type Tab struct {
	T      string `cbor:"t"`
	Action string `cbor:"action"`
	V      int    `cbor:"v,omitempty"`
}

type TabInfo struct {
	V     int    `cbor:"v"`
	Title string `cbor:"title,omitempty"`
	URL   string `cbor:"url,omitempty"`
}

type Tabs struct {
	T      string    `cbor:"t"`
	Active int       `cbor:"active"`
	List   []TabInfo `cbor:"list"`
}

// Viewport tells the server how large the window showing this view is (device pixels at render scale 100): the page is laid out at that width and
// the screenful is that high, instead of the 360 x 640 of a small phone. Sizes are clamped: 240 to 3840 a side and at most a 4K screen's pixels with
// the "tall" feature, 240..2560 x 240..1600 on a server without it.
type Viewport struct {
	T      string `cbor:"t"`
	V      int    `cbor:"v,omitempty"`
	Width  int    `cbor:"width"`
	Height int    `cbor:"height"`
	Site   string `cbor:"site,omitempty"` // as in Open; a change reloads the page
}

type Zoom struct {
	T   string `cbor:"t"`
	V   int    `cbor:"v,omitempty"`
	Pct int    `cbor:"pct"`
}

// ---- the personal hub: contacts (CardDAV) and calendar (CalDAV) through the server ----

type Labeled struct {
	Type  string `cbor:"type,omitempty"`
	Value string `cbor:"value"`
}

type Contact struct {
	Href   string    `cbor:"href,omitempty"`
	ETag   string    `cbor:"etag,omitempty"`
	Name   string    `cbor:"name"` // display name (FN)
	Given  string    `cbor:"given,omitempty"`
	Family string    `cbor:"family,omitempty"`
	Org    string    `cbor:"org,omitempty"`
	Note   string    `cbor:"note,omitempty"`
	Phones []Labeled `cbor:"phones,omitempty"`
	Emails []Labeled `cbor:"emails,omitempty"`
}

// Event times are ISO 8601 as in the calendar: "2026-10-24" (all day), "2026-10-24T09:00:00" (floating local time) or with a
// trailing Z (UTC).
type Event struct {
	Href     string `cbor:"href,omitempty"`
	ETag     string `cbor:"etag,omitempty"`
	Title    string `cbor:"title"`
	Start    string `cbor:"start"`
	End      string `cbor:"end,omitempty"`
	AllDay   bool   `cbor:"allday,omitempty"`
	Location string `cbor:"location,omitempty"`
	Notes    string `cbor:"notes,omitempty"`
	Recurs   bool   `cbor:"recurs,omitempty"` // has a recurrence rule (shown once; editing keeps the rule)
	TZ       string `cbor:"tz,omitempty"`     // IANA zone: on write the local times are in this zone (TZID); on read set when the event had one (start/end are then UTC)
}

// Hub: Op = contacts.list | contacts.save | contacts.delete | events.list | events.save | events.delete.
// list: From/To (events, ISO dates). save: Contact/Event (Href empty = create). delete: Href + ETag.
type Hub struct {
	T        string            `cbor:"t"`
	ID       int               `cbor:"id"`
	Op       string            `cbor:"op"`
	Contact  *Contact          `cbor:"contact,omitempty"`
	Event    *Event            `cbor:"event,omitempty"`
	Href     string            `cbor:"href,omitempty"`
	ETag     string            `cbor:"etag,omitempty"`
	From     string            `cbor:"from,omitempty"`
	To       string            `cbor:"to,omitempty"`
	Name     string            `cbor:"name,omitempty"`   // apppw.add: a label for the device
	Access   map[string]string `cbor:"access,omitempty"` // apppw.add: mail, contacts and calendar, by level
	Days     int               `cbor:"days,omitempty"`   // apppw.add: optional expiry in days
	ID2      string            `cbor:"id2,omitempty"`    // apppw.revoke / mail.read: the object id
	Folder   string            `cbor:"folder,omitempty"` // mail.list: folder id
	Pos      int               `cbor:"pos,omitempty"`    // mail.list: offset
	Search   string            `cbor:"search,omitempty"` // mail.list: only the folder's messages with these words
	Flag     string            `cbor:"flag,omitempty"`   // mail.mark: read | unread
	Role     string            `cbor:"role,omitempty"`   // mail.move: inbox | archive | junk | trash
	Rcpt     string            `cbor:"rcpt,omitempty"`   // mail.send: recipients, comma separated
	Subject  string            `cbor:"subject,omitempty"`
	Body     string            `cbor:"body,omitempty"`
	HTMLBody string            `cbor:"htmlbody,omitempty"` // mail.send: an HTML alternative (used by tests to deliver an HTML message locally)
	Account  string            `cbor:"acct,omitempty"`     // mail.send: send through this connected mail account (its own SMTP server, copy in its Sent)
	ReplyTo  string            `cbor:"replyto,omitempty"`  // mail.send: the Message-ID being answered
	Pics     bool              `cbor:"pics,omitempty"`     // mail.read: with the message's pictures in its formatted view (internal/mailpics), this once
	Files    []string          `cbor:"files,omitempty"`    // mail.send: files to attach, by the ids POST /phe/mail/upload gave
	FwdID    string            `cbor:"fwdid,omitempty"`    // mail.send: attach files of this message (a forward),
	FwdParts []string          `cbor:"fwdparts,omitempty"` // these of its MailBody.Files, by id
}

// MailAccount is a connected account that can send (shown in the composer's "From").
type MailAccount struct {
	ID   string `cbor:"id"`
	Name string `cbor:"name"`
	From string `cbor:"from"`
}

type HubRes struct {
	Accounts []MailAccount `cbor:"accounts,omitempty"`
	T        string        `cbor:"t"`
	ID       int           `cbor:"id"`
	OK       bool          `cbor:"ok"`
	Err      string        `cbor:"err,omitempty"`
	Code     string        `cbor:"code,omitempty"` // with Err, its kind for an app to act on: "conflict", "gone" or "away" (davhub.Problem), or ErrAccess
	Contacts []Contact     `cbor:"contacts,omitempty"`
	Events   []Event       `cbor:"events,omitempty"`
	Contact  *Contact      `cbor:"contact,omitempty"`
	Event    *Event        `cbor:"event,omitempty"`
	AppPws   []AppPw       `cbor:"apppws,omitempty"`
	Secret   string        `cbor:"secret,omitempty"` // apppw.add: shown once
	Owner    string        `cbor:"owner,omitempty"`
	Domain   string        `cbor:"domain,omitempty"`
	Folders  []MailFolder  `cbor:"folders,omitempty"`
	Mails    []MailItem    `cbor:"mails,omitempty"`
	Total    int           `cbor:"total,omitempty"`
	Mail     *MailBody     `cbor:"mail,omitempty"`
}

// ---- hub: app passwords (for devices that can manage) and mail ----

type AppPw struct {
	ID      string            `cbor:"id"`
	Name    string            `cbor:"name"`
	Created string            `cbor:"created,omitempty"`
	Expires string            `cbor:"expires,omitempty"`
	Access  map[string]string `cbor:"access,omitempty"` // mail, contacts and calendar, by level; one that is off isn't there
}

type MailFolder struct {
	ID     string `cbor:"id"`
	Name   string `cbor:"name"`
	Role   string `cbor:"role,omitempty"` // inbox | sent | drafts | trash | junk | archive
	Total  int    `cbor:"total"`
	Unread int    `cbor:"unread"`
	Parent string `cbor:"parent,omitempty"`
}

type MailItem struct {
	ID       string `cbor:"id"`
	Subject  string `cbor:"subject"`
	From     string `cbor:"from"`
	FromAddr string `cbor:"fromaddr,omitempty"`
	Date     string `cbor:"date"` // RFC 3339
	Preview  string `cbor:"preview,omitempty"`
	Unread   bool   `cbor:"unread,omitempty"`
	Attach   bool   `cbor:"attach,omitempty"`
}

type MailBody struct {
	MailItem
	To      []string `cbor:"to,omitempty"`
	Cc      []string `cbor:"cc,omitempty"`
	Text    string   `cbor:"text"`
	HTML    bool     `cbor:"html,omitempty"`    // the text was made from an HTML body
	Safe    string   `cbor:"safe,omitempty"`    // the HTML body, sanitised (no images, scripts, styles, forms or remote loads), when the message has one
	MsgID   string   `cbor:"msgid,omitempty"`   // Message-ID, for replies
	Folders []string `cbor:"folders,omitempty"` // roles of the folders it is in
	// the files attached to it (not the pictures its formatted view shows itself); a file is had from GET /phe/mail/file
	Files []MailFile `cbor:"files,omitempty"`
	// how many pictures its formatted view asks for; they are in Safe only when mail.read asked (Hub.Pics): then PicsIn says so,
	// and PicsLeft how many could not be had under the rules
	Pics     int  `cbor:"pics,omitempty"`
	PicsIn   bool `cbor:"picsin,omitempty"`
	PicsLeft int  `cbor:"picsleft,omitempty"`
}

// MailFile is a file attached to a message. Name is made safe by the server (davhub.SafeName); what kind of file it is goes by
// that name alone, never by what the sender called its type.
type MailFile struct {
	ID   string `cbor:"id" json:"id"`
	Name string `cbor:"name" json:"name"`
	Size int64  `cbor:"size" json:"size"`
}

// ---- mail actions, other devices' tabs ----

// MailSendFields are carried in Hub: Rcpt (comma separated), Subject, Body, InReplyTo (a Message-ID, for replies).
// Hub.Flag = read | unread (mail.mark); Hub.Role = the folder role to move to (mail.move): inbox | archive | junk | trash.

// Sessions: the connected devices and their cloud-browser tabs. Any paired device may ask.
type Sessions struct {
	T string `cbor:"t"`
}

type SessionInfo struct {
	SID  int       `cbor:"sid"`
	Dev  string    `cbor:"dev"`
	Name string    `cbor:"name"`
	Self bool      `cbor:"self,omitempty"`
	Tabs []TabInfo `cbor:"tabs,omitempty"`
}

type SessionList struct {
	T    string        `cbor:"t"`
	List []SessionInfo `cbor:"list"`
}

// Remote: act on another connected device's tabs. Action = close (V = the view) | open (URL: a new tab on that device) |
// send (URL, Title: offer the page to that device, which asks its user where to open it).
type Remote struct {
	T      string `cbor:"t"`
	SID    int    `cbor:"sid"`
	Action string `cbor:"action"`
	V      int    `cbor:"view,omitempty"`
	URL    string `cbor:"url,omitempty"`
	Title  string `cbor:"title,omitempty"`
}

// Sent: a page another of the owner's devices sent to this one.
type Sent struct {
	T     string `cbor:"t"`
	URL   string `cbor:"url"`
	Title string `cbor:"title,omitempty"`
	From  string `cbor:"from"`
}

// SMSMsg is one message a phone uploads. ID is the PHONE's own message id (the Symbian message server's TMsvId): uploading it again changes nothing.
type SMSMsg struct {
	ID     string `cbor:"id"`
	Number string `cbor:"number"`
	Dir    string `cbor:"dir"` // in | out
	Body   string `cbor:"body"`
	TS     int64  `cbor:"ts"`
	Status string `cbor:"status,omitempty"`
	Unread bool   `cbor:"unread,omitempty"` // received and not read on the phone yet
}

// SMSAck reports on a queued outbound message the phone was asked to send (OutID = the hub's id from SMSPending).
type SMSAck struct {
	OutID  int64  `cbor:"out_id"`
	ID     string `cbor:"id,omitempty"`
	Status string `cbor:"status"` // sent | delivered | failed
	Error  string `cbor:"error,omitempty"`
}

type SMSSync struct {
	T        string   `cbor:"t"`
	ID       int      `cbor:"id"`
	Messages []SMSMsg `cbor:"messages,omitempty"`
	Acks     []SMSAck `cbor:"acks,omitempty"`
	Read     []string `cbor:"read,omitempty"` // the phone's ids of received messages read there since the last sync
}

type SMSPending struct {
	OutID  int64  `cbor:"out_id"`
	Number string `cbor:"number"`
	Body   string `cbor:"body"`
}

type SMSSyncRes struct {
	T        string       `cbor:"t"`
	ID       int          `cbor:"id"`
	Accepted int          `cbor:"accepted"`
	Pending  []SMSPending `cbor:"pending,omitempty"`
	Err      string       `cbor:"err,omitempty"`
	Code     string       `cbor:"code,omitempty"`
}

// Nodes and events (2026-11-25, the Etesian phone): a device is a client that syncs data AND a node others may use. After
// hello it announces what it allows: Caps are commands other devices may run on it (e.g. "sms.send", "media.play"), Sync the
// data topics it wants pushed as events ("sms", "chat", "contacts", ...). The device's own settings decide both; the server
// only routes what was announced, and the device still refuses anything it did not allow.
const (
	TNode     = "node"     // C->S  announce caps and sync topics (again whenever the user changes them)
	TNodes    = "nodes"    // C->S  the devices and what each allows
	TNodeList = "nodelist" // S->C
	TEvent    = "event"    // S->C  something changed in a topic the device syncs
	TCmd      = "cmd"      // C->S run a command on another device (To); S->C the command for this device (From)
	TCmdRes   = "cmdres"   // C->S the result of a command run here; S->C the result of one this device asked for
)

type Node struct {
	T    string            `cbor:"t"`
	Caps []string          `cbor:"caps"`
	Sync []string          `cbor:"sync"`
	Info map[string]string `cbor:"info,omitempty"` // model, os, battery...: shown to other devices
}

type NodeInfo struct {
	Dev    string            `cbor:"dev"`
	Name   string            `cbor:"name"`
	Online bool              `cbor:"online"`
	Self   bool              `cbor:"self,omitempty"`
	Caps   []string          `cbor:"caps"`
	Sync   []string          `cbor:"sync"`
	Info   map[string]string `cbor:"info,omitempty"`
	Seen   int64             `cbor:"seen,omitempty"`
}

type NodeList struct {
	T    string     `cbor:"t"`
	List []NodeInfo `cbor:"list"`
}

// Push (frame "event"): Topic is the sync topic ("sms"), Kind what happened ("pending", "new", "read"...), Data its details.
type Push struct {
	T     string         `cbor:"t"`
	Topic string         `cbor:"topic"`
	Kind  string         `cbor:"kind"`
	Data  map[string]any `cbor:"data,omitempty"`
}

// Cmd: sent by a device with ID (its own, to match the result) and To; delivered with the server's ID and From.
type Cmd struct {
	T        string         `cbor:"t"`
	ID       int            `cbor:"id"`
	To       string         `cbor:"to,omitempty"`
	From     string         `cbor:"from,omitempty"`
	FromName string         `cbor:"from_name,omitempty"`
	Cap      string         `cbor:"cap"`
	Args     map[string]any `cbor:"args,omitempty"`
}

type CmdRes struct {
	T    string         `cbor:"t"`
	ID   int            `cbor:"id"`
	OK   bool           `cbor:"ok"`
	Err  string         `cbor:"err,omitempty"`
	Code string         `cbor:"code,omitempty"`
	Data map[string]any `cbor:"data,omitempty"`
}

// SMS history (2026-11-25): a phone that syncs SMS pages through every stored message, to restore them (a new phone).
const (
	TSMSHistory    = "smshistory"    // C->S  {id, after, limit}
	TSMSHistoryRes = "smshistoryres" // S->C  {id, messages, next (0 at the end)}
)

type SMSHistory struct {
	T     string `cbor:"t"`
	ID    int    `cbor:"id"`
	After int64  `cbor:"after"`
	Limit int    `cbor:"limit"`
}

type SMSStored struct {
	Seq    int64  `cbor:"seq"` // the server's id: page with it
	Dev    string `cbor:"dev"` // the phone that has it
	ID     string `cbor:"id"`  // that phone's own id for it
	Number string `cbor:"number"`
	Key    string `cbor:"key"` // the conversation, as /sms/read and /sms/thread name it
	Dir    string `cbor:"dir"`
	Body   string `cbor:"body"`
	TS     int64  `cbor:"ts"`
	Status string `cbor:"status"`
	Unread bool   `cbor:"unread,omitempty"`
}

type SMSHistoryRes struct {
	T        string      `cbor:"t"`
	ID       int         `cbor:"id"`
	Messages []SMSStored `cbor:"messages"`
	Next     int64       `cbor:"next"`
	Last     int64       `cbor:"last"` // the newest stored message's seq, whatever was asked for
	Err      string      `cbor:"err,omitempty"`
	Code     string      `cbor:"code,omitempty"`
}

// Chat history (2026-11-26): a device that syncs "chat" reads and writes the conversations of every chat connection
// (Matrix, XMPP, Signal, Telegram, IRC, Nextcloud Talk, SIP services) as one list; events chat/new and chat/read follow.
const (
	TChat    = "chat"    // C->S  {id, op: list | thread | send | read | conns, conn, peer, body, after, before, limit}
	TChatRes = "chatres" // S->C  {id, convs | messages | conns, err}
)

type Chat struct {
	T     string `cbor:"t"`
	ID    int    `cbor:"id"`
	Op    string `cbor:"op"`
	Conn  string `cbor:"conn,omitempty"`
	Peer  string `cbor:"peer,omitempty"`
	Body  string `cbor:"body,omitempty"`
	After int64  `cbor:"after,omitempty"`
	// thread, backwards: the newest [Limit] messages with a seq below this one (below none, so the newest of all, when
	// it is negative). A conversation is opened at its end with it, and read further back.
	Before int64 `cbor:"before,omitempty"`
	Limit  int   `cbor:"limit,omitempty"`
}

// ChatConn is a chat connection a device can start a conversation on.
type ChatConn struct {
	Conn  string `cbor:"conn"`
	Label string `cbor:"label"`
}

type ChatConv struct {
	Conn     string `cbor:"conn"`
	Label    string `cbor:"label"`   // the connection, as the web app names it ("Signal", "Matrix: work")
	Peer     string `cbor:"peer"`    // the conversation on that connection
	Name     string `cbor:"name"`    // who, as the network names them ("" = the peer)
	Address  string `cbor:"address"` // how a device writes to them through the rules
	Last     string `cbor:"last"`
	LastDir  string `cbor:"last_dir"`
	TS       int64  `cbor:"ts"`
	Seq      int64  `cbor:"seq"` // the newest message's id
	Unread   int    `cbor:"unread"`
	ReadOnly bool   `cbor:"ro,omitempty"` // its account is set to read only: nothing can be sent
}

type ChatMsg struct {
	Seq    int64  `cbor:"seq"`
	Dir    string `cbor:"dir"`
	Body   string `cbor:"body"`
	TS     int64  `cbor:"ts"`
	Name   string `cbor:"name,omitempty"`
	Unread bool   `cbor:"unread,omitempty"`
}

type ChatRes struct {
	T        string     `cbor:"t"`
	ID       int        `cbor:"id"`
	Convs    []ChatConv `cbor:"convs,omitempty"`
	Messages []ChatMsg  `cbor:"messages,omitempty"`
	Conns    []ChatConn `cbor:"conns,omitempty"`
	Peer     string     `cbor:"peer,omitempty"` // send: the conversation the message was filed under
	Err      string     `cbor:"err,omitempty"`
	Code     string     `cbor:"code,omitempty"`
}

// Push for other apps (UnifiedPush): the phone's app hands the messages of other apps' servers to those apps. A registration
// is an address of its own at this server (POST /push/<reg>, Web Push, RFC 8030); what is sent there reaches the phone over
// this connection, as it came. The server does not read it: the sender encrypted it for the app (RFC 8291).
const (
	TAppPush    = "apppush"    // C->S  {id, op: add | remove | list | min, reg, vapid, min}
	TAppPushRes = "apppushres" // S->C  {id, reg | regs, err}
	TAppPushMsg = "apppushmsg" // S->C  {mid, reg, body}: a message for a registration, sent again until it is acknowledged
	TAppPushAck = "apppushack" // C->S  {mids}: handed to their apps; the server forgets them
)

type AppPush struct {
	T     string `cbor:"t"`
	ID    int    `cbor:"id"`
	Op    string `cbor:"op"`
	Reg   string `cbor:"reg,omitempty"`
	Vapid string `cbor:"vapid,omitempty"` // add: the key the app's server signs with (RFC 8292); others are refused then
	Min   string `cbor:"min,omitempty"`   // min: very-low | low | normal | high, the least urgent message wanted now
}

type AppPushRes struct {
	T    string   `cbor:"t"`
	ID   int      `cbor:"id"`
	Reg  string   `cbor:"reg,omitempty"`
	Regs []string `cbor:"regs"`
	Err  string   `cbor:"err,omitempty"`
}

type AppPushMsg struct {
	T    string `cbor:"t"`
	MID  int64  `cbor:"mid"`
	Reg  string `cbor:"reg"`
	Body []byte `cbor:"body"`
}

type AppPushAck struct {
	T    string  `cbor:"t"`
	MIDs []int64 `cbor:"mids"`
}
