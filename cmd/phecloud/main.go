// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Command phecloud: the Cloud Companion server.
//
//	phecloud serve              run the phone-protocol server (and the cloud browser)
//	phecloud paircode [--manage] print a single-use pairing code (valid 10 minutes); --manage: the new device can manage Cloud
//	                            Companion and use everything (docs/access.md)
//	phecloud devices            list paired devices
//	phecloud revoke <id>        revoke a device
//	phecloud hub ...            personal hub: per-device app passwords (see hub.go)
//	phecloud sip add <name>     a SIP login for a phone (prints its password once); sip list, sip rm <name> (docs/messaging.md)
//
// Environment: PHECLOUD_DB (sqlite path), PHECLOUD_LISTEN (:7400), PHECLOUD_MAX_PAGE_H (a phone page's height cap in px, 8192),
// PHECLOUD_SIP_LISTEN (the SIP front, e.g. :5060; off when unset), PHECLOUD_LINK_LISTS (another address to fetch the lists of harmful
// sites from, or "off"; docs/links.md).
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/browser"
	"github.com/phorepoc/cloud-companion/internal/catalogue"
	"github.com/phorepoc/cloud-companion/internal/chat"
	"github.com/phorepoc/cloud-companion/internal/connectors"
	"github.com/phorepoc/cloud-companion/internal/davhub"
	"github.com/phorepoc/cloud-companion/internal/irc"
	"github.com/phorepoc/cloud-companion/internal/matrix"
	"github.com/phorepoc/cloud-companion/internal/nctalk"
	"github.com/phorepoc/cloud-companion/internal/proxyproto"
	"github.com/phorepoc/cloud-companion/internal/server"
	"github.com/phorepoc/cloud-companion/internal/signal"
	"github.com/phorepoc/cloud-companion/internal/sipgw"
	"github.com/phorepoc/cloud-companion/internal/sipsvc"
	"github.com/phorepoc/cloud-companion/internal/store"
	"github.com/phorepoc/cloud-companion/internal/telegram"
	"github.com/phorepoc/cloud-companion/internal/tlsutil"
	"github.com/phorepoc/cloud-companion/internal/webui"
	"github.com/phorepoc/cloud-companion/internal/xmpp"
	"github.com/phorepoc/cloud-companion/internal/xmppgw"
)

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: phecloud serve|paircode|devices|revoke <id>")
		os.Exit(2)
	}
	if os.Args[1] == "hub" { // personal hub: app passwords in Stalwart (hub.go); no local database needed
		hubMain(os.Args[2:])
		return
	}
	if (os.Args[1] == "readfile" || os.Args[1] == "rmfile") && len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, os.Args[1]+" <path>")
		os.Exit(2)
	}
	st, err := store.Open(env("PHECLOUD_DB", "phecloud.db"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "db:", err)
		os.Exit(1)
	}
	defer st.Close()
	switch os.Args[1] {
	case "paircode":
		l := access.Ordinary()
		switch {
		case len(os.Args) == 2:
		case len(os.Args) == 3 && os.Args[2] == "--manage":
			l = access.Everything()
		case len(os.Args) == 3 && os.Args[2] == "--admin":
			fmt.Fprintln(os.Stderr, "--admin is now called --manage; both do the same")
			l = access.Everything()
		default: // never a code that does something else than was asked for
			fmt.Fprintln(os.Stderr, "usage: phecloud paircode [--manage]")
			os.Exit(2)
		}
		code, err := st.NewPairCode(10*time.Minute, l)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(code)
		if fp, err := tlsutil.FingerprintFile(env("PHECLOUD_TLSDIR", "/data")); err == nil {
			fmt.Fprintln(os.Stderr, "server certificate fingerprint (sha256):", fp)
		}
	case "readfile": // phecloud readfile <path>: the file on stdout (hub backup; the image has no shell or cat)
		f, err := os.Open(os.Args[2])
		if err == nil {
			defer f.Close()
			_, err = io.Copy(os.Stdout, f)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	case "rmfile": // phecloud rmfile <path>: removes it if it is there (hub backup)
		if err := os.Remove(os.Args[2]); err != nil && !errors.Is(err, os.ErrNotExist) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	case "snapshot": // phecloud snapshot <path>: a consistent copy of the database (used by hub backup)
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "snapshot <path>")
			os.Exit(2)
		}
		if err := st.Snapshot(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			if errors.Is(err, store.ErrExternalDB) {
				os.Exit(3) // hub backup: not a failure, the operator backs the external database up
			}
			os.Exit(1)
		}
	case "devices":
		ds, _ := st.List()
		for _, d := range ds {
			fmt.Printf("%s  %-20s created %s  revoked=%v  manage=%v  access=%s\n", d.ID, d.Name, time.Unix(d.Created, 0).Format(time.RFC3339), d.Revoked, d.Access.Manage, d.Access)
		}
	case "revoke":
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "revoke <id>")
			os.Exit(2)
		}
		if err := st.Revoke(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "sip":
		sipMain(st, os.Args[2:])
	case "serve":
		log := slog.Default()
		// the phone link's cloud browser: the Firefox of the browser container (docker-compose.browser.yml), through its extension
		var br browser.Factory = browser.Unavailable{Err: errors.New("the browser is not set up (docker-compose.browser.yml, or Settings, Features, Browser)")}
		if os.Getenv("PHECLOUD_BROWSER_URL") != "" {
			maxH, _ := strconv.Atoi(env("PHECLOUD_MAX_PAGE_H", "8192"))
			br = browser.NewFirefox(maxH)
		}
		// a virgin server prints a first-owner code (or adopts PHECLOUD_FIRST_OWNER_CODE) so the first owner can register without a second command
		webURL := env("PHECLOUD_PUBLIC_URL", "http://127.0.0.1:8080")
		if err := store.FirstStart(st, strings.TrimSpace(os.Getenv("PHECLOUD_FIRST_OWNER_CODE")), webURL, os.Stderr, log); err != nil {
			log.Error("first-owner code", "err", err)
		}
		tcfg, fp, err := tlsutil.LoadOrCreate(env("PHECLOUD_TLSDIR", "/data"))
		if err != nil {
			log.Error("tls", "err", err)
			os.Exit(1)
		}
		log.Info("TLS 1.3 certificate", "fingerprint", fp)
		ln, err := tls.Listen("tcp", env("PHECLOUD_LISTEN", ":7400"), tcfg)
		if err != nil {
			log.Error("listen", "err", err)
			os.Exit(1)
		}
		log.Info("phecloud listening", "addr", ln.Addr().String())
		hub := chat.NewHub(st) // the chat connections (docs/messaging.md): the web app's routing page and the SIP front use it
		go hub.Run(context.Background(), 3*time.Second)
		srv := &server.Server{Store: st, Browser: br, Log: log, Hub: davhub.FromEnv(), Chat: hub}
		srv.WatchChat()                                     // devices that sync chat hear of new messages and reads
		go srv.WatchMail(context.Background(), time.Minute) // and those that sync mail of mail that arrived or was read
		if pl := os.Getenv("PHECLOUD_PLAIN_LISTEN"); pl != "" {
			// DEVELOPMENT ONLY: an unencrypted listener for the C client's host test (no TLS stack there).
			pln, err := net.Listen("tcp", pl)
			if err != nil {
				log.Error("plain listen", "err", err)
				os.Exit(1)
			}
			log.Warn("PLAIN (no TLS) listener enabled, development only", "addr", pln.Addr().String())
			go srv.Serve(pln)
		}
		if pl := os.Getenv("PHECLOUD_PROXY_LISTEN"); pl != "" {
			// the phone port again, for a proxy that says who the client is (PROXY protocol v2; Tailscale, docs/tailscale.md). Never publish it.
			pln, err := net.Listen("tcp", pl)
			if err != nil {
				log.Error("proxy listen", "err", err)
				os.Exit(1)
			}
			log.Info("phecloud listening behind a proxy", "addr", pln.Addr().String())
			go srv.Serve(tls.NewListener(proxyproto.NewListener(pln), tcfg))
		}
		if hl := env("PHECLOUD_HTTP_LISTEN", ":8080"); hl != "" && hl != "off" {
			// the web app and its WebSocket. Plain HTTP by default: put it behind a TLS reverse proxy for anything but
			// localhost, or set PHECLOUD_HTTP_TLS=1 to use the same self-signed certificate as the phone port.
			var hln net.Listener
			var herr error
			if os.Getenv("PHECLOUD_HTTP_TLS") == "1" {
				hln, herr = tls.Listen("tcp", hl, tcfg)
			} else {
				hln, herr = net.Listen("tcp", hl)
			}
			if herr != nil {
				log.Error("http listen", "err", herr)
				os.Exit(1)
			}
			log.Info("web app listening", "addr", hln.Addr().String())
			vault, verr := connectors.OpenVault(env("PHECLOUD_TLSDIR", "/data"))
			var mgr *connectors.Manager
			if verr != nil {
				log.Error("connectors disabled", "err", verr)
			} else {
				mgr = connectors.NewManager(st, srv.Hub, vault)
				mgr.DataDir = env("PHECLOUD_TLSDIR", "/data")
				srv.Sender = mgr
				// chat accounts (docs/messaging.md): SIP services, Matrix, XMPP, IRC, Nextcloud Talk, Signal and Telegram accounts, each a chat connection
				go (&chat.Accounts{St: st, Hub: hub, Log: log, Secret: mgr.Secret, Kinds: map[string]chat.Starter{
					"sip":      sipsvc.Start(log),
					"matrix":   matrix.Start(env("PHECLOUD_TLSDIR", "/data"), log), // its encryption keys next to the other data
					"xmpp":     xmpp.Start(log),
					"irc":      irc.Start(log),
					"nctalk":   nctalk.Start(log),
					"signal":   signal.Start(log),
					"telegram": telegram.Start(env("PHECLOUD_TLSDIR", "/data"), log), // its sessions next to the other data
				}}).Run(context.Background(), 10*time.Second)
				if srv.Hub != nil {
					go mgr.Loop(context.Background(), 15*time.Minute)
				}
			}
			// self-hosted catalogues (docs/catalogue.md): the files live next to the other data; their federated sources sync in the background
			cat := catalogue.New(st, env("PHECLOUD_CATALOGUE_DIR", filepath.Join(env("PHECLOUD_TLSDIR", "/data"), "catalogue")))
			if v, _ := strconv.ParseInt(os.Getenv("PHECLOUD_CATALOGUE_MAX_FILE"), 10, 64); v > 0 {
				cat.MaxFile = v
			}
			go cat.Loop(context.Background(), time.Minute)
			// the library: the folder the package files are read from (mount it into the container); scanned at start, then every PHECLOUD_CATALOGUE_SCAN_INTERVAL seconds (0 = on request only)
			cat.Library = env("PHECLOUD_CATALOGUE_LIBRARY", filepath.Join(cat.Dir, "library"))
			scanSecs := 900
			if v, err := strconv.Atoi(os.Getenv("PHECLOUD_CATALOGUE_SCAN_INTERVAL")); err == nil && v >= 0 {
				scanSecs = v
			}
			cat.ScanEvery = time.Duration(scanSecs) * time.Second
			go cat.ScanLoop(context.Background(), cat.ScanEvery, func(msg string, kv ...any) { log.Info(msg, kv...) })
			// timeouts: a client that never finishes its request headers must not hold a connection (and a goroutine) forever; WebSockets and long uploads are not limited by these
			hs := &http.Server{Handler: webui.Handler(srv, mgr, cat), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
			go hs.Serve(hln)
		}
		if sl := os.Getenv("PHECLOUD_SIP_LISTEN"); sl != "" && sl != "off" {
			// the SIP front (docs/messaging.md): phones register here and chat through your SMS phones and with each other
			gw, err := sipgw.New(st, hub, log)
			if err != nil {
				log.Error("sip", "err", err)
				os.Exit(1)
			}
			go func() { log.Error("sip listen", "err", gw.Listen(context.Background(), sl)) }()
			go gw.Run(context.Background())
			log.Info("SIP front listening (UDP and TCP)", "addr", sl)
		}
		if xl := os.Getenv("PHECLOUD_XMPP_LISTEN"); xl != "" && xl != "off" {
			// the XMPP front (docs/messaging.md): the same logins as the SIP front, for phones whose chat app speaks XMPP
			lcfg, lfp, err := tlsutil.LoadOrCreateLegacy(env("PHECLOUD_TLSDIR", "/data"))
			if err != nil {
				log.Error("xmpp tls", "err", err)
				os.Exit(1)
			}
			xf := xmppgw.New(st, hub, lcfg, log)
			go func() { log.Error("xmpp listen", "err", xf.Listen(context.Background(), xl)) }()
			go xf.Run(context.Background())
			log.Info("XMPP front listening", "addr", xl, "certificate", lfp)
		}
		log.Error("serve", "err", srv.Serve(ln))
	default:
		fmt.Fprintln(os.Stderr, "unknown command")
		os.Exit(2)
	}
}

// sipMain manages the SIP logins (docs/messaging.md).
func sipMain(st *store.Store, args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: phecloud sip add <name> | list | rm <name>")
		os.Exit(2)
	}
	switch args[0] {
	case "add":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "sip add <name>")
			os.Exit(2)
		}
		pw, err := st.AddSIPUser(args[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("login %s\npassword %s\nrealm %s (shown once; only a hash is kept)\n", strings.ToLower(args[1]), pw, store.SIPRealm)
	case "list":
		for _, u := range st.SIPUsers() {
			fmt.Printf("%-32s created %s\n", u.Name, time.Unix(u.Created, 0).Format(time.RFC3339))
		}
	case "rm":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "sip rm <name>")
			os.Exit(2)
		}
		if err := st.RemoveSIPUser(args[1]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	default:
		fmt.Fprintln(os.Stderr, "usage: phecloud sip add <name> | list | rm <name>")
		os.Exit(2)
	}
}
