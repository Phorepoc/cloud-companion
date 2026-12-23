// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Command phecloud-client: a test client. Pairs (once), opens URLs, saves the tiles, prints byte totals and timing.
//
//	phecloud-client -addr host:7400 -code ABCD-EFGH -url https://example.com -url https://en.m.wikipedia.org/wiki/Nokia
package main

import (
	"bufio"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/phorepoc/cloud-companion/internal/proto"
	"github.com/phorepoc/cloud-companion/internal/tlsutil"
)

var summaryFlag = flag.Bool("summary", false, "print one machine-readable SUMMARY line per step (compared with the C client)")

type urls []string

func (u *urls) String() string     { return strings.Join(*u, ",") }
func (u *urls) Set(s string) error { *u = append(*u, s); return nil }

type state struct {
	Dev string `json:"dev"`
	Key []byte `json:"key"`
	FP  string `json:"fp"` // pinned server certificate fingerprint (sha256 hex)
}

type counter struct {
	n  int64
	rd *bufio.Reader
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.rd.Read(p)
	c.n += int64(n)
	return n, err
}

func main() {
	addr := flag.String("addr", "127.0.0.1:7400", "server")
	code := flag.String("code", "", "pairing code (first run)")
	name := flag.String("name", "test-client", "device name")
	stf := flag.String("state", "client-state.json", "saved device key")
	out := flag.String("out", "tiles", "output dir")
	tap := flag.Bool("tap-first-link", false, "after the first page, tap the first link and report the update")
	fp := flag.String("fp", "", "expected server certificate fingerprint at pairing (else trust on first use)")
	scenario := flag.String("scenario", "", "gaps: focus, select, dialog and download steps on the first page; hold: a dialog left open for 40 s")
	quality := flag.Int("q", 0, "byte budget: JPEG quality 1-100 (0 = default)")
	gray := flag.Bool("gray", false, "byte budget: grayscale tiles")
	typ := flag.String("type", "", "after the first page, type this text into the first input")
	flag.BoolVar(&acceptCert, "accept-cert", false, "answer \"continue anyway\" to a refused certificate")
	width := flag.Int("width", 360, "the window's width")
	height := flag.Int("height", 0, "the window's height (0 = the server's own for a phone)")
	zoom := flag.Int("zoom", 0, "the scale pages are opened at, in percent (0 = none asked for)")
	flag.StringVar(&probes, "probe", "", "page points \"x,y x,y ...\": the colour the page's tiles have there is in the summary (px=)")
	var us urls
	flag.Var(&us, "url", "URL to open (repeatable)")
	flag.Parse()

	var st state
	if b, err := os.ReadFile(*stf); err == nil {
		json.Unmarshal(b, &st)
	}
	var seenFP string
	cfg := &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // we pin the certificate fingerprint instead
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			seenFP = tlsutil.Fingerprint(raw[0])
			switch {
			case st.Dev != "" && st.FP != "" && seenFP != st.FP:
				return fmt.Errorf("server certificate changed: %s (pinned %s)", seenFP, st.FP)
			case st.Dev == "" && *fp != "" && !strings.EqualFold(seenFP, *fp):
				return fmt.Errorf("server certificate %s does not match -fp", seenFP)
			}
			return nil
		},
	}
	nc, err := tls.Dial("tcp", *addr, cfg)
	if err != nil {
		fatal(err)
	}
	defer nc.Close()
	cr := &counter{rd: bufio.NewReader(nc)}

	t, raw, err := proto.Read(cr)
	if err != nil || t != proto.TChallenge {
		fatal(fmt.Errorf("expected challenge: %v %v", t, err))
	}
	var ch proto.Challenge
	proto.Decode(raw, &ch)

	if st.Dev == "" {
		if *code == "" {
			fatal(fmt.Errorf("not paired: pass -code"))
		}
		proto.Write(nc, proto.Pair{T: proto.TPair, Code: *code, Name: *name})
	} else {
		m := hmac.New(sha256.New, st.Key)
		m.Write(ch.Nonce)
		m.Write([]byte("phecloud-v1"))
		proto.Write(nc, proto.Hello{T: proto.THello, Dev: st.Dev, Mac: m.Sum(nil)})
	}
	t, raw, err = proto.Read(cr)
	if err != nil {
		fatal(err)
	}
	if t == proto.TError {
		var e proto.Error
		proto.Decode(raw, &e)
		fatal(fmt.Errorf("server: %s", e.Msg))
	}
	var w proto.Welcome
	proto.Decode(raw, &w)
	if len(w.Key) > 0 {
		st = state{w.Dev, w.Key, seenFP}
		b, _ := json.Marshal(st)
		os.WriteFile(*stf, b, 0o600)
		fmt.Println("paired as", w.Dev, "pinned certificate", seenFP)
	} else {
		fmt.Println("authenticated as", w.Dev)
	}

	wconn = nc
	if *quality > 0 || *gray {
		proto.Write(nc, proto.Settings{T: proto.TSettings, Quality: *quality, Gray: *gray})
	}
	var totalWire int64
	step := func(name, label string, send func()) *summary {
		before := cr.n
		start := time.Now()
		send()
		s := collect(cr, filepath.Join(*out, name), start)
		s.print(name, label, cr.n-before)
		totalWire += cr.n - before
		return s
	}
	tapRegion := func(name string, r proto.Region) *summary {
		fmt.Printf("tapping #%d %q at (%d,%d)\n", r.ID, r.Label, r.X+r.W/2, r.Y+r.H/2)
		return step(name, "(after tap)", func() {
			proto.Write(nc, proto.Input{T: proto.TInput, V: view, Kind: "tap", Layer: r.Layer, X: r.X + r.W/2, Y: r.Y + r.H/2})
		})
	}
	find := func(rs []proto.Region, pred func(proto.Region) bool) *proto.Region {
		for i := range rs {
			if pred(rs[i]) {
				return &rs[i]
			}
		}
		return nil
	}
	if *scenario == "mem" { // memory measurement: one tab per URL, a handshake on stdin after each ("MEM-READY n" -> any line)
		in := bufio.NewReader(os.Stdin)
		for i, u := range us {
			if i > 0 {
				stopOnTabs = true
				view = step("tabnew", "(tab new)", func() { proto.Write(nc, proto.Tab{T: proto.TTab, Action: "new"}) }).active
				stopOnTabs = false
			}
			step("open", u, func() {
				proto.Write(nc, proto.Open{T: proto.TOpen, V: view, URL: u, Width: *width, Height: *height, DPR: 1, Zoom: *zoom})
			})
			fmt.Printf("MEM-READY %d\n", i+1)
			in.ReadString('\n')
		}
		return
	}
	if *scenario == "tabs" && len(us) >= 3 { // views: open pages in three tabs, hit the per-device cap, switch, close
		openIn := func(name, u string) *summary {
			return step(name, u, func() {
				proto.Write(nc, proto.Open{T: proto.TOpen, V: view, URL: u, Width: *width, Height: *height, DPR: 1, Zoom: *zoom})
			})
		}
		tabCmd := func(name, action string, v int, mode string) *summary {
			stopOnTabs, expectErr = mode == "tabs", mode == "err"
			s := step(name, "(tab "+action+")", func() { proto.Write(nc, proto.Tab{T: proto.TTab, Action: action, V: v}) })
			stopOnTabs, expectErr = false, false
			return s
		}
		openIn("open1", us[0])
		view = tabCmd("tabnew2", "new", 0, "tabs").active
		openIn("open2", us[1])
		view = tabCmd("tabnew3", "new", 0, "tabs").active
		openIn("open3", us[2])
		tabCmd("tabnew4", "new", 0, "err")
		view = 1
		tabCmd("switch1", "switch", 1, "done")
		tabCmd("close2", "close", 2, "tabs")
		view = 3
		tabCmd("switch3", "switch", 3, "done")
		fmt.Printf("TOTAL wire bytes: %d\n", totalWire)
		return
	}
	for i, u := range us {
		sum := step("open", u, func() {
			proto.Write(nc, proto.Open{T: proto.TOpen, V: view, URL: u, Width: *width, Height: *height, DPR: 1, Zoom: *zoom})
		})
		if *tap && i == 0 {
			if r := find(sum.regions, func(r proto.Region) bool { return r.Kind == "link" && r.Layer == 0 }); r != nil {
				tapRegion("tap", *r)
				step("back", "(back)", func() { proto.Write(nc, proto.Navigate{T: proto.TNavigate, V: view, Action: "back"}) })
			}
		}
		if *typ != "" && i == 0 {
			if r := find(sum.regions, func(r proto.Region) bool { return r.Kind == "input" || r.Kind == "textarea" }); r != nil {
				fmt.Printf("typing %q into region #%d (%s)\n", *typ, r.ID, r.Name)
				step("typed", "(after text input)", func() {
					proto.Write(nc, proto.Input{T: proto.TInput, V: view, Kind: "text", ID: r.ID, Text: *typ})
				})
			}
		}
		if *scenario == "zoom" && i == 0 { // server-side re-render at a scale: sharp text, tiles stay 360 device px wide
			z := step("zoom", "(render at 200%)", func() { proto.Write(nc, proto.Zoom{T: proto.TZoom, V: view, Pct: 200}) })
			if r := find(z.regions, func(r proto.Region) bool { return r.Kind == "link" && r.Layer == 0 }); r != nil {
				tapRegion("zoomtap", *r)
			}
		}
		if *scenario == "turn" && i == 0 { // the phone is turned and turned back: the page is laid out for each window
			step("turn", "(turned)", func() { proto.Write(nc, proto.Viewport{T: proto.TViewport, V: view, Width: *height, Height: *width}) })
			step("turnback", "(turned back)", func() {
				proto.Write(nc, proto.Viewport{T: proto.TViewport, V: view, Width: *width, Height: *height})
			})
		}
		if *scenario == "scroll" && i == 0 {
			if r := find(sum.regions, func(r proto.Region) bool { return r.Label == "deep" }); r != nil {
				tapRegion("scrolltap", *r)
			}
		}
		if *scenario == "gaps" && i == 0 {
			if r := find(sum.regions, func(r proto.Region) bool { return r.Kind == "input" }); r != nil {
				tapRegion("focus", *r)
				step("text", "(text into the focused field)", func() {
					proto.Write(nc, proto.Input{T: proto.TInput, V: view, Kind: "text", Text: "abc"})
				})
				step("key", "(Backspace)", func() {
					proto.Write(nc, proto.Input{T: proto.TInput, V: view, Kind: "key", Text: "Backspace"})
				})
			}
			if r := find(sum.regions, func(r proto.Region) bool { return r.Kind == "select" }); r != nil {
				step("select", "(select option 2)", func() {
					proto.Write(nc, proto.Input{T: proto.TInput, V: view, Kind: "select", ID: r.ID, Index: 2})
				})
			}
			if r := find(sum.regions, func(r proto.Region) bool { return r.Label == "dl" }); r != nil {
				tapRegion("download", *r)
			}
			if r := find(sum.regions, func(r proto.Region) bool { return r.Label == "dl2" }); r != nil {
				tapRegion("download2", *r)
			}
			if r := find(sum.regions, func(r proto.Region) bool { return r.Label == "trust" }); r != nil {
				tapRegion("trust", *r)
			}
			if r := find(sum.regions, func(r proto.Region) bool { return r.Label == "ask" }); r != nil {
				tapRegion("dialog", *r)
			}
		}
		if *scenario == "hold" && i == 0 {
			// a page's question left open for 40 s (past the web app's ping and the time it gives the answer), then answered:
			// the connection and the tab are still there, and the page has gone on with the answer
			if r := find(sum.regions, func(r proto.Region) bool { return r.Label == "ask" }); r != nil {
				holdDialog = 40 * time.Second
				tapRegion("hold", *r)
				holdDialog = 0
			}
			time.Sleep(2 * time.Second)
			step("after", "(the page after the answer)", func() {
				proto.Write(nc, proto.Viewport{T: proto.TViewport, V: view, Width: *width + 40, Height: *height})
			})
		}
	}
	fmt.Printf("TOTAL wire bytes: %d\n", totalWire)
}

var wconn io.Writer

// holdDialog is how long the "hold" scenario leaves a page's dialog unanswered; its step ends when the answer is sent.
var holdDialog time.Duration

// holdOpen leaves a dialog open for holdDialog, as a person who looks away does. All the while the server is asked for a sign
// of life every five seconds, as the web app asks it, and must answer each time within two: the web app closes a connection
// that does not answer within ten. What else arrives meanwhile is not looked at: the browser gives up the tap that opened the
// dialog after five seconds and says so.
func holdOpen(r *counter) {
	opened := time.Now()
	pings, worst := 0, time.Duration(0)
	for time.Since(opened) < holdDialog {
		asked := time.Now()
		late := time.AfterFunc(2*time.Second, func() {
			fatal(fmt.Errorf("no pong within 2 s of a ping, %s after the dialog opened", time.Since(opened).Round(time.Second)))
		})
		proto.Write(wconn, proto.Header{T: proto.TPing})
		for {
			t, _, err := proto.Read(r)
			if err != nil {
				fatal(fmt.Errorf("the connection ended while the dialog was open: %w", err))
			}
			if t == proto.TPong {
				break
			}
		}
		late.Stop()
		pings++
		if d := time.Since(asked); d > worst {
			worst = d
		}
		time.Sleep(5 * time.Second)
	}
	fmt.Printf("HOLD ok open=%s pings=%d worst=%dms\n", holdDialog, pings, worst.Milliseconds())
}

var acceptCert bool

// probes are the page points (-probe) whose colour a step's summary names.
var probes string

// view is the view (tab) the requests are about.
var view = 1

// collect modes: stopOnTabs ends a step at a `tabs` frame (tab new/close need no page), expectErr turns a server error into a result
var stopOnTabs, expectErr bool

// the latest tab list (survives steps that send no `tabs` frame)
var lastTabs []proto.TabInfo
var lastActive int

type summary struct {
	page             proto.Page
	tiles, png, jpg  int
	hx               uint64
	pngB, jpgB       int
	layers, regions2 int
	regions          []proto.Region
	srvMs            int
	rtt              time.Duration
	firstTile        time.Duration
	firstDone        time.Duration
	tabs             []proto.TabInfo
	active           int
	errMsg           string
	focus            proto.Focus
	dialogs          int
	dlgKind, dlgMsg  string
	downloads        int
	dlName           string
	shot             *image.RGBA // the page's own tiles (layer 0) of this step, put together: only with -probe
}

// px names the colour at each -probe point, a hex digit per channel ("f00"); "-" where the step sent no tile.
func (s *summary) px() string {
	if probes == "" {
		return "-"
	}
	var out []string
	for _, p := range strings.Fields(probes) {
		var x, y int
		fmt.Sscanf(p, "%d,%d", &x, &y)
		if s.shot == nil || !image.Pt(x, y).In(s.shot.Rect) || s.shot.RGBAAt(x, y).A == 0 {
			out = append(out, "-")
			continue
		}
		c := s.shot.RGBAAt(x, y)
		out = append(out, fmt.Sprintf("%x%x%x", (int(c.R)+8)/17, (int(c.G)+8)/17, (int(c.B)+8)/17))
	}
	return strings.Join(out, ",")
}

// link names the place of the page's first link: "x,y,w,h".
func (s *summary) link() string {
	for _, r := range s.regions {
		if r.Kind == "link" && r.Layer == 0 {
			return fmt.Sprintf("%d,%d,%d,%d", r.X, r.Y, r.W, r.H)
		}
	}
	return "-"
}

func collect(r *counter, dir string, start time.Time) *summary {
	os.RemoveAll(dir)
	os.MkdirAll(dir, 0o755)
	s := &summary{}
	for {
		t, raw, err := proto.Read(r)
		if err != nil {
			fatal(err)
		}
		switch t {
		case proto.TPage, proto.TTile, proto.TLayers, proto.TRegions, proto.TFocus, proto.TDone: // frames of another view are not ours
			var hv struct {
				V int `cbor:"v"`
			}
			proto.Decode(raw, &hv)
			if hv.V != 0 && hv.V != view {
				continue
			}
		}
		switch t {
		case proto.TTabs:
			var tb proto.Tabs
			proto.Decode(raw, &tb)
			s.tabs, s.active = tb.List, tb.Active
			lastTabs, lastActive = tb.List, tb.Active
			if stopOnTabs {
				return s
			}
		case proto.TPage:
			proto.Decode(raw, &s.page)
		case proto.TFocus:
			proto.Decode(raw, &s.focus)
		case proto.TDialog:
			var d proto.Dialog
			proto.Decode(raw, &d)
			s.dialogs++
			if s.dialogs == 1 {
				s.dlgKind, s.dlgMsg = d.Kind, d.Message
			}
			if holdDialog > 0 && s.dialogs == 1 {
				holdOpen(r)
				proto.Write(wconn, proto.DialogReply{T: proto.TDialogReply, ID: d.ID, OK: true})
				return s
			}
			ans := proto.DialogReply{T: proto.TDialogReply, ID: d.ID, OK: true, Text: "Zed"}
			switch d.Kind {
			case "auth":
				ans.Text, ans.Pass = "zed", "pw"
			case "cert":
				ans.OK = acceptCert
			}
			proto.Write(wconn, ans)
			proto.Write(wconn, proto.DialogReply{T: proto.TDialogReply, ID: d.ID, OK: true, Text: "Zed"})
		case proto.TDownload:
			var d proto.Download
			proto.Decode(raw, &d)
			s.downloads++
			s.dlName = d.Name
		case proto.TLayers:
			var l proto.Layers
			proto.Decode(raw, &l)
			s.layers = len(l.List)
			for _, x := range l.List {
				fmt.Printf("  layer %d %s %dx%d at (%d,%d) z=%d\n", x.ID, x.Kind, x.W, x.H, x.X, x.Y, x.Z)
			}
		case proto.TRegions:
			var rg proto.Regions
			proto.Decode(raw, &rg)
			s.regions = rg.List
		case proto.TTile:
			var tl proto.Tile
			proto.Decode(raw, &tl)
			if s.tiles == 0 {
				s.firstTile = time.Since(start)
			}
			s.tiles++
			s.hx ^= tl.Hash
			if tl.Fmt == "jpeg" {
				s.jpg++
				s.jpgB += len(tl.Data)
			} else {
				s.png++
				s.pngB += len(tl.Data)
			}
			if probes != "" && tl.Layer == 0 {
				if img, _, err := image.Decode(strings.NewReader(string(tl.Data))); err == nil {
					at := image.Rect(tl.X, tl.Y, tl.X+img.Bounds().Dx(), tl.Y+img.Bounds().Dy())
					if s.shot == nil || !at.In(s.shot.Rect) {
						grown := image.NewRGBA(at.Union(image.Rect(0, 0, 1, 1)))
						if s.shot != nil {
							grown = image.NewRGBA(at.Union(s.shot.Rect))
							draw.Draw(grown, s.shot.Rect, s.shot, s.shot.Rect.Min, draw.Src)
						}
						s.shot = grown
					}
					draw.Draw(s.shot, at, img, img.Bounds().Min, draw.Src)
				}
			}
			ext := map[string]string{"jpeg": "jpg", "png": "png"}[tl.Fmt]
			os.WriteFile(filepath.Join(dir, fmt.Sprintf("L%d_y%05d_x%03d.%s", tl.Layer, tl.Y, tl.X, ext)), tl.Data, 0o644)
		case proto.TDone:
			var d proto.Done
			proto.Decode(raw, &d)
			s.srvMs = d.Ms
			if s.firstDone == 0 {
				s.firstDone = time.Since(start)
			}
			if d.More { // progressive load: the first screenful is in, the rest follows
				continue
			}
			s.rtt = time.Since(start)
			return s
		case proto.TError:
			var e proto.Error
			proto.Decode(raw, &e)
			if expectErr {
				s.errMsg = e.Msg
				return s
			}
			fatal(fmt.Errorf("server error: %s", e.Msg))
		}
	}
}

func (s *summary) print(step, label string, wire int64) {
	if *summaryFlag {
		u := s.page.URL
		if u == "" {
			u = "-"
		}
		if len(u) > 100 {
			u = u[:100]
		}
		nopts, sel := 0, -1
		for _, r := range s.regions {
			if r.Kind == "select" {
				nopts = len(r.Opts)
				for i, o := range r.Opts {
					if o.Sel {
						sel = i
					}
				}
				break
			}
		}
		sp := func(v string) string {
			if v == "" {
				return "-"
			}
			return strings.NewReplacer(" ", "_", "\n", "_").Replace(v)
		}
		fmt.Printf("SUMMARY step=%s url=%s h=%d tiles=%d tilebytes=%d hx=%016x regions=%d layers=%d trunc=%v "+
			"title=%s back=%v fwd=%v focus=%s ftype=%s fvalue=%s opts=%d sel=%d dialogs=%d dlgkind=%s dlgmsg=%s dl=%d dlname=%s "+
			"w=%d link=%s px=%s zoom=%d tabs=%d active=%d err=%s\n",
			step, u, s.page.H, s.tiles, s.pngB+s.jpgB, s.hx, len(s.regions), s.layers, s.page.Trunc,
			sp(s.page.Title), s.page.Back, s.page.Fwd, s.focus.Kind, sp(s.focus.Type), sp(s.focus.Value), nopts, sel,
			s.dialogs, sp(s.dlgKind), sp(s.dlgMsg), s.downloads, sp(s.dlName),
			s.page.W, s.link(), s.px(), max(s.page.Zoom, 100), len(lastTabs), lastActive, sp(s.errMsg))
	}
	kinds := map[string]int{}
	for _, r := range s.regions {
		kinds[r.Kind]++
	}
	fmt.Printf("== %s\n   title %q  page %dx%d  url %s\n", cut(label), s.page.Title, s.page.W, s.page.H, cut(s.page.URL))
	fmt.Printf("   tiles %d (png %d = %d B, jpeg %d = %d B)  tile bytes %d  wire bytes %d\n",
		s.tiles, s.png, s.pngB, s.jpg, s.jpgB, s.pngB+s.jpgB, wire)
	fmt.Printf("   layers %d  regions %d %v\n", s.layers, len(s.regions), kinds)
	fmt.Printf("   server render %d ms  first tile %d ms  first screen %d ms  complete %d ms\n", s.srvMs, s.firstTile.Milliseconds(), s.firstDone.Milliseconds(), s.rtt.Milliseconds())
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

func cut(s string) string {
	if len(s) > 100 {
		return s[:100] + "..."
	}
	return s
}
