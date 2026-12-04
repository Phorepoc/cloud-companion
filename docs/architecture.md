<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# How Cloud Companion works

This page is for people who build Cloud Companion or write a client for it. To install and use it, start with the
[README](../README.md).

## The pieces

| Piece | Where | What it does |
|---|---|---|
| Server | `cmd/phecloud`, `internal/` | one Go program: the phone port, the web app, the admin commands |
| Web app | `web/` | a Vue and Quasar app, built into the server program |
| Cloud browser | `deploy/browser`, `internal/browser` | Firefox in its own container, used by the Browser page and the phone link |
| Phone client | `client/` | a small C library that speaks the phone protocol, plus Symbian programs built on it |
| Extra containers | `deploy/` | the mail hub, Asterisk, Caddy, the Android bridge, the board image |

Admin commands run inside the container, for example `docker exec phe-cloud phecloud devices`:

| Command | What it does |
|---|---|
| `phecloud paircode [--admin]` | prints a one-time pairing code, valid for 10 minutes, and the server's certificate fingerprint |
| `phecloud devices` | lists paired devices |
| `phecloud revoke <id>` | signs a device out for good |
| `phecloud snapshot <path>` | writes a copy of the database |
| `phecloud hub ...`, `phecloud sip ...` | app passwords for the mail hub, SIP logins for phones |

## Pairing and signing in

Every device, including a browser, pairs once with a code from `phecloud paircode`. The server then gives the device its
own 32-byte key. After that, each connection starts with a random challenge from the server, and the device answers with
an HMAC-SHA256 of it made with its key. The key never crosses the network again.

Old phones keep their key in `C:\data\phecloud.ini`. The web app keeps it in the browser's IndexedDB.

## The phone protocol

Phones connect to port 7400 over TLS 1.3. The server makes its own certificate on first start. A phone remembers the
certificate's fingerprint when it pairs and refuses a server whose certificate has changed.

The web app speaks the same protocol as binary WebSocket messages on `/ws`.

Each message (a *frame*) is a 4-byte length followed by a CBOR map. The map's `t` key names the frame type. The types are
listed in `internal/proto/proto.go`. The main ones:

| Frames | Direction | Purpose |
|---|---|---|
| `challenge`, `pair`, `hello`, `welcome`, `error` | both | pairing and signing in |
| `open`, `navigate`, `input`, `tab`, `zoom`, `viewport` | phone → server | open a page, go back or forward, tap, type, scroll, manage tabs |
| `page`, `tile`, `layers`, `regions`, `focus`, `done` | server → phone | the page as pictures, plus what can be tapped |
| `dialog`, `dialogreply`, `download` | both | page dialogs, sign-in prompts, certificate questions, downloads |
| `sms`, `smsres` | both | a phone's text messages going up, and messages to send coming down |
| `hub`, `hubres` | both | contacts, calendar and mail |
| `devices`, `revoke`, `sessions`, `remote` | both | managing devices and tabs on other devices |

## The phone link's browser

Old phones can't run modern web pages, so the server's Firefox loads the page for them. Each phone tab is a small window
laid out at the phone's width, and each phone has its own cookies.

The server sends the page as pictures:

- **Tiles** are 360 by 256 pixel pieces of the page, sent as PNG (text) or JPEG (photos). After a change, only the tiles
  that look different are sent again.
- **Layers** are the parts that stay put while the page scrolls, such as headers. The phone draws them on top.
- **Regions** are the links, buttons and fields, with their position. The phone uses them to show where a tap lands.

The phone scrolls and highlights on its own, without asking the server. Taps and typing go back to the server, which
updates the page. A phone can have up to 3 tabs on one connection. Zoom steps are 100, 125, 150, 200, 250 and 300 percent.

The phone link needs the browser add-on (see [browser.md](browser.md)). Without it, a phone's browser says the browser
is not set up.

## Tests

| Command | What it tests |
|---|---|
| `go test -tags goolm ./...` | the server |
| `sh web/test/db_test.sh` | the server against PostgreSQL and MariaDB |
| `web/test/*.sh` | the web app in a real browser (Playwright), one script per area |
| `make -C client all check fuzz` | the C client, offline, also under AddressSanitizer |
| `sh client/test/run.sh` | the C client against a running server (needs Docker) |

Every Go build needs the `goolm` tag. The browser tests are TypeScript run by Node; `npm run check` in `web/test`
type-checks them. The Android tests need a Docker host with the `binder_linux` kernel module.
