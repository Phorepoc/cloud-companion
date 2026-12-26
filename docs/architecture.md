<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# How Cloud Companion works

This reference is for developers who build Cloud Companion or write clients for it. To install and use Cloud Companion,
see the [README](../README.md).

## Components

| Component | Location | Description |
|---|---|---|
| Server | `cmd/phecloud`, `internal/` | A single Go program that provides the phone port, the web app and the server commands. |
| Web app | `web/` | A Vue and Quasar app, embedded in the server program. |
| Cloud browser | `deploy/browser`, `internal/browser` | Firefox in its own container, used by the Browser page and the phone link. |
| Phone client | `client/` | A C library that implements the phone protocol, and Symbian programs built on it. |
| Additional containers | `deploy/` | The mail hub, Asterisk, Caddy, the Android bridge and the board image. |

## Server commands

Server commands run inside the container, for example `docker exec phe-cloud phecloud devices`.

| Command | Description |
|---|---|
| `phecloud paircode [--manage]` | Prints a one-time pairing code (`--manage`: for a device that can manage Cloud Companion, see [What each device may do](access.md)), valid for 10 minutes, and the server certificate fingerprint. |
| `phecloud devices` | Lists paired devices. |
| `phecloud revoke <id>` | Signs a device out permanently. |
| `phecloud snapshot <path>` | Writes a copy of the database. |
| `phecloud hub ...`, `phecloud sip ...` | Manage app passwords for the mail hub and SIP logins for phones. |

## Pairing and authentication

Every device, including a browser, pairs once with a code from `phecloud paircode`. The server then issues the device its
own 32-byte key. On each subsequent connection, the server sends a random challenge, and the device responds with an
HMAC-SHA256 of the challenge computed with its key. The key is never sent over the network again.

Older phones store their key in `C:\data\phecloud.ini`. The web app stores it in the browser's IndexedDB.

## Phone protocol

Phones connect to port 7400 over TLS 1.3. The server generates its own certificate on first start. A phone stores the
certificate fingerprint when it pairs and refuses a server whose certificate has changed.

The web app uses the same protocol as binary WebSocket messages on `/ws`.

Each message (a *frame*) is a 4-byte length followed by a CBOR map. The map's `t` key names the frame type. All types
are defined in `internal/proto/proto.go`. The main types are:

| Frames | Direction | Purpose |
|---|---|---|
| `challenge`, `pair`, `hello`, `welcome`, `error` | Both | Pairing and authentication. |
| `open`, `navigate`, `input`, `tab`, `zoom`, `viewport` | Phone → server | Open a page, go back or forward, tap, type, scroll and manage tabs. |
| `page`, `tile`, `layers`, `regions`, `focus`, `done` | Server → phone | The page as images, and its tappable elements. |
| `dialog`, `dialogreply`, `download` | Both | Page dialogs, sign-in prompts, certificate questions and downloads. |
| `sms`, `smsres` | Both | Text messages uploaded from a phone, and messages to send downloaded to it. |
| `hub`, `hubres` | Both | Contacts, calendar and mail. |
| `devices`, `revoke`, `sessions`, `remote` | Both | Device management and tabs on other devices. |

## Phone link browser

Older phones cannot run modern web pages, so Firefox on the server loads pages for them. Each phone tab is a separate
window laid out at the phone's screen width, and each phone has its own cookies.

The server sends each page as images:

| Element | Description |
|---|---|
| Tiles | 360 × 256 pixel sections of the page, sent as PNG (text) or JPEG (photos). After a change, only tiles that differ are sent again. |
| Layers | Parts of the page that stay fixed while it scrolls, such as headers. The phone draws them on top. |
| Regions | Links, buttons and fields, with their positions. The phone uses them to highlight the target of a tap. |

The phone scrolls and highlights locally, without contacting the server. Taps and text input are sent to the server,
which updates the page. A phone can have up to 3 tabs on one connection. The zoom levels are 100, 125, 150, 200, 250
and 300 percent.

The phone link requires Browser (see [Browser](browser.md)). If Browser is not turned on, the phone's browser reports
that it is not set up.

## Tests

| Command | Description |
|---|---|
| `go test -tags goolm ./...` | Tests the server. |
| `sh web/test/db_test.sh` | Tests the server against PostgreSQL and MariaDB. |
| `web/test/*.sh` | Tests the web app in a real browser with Playwright, one script per area. |
| `make -C client all check fuzz` | Tests the C client offline, including under AddressSanitizer. |
| `sh client/test/run.sh` | Tests the C client against a running server. Requires Docker. |

Every Go build requires the `goolm` tag. The browser tests are written in TypeScript and run with Node.js; run
`npm run check` in `web/test` to type-check them. The Android tests require a Docker host with the `binder_linux` kernel
module.
