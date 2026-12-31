<p align="center">
  <img src=".github/readme/desktop.png" width="860" alt="The Cloud Companion web desktop in a browser: a Chats window with a text conversation in front, partly over the Browser showing the Wikipedia article on Symbian and a Files window, with the dock beside them">
</p>

<h1 align="center">Cloud Companion</h1>

<p align="center">
  <b>Your own small cloud, for the devices that lost their services.</b><br>
  A browser, your text messages, mail, calendar, contacts and even Android, on a server you run yourself.
</p>

<p align="center">
  <a href="https://github.com/Phorepoc/cloud-companion/releases/latest">Download</a> ·
  <a href="#getting-started">Getting started</a> ·
  <a href="docs/browser.md">Browser</a> ·
  <a href="docs/messaging.md">Messaging</a> ·
  <a href="https://github.com/Phorepoc">Phorepoc</a>
</p>

<p align="center">
  <a href="https://github.com/Phorepoc/cloud-companion/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/Phorepoc/cloud-companion?color=4591FF"></a>
  <img alt="Licence: AGPL-3.0-only" src="https://img.shields.io/badge/licence-AGPL--3.0--only-4591FF">
  <a href="https://github.com/orgs/Phorepoc/packages"><img alt="Docker: ghcr.io/phorepoc/phecloud" src="https://img.shields.io/badge/docker-ghcr.io%2Fphorepoc%2Fphecloud-2496ED"></a>
  <img alt="Status: experimental" src="https://img.shields.io/badge/status-experimental-EF5500">
</p>

---

Cloud Companion is a self-hosted server that gives all your devices a cloud browser, messaging, mail, calendar, contacts
and Android. It works with any modern browser and with older phones, such as the Nokia N9 and Symbian devices, whose
original services have been discontinued.

Cloud Companion is a [Phorepoc](https://github.com/Phorepoc) project. Its web desktop uses the
[Etesian](https://etesian-design.com) design language, and Phorepoc OS phones gain extra features such as pairing and the
Catalogue store. Neither Phorepoc nor Etesian is required.

- **Browser in the cloud** (optional). Firefox runs on your server. The web app displays it, and phones that cannot run
  modern web pages receive it through the phone link. Browser includes tabs, bookmarks, history, zoom, downloads to
  Files, passkeys answered by the device you are using, a shared clipboard and a **Desktop site** switch. Sign-ins stay on
  your server. See [Browser](docs/browser.md).
- **Messaging gateway.** SIP and XMPP phones and the web app can reach SMS, Matrix, XMPP, IRC, Nextcloud Talk, Signal and
  Telegram. You decide which address is routed where.
- **Web app.** An installable web app with the browser, text messages (sent through your phone), mail, calendar and
  contacts.
- **Mail, calendar and contacts for older phones** (optional). A hub provides Exchange ActiveSync, CalDAV and CardDAV.
- **Android in a browser tab** (optional). An Android system runs on your server and streams to a web page, with touch,
  keyboard, sound and clipboard.
- **Services** (optional). See every container on your server, including your own, and start, stop and restart them
  through Portainer. See [Services and Portainer](docs/portainer.md).
- **Away from home** (optional). With Tailscale, your own devices reach your server from anywhere at a private HTTPS address,
  without opening a port. See [Tailscale](docs/tailscale.md).
- **AI** (optional). One OpenAI-compatible gateway for your phones and apps in front of Ollama, OpenAI, Anthropic, Nous
  Portal, OpenRouter or any OpenAI-compatible server, with keys kept on your server; Ollama and Open WebUI can run on the
  board. See [AI](docs/ai.md). Your models can also be contacts in Chats: see [Agents](docs/agents.md).

<p align="center">
  <img src=".github/readme/browser.png" width="760" alt="The Browser page of Cloud Companion showing the Wikipedia article on the Nokia 701, with tabs, back and forward buttons and an address bar above it">
  <br><sub>The Browser page: Firefox on your own server, with the tabs and address bar of the web app.</sub>
</p>

Cloud Companion is experimental software. Read [Security](#security) before you make it reachable from the internet. The
server program, the Docker service and the `PHECLOUD_*` settings use the working name `phecloud`.

## Getting started

### Before you begin

You need Docker with the Compose plugin and a few gigabytes of memory.

### Install the server

1. Download Cloud Companion and start it:

   ```sh
   git clone https://github.com/Phorepoc/cloud-companion && cd cloud-companion
   docker compose pull
   docker compose up -d
   ```

   The released images are pulled from `ghcr.io/phorepoc`. The compose files use the release that matches your
   checkout. To use a different release, set `PHECLOUD_VERSION` to `latest` or to a version such as `vX.Y.Z`.
2. Show the server log:

   ```sh
   docker logs phe-cloud
   ```

   A new server has no owner, so it prints a **first-start code** in a box:

   ```
   +----------------------------------------------------------------------------+
   | FIRST START: this server has no owner yet.                                 |
   | Open http://127.0.0.1:8080                                                 |
   | and enter this code to register the first owner:                           |
   |         HFRE-RHAX-K3MN                                                     |
   +----------------------------------------------------------------------------+
   ```
3. Open <http://127.0.0.1:8080> and enter the code. This browser can now manage Cloud
   Companion.
4. In **Settings → Security**, add a passkey and create a recovery code.

The first-start code works once and does not expire. Until the server has an owner, each restart prints a new code. You
can also enter the code on a phone while pairing it; that phone then manages Cloud
Companion.

To choose the code yourself, set `PHECLOUD_FIRST_OWNER_CODE` in `docker-compose.yml`. The code must have at least 12
characters (letters, digits, `-` or `_`), with at least 6 different characters. If the value is too weak, the server
ignores it and prints a generated code.

### Update the server

1. Run `git pull`.
2. Run `docker compose pull && docker compose up -d`.

### Build from source

Run:

```sh
docker compose -f docker-compose.yml -f docker-compose.build.yml up -d --build
```

To include the Android bridge, also add `-f docker-compose.android.build.yml`. The build requires a GitHub token with only
the `read:packages` scope in `GITHUB_PACKAGES_TOKEN`, because GitHub serves the Etesian design packages only to
signed-in users. The token is passed as a build secret and is not stored in the image.

### Add devices

- **Add another device that can manage Cloud Companion** (another browser or computer, or a replacement passkey): create a
  pairing code, valid for 10 minutes, with `docker exec phe-cloud phecloud paircode --manage`.
- **Pair a phone:** run `docker exec phe-cloud phecloud paircode` and enter the code on the phone. For Phorepoc OS phones,
  see [Use Cloud Companion from a Phorepoc phone](docs/phorepoc-phone.md).
- **Back up a phone:** open **Back up this phone** in the Android app. See [Back up a phone](docs/phone-backup.md).
- **Choose what a device may do:** each device has its own list, from text messages to files. See
  [What each device may do](docs/access.md).
- **Manage devices:** `phecloud devices` lists paired devices, and `phecloud revoke <id>` signs a device out.

## Connect from other computers

By default, the web app listens only on 127.0.0.1 over HTTP. To use it from other computers, place it behind HTTPS,
which passkeys also require.

To use it from your own devices wherever you are, without a domain name or an open port, add Tailscale. On a board, open
**Settings → Tailscale**, or select **Also use Tailscale** in the first setup; for Docker Compose, see
[Tailscale](docs/tailscale.md).

If a domain name points to your server, use the bundled Caddy reverse proxy. It obtains a Let's Encrypt certificate
automatically:

```sh
CADDYFILE=./deploy/Caddyfile PHECLOUD_DOMAIN=cloud.example.org PHECLOUD_HTTPS_PORT=443 \
PHECLOUD_TRUSTED_PROXIES=172.16.0.0/12 docker compose --profile tls up -d
```

To use an existing Traefik, nginx or Cloudflare Tunnel setup, point it at port 8080 and set `PHECLOUD_TRUSTED_PROXIES`
to its address. For details, see [Reverse proxy](docs/reverse-proxy.md).

Phones connect on a separate port, 7400. It accepts only TLS 1.3 connections from paired devices and listens on all
interfaces. To restrict it to one address, set `PHECLOUD_PHONE_BIND`.

## Android app

Cloud Companion has an app for Android phones and tablets (Android 12 and later). It is a client of your server, like
the web app: it shows what your server has, and it changes nothing else on the phone.

Download `CloudCompanion-<version>.apk` from the [newest release](https://github.com/Phorepoc/cloud-companion/releases/latest)
and open it on the phone. Android asks once whether your browser may install apps.

- **Home** lists what your server offers.
- **Browser** opens pages in Firefox on your server and shows them on the phone, with taps, scrolling and typing.
- **Chats** shows the text messages of your phones, sends through the phone you pick, and shows new messages as they
  arrive. With a chat account under **Connections** (Matrix, XMPP, Signal, Telegram, IRC, Nextcloud Talk or a SIP
  service), its conversations are in the same list: each row names its network and counts what is unread, and **New**
  asks where the message goes. A chat message shows as soon as you send it, says whether it was sent, and can be tried
  again if it wasn't.
- **Contacts** lists your address book, searches it, and opens a contact to call or email. It adds and changes a
  contact's names, company, numbers, addresses and note, and deletes one with a moment to undo. What a contact has
  besides (a postal address, a birthday, a picture) is kept as it is. A contact that another of your devices changed
  while you were editing it is not written over: your changes stay in the form, and you choose between saving them
  over the newer version and taking that one.
- **Calendar** shows a month or an agenda, opens an event, and adds and changes events.
- **Files** browses your folders, opens a file, saves it on the phone, and uploads from the phone. A device that can
  manage Cloud Companion marks a folder to show in Photos.
- **Photos** shows your photos by month and by album, opens them full screen, and uploads into a photo folder. Two
  fingers or a double tap look closer at a picture, there and in Files.
- **Feeds** lists your feeds and their posts, reads a post in the app, keeps read marks and stars on the server, and can have
  one of your agents sum up the news every day.
- **Mail** shows your folders and their messages, searches a folder, and reads a message as plain text or in a
  formatted view without scripts or links that load. Pictures are shown only when you ask, for that message, and it is
  your server that fetches them. It opens and saves a message's files, and attaches files from the phone. It writes,
  replies and forwards, marks a message read or unread, and moves or deletes it with a moment to undo.
- **Music** opens on your library, with the covers of your albums, and shows the songs in your files by album, by
  artist and one by one, and plays them. The music goes on when you leave the app, with the phone's own media
  controls: the notification, the lock screen and a headset's buttons. **Play on** hands what is playing to another
  of your devices. Music that another of your devices sends to this phone plays here, and the
  app says which device sent it: at once while the app is open or already playing, else when you next open it.
  Music that was sent more than a minute before is asked about first.
- **Activity**, on a Cloud Companion board, shows what the processor and memory are doing and lists the processes.
- **System**, on a board, shows the board, sets its name, time zone and Wi-Fi country, and switches SSH access on and
  off.
- **Updates**, on a board, shows whether a new version is ready, installs it and waits while the server restarts, and
  switches automatic updates on and off.
- **Backups**, on a board, shows whether your data is backed up, backs up now, sets where the backups go and when, and
  turns them off.
- **Features**, on a board, lists the optional parts of your server, shows how each is doing, and installs and
  removes them.
- **Services** lists the containers on your server through Portainer, shows a container's recent log, and starts,
  restarts and stops it.
- **AI** lists the AI services your server reaches, adds, changes and removes them, and makes and revokes the keys
  other apps use them with.
- **Connections** lists the accounts your server copies from and sends through, adds one of any kind, tests, syncs
  and removes it, makes the logins for older phones, sets which message goes to which account and who receives it,
  and merges contacts that look like the same person. Signing in at a service itself (Google,
  Microsoft, Nextcloud) opens your browser.
- **Catalogue** makes and removes the app lists your server hosts for the Catalogue app, uploads an install file
  from the phone, publishes, edits and deletes the files of the library, and merges in other lists.
- **Devices** lists the devices connected to your account, sets what each may do, signs one out, and makes the code for
  a new one.
- **Notifications** has the switch **Stay connected**. On, the app tells you about new text messages, chats and mail
  while it is closed, through its connection to your own server. With a second switch, other apps that support
  [UnifiedPush](https://unifiedpush.org) get their notifications through your server too. Both are off until you
  switch them on. See [Notifications on your phone](docs/notifications.md).

The app shows what the phone may do, and nothing else: see [What each device may do](docs/access.md). Activity, System,
Updates, Backups, Features, Services, AI, Connections, Catalogue and the list of devices need a phone that can manage
Cloud Companion. For every other part of your server, the app tells you where it is in the web app.

To connect the app:

1. Open it and enter the address of your server: the one you open the web app at, such as `cloud.example.org`. Away
   from home the address must use HTTPS. A server on your home network may use plain HTTP; Android 17 and later ask
   you to let the app reach devices on your local network first.
2. Sign in with your user name and password, and the code of your authenticator app if you set one up. Or pair with a
   code: **Settings → Pair a new device** in the web app, or `docker exec phe-cloud phecloud paircode --manage` on
   the server. A sign-in gives the phone everything; a code gives it the list you chose.

The app cannot sign in with a passkey. If passkeys are all you set up, use your recovery code: the app shows the new
code that replaces it, once.

The app keeps its device key encrypted on the phone and stays connected only while it is open, unless you switch
**Stay connected** on. **Disconnect** on Home makes the app forget the server; to remove the device from the server
as well, use **Settings → Devices** in the web app.

To build the app yourself, see [Develop Cloud Companion](#develop-cloud-companion).

## Settings

You configure Cloud Companion with environment variables in `docker-compose.yml`. The most commonly changed settings are:

| Variable | Description |
|---|---|
| `PHECLOUD_DB` | Database: a SQLite file path, or a `postgres://` or `mysql://` address. Default: SQLite. See [Database](docs/database.md). |
| `PHECLOUD_TRUSTED_PROXIES` | Address of your reverse proxy. Default: no proxy is trusted. |
| `PHECLOUD_FIRST_OWNER_CODE` | Your own first-start code for the first owner, used instead of the generated code. See [Getting started](#getting-started). |
| `PHECLOUD_PUBLIC_URL` | The address at which people reach the server. Required for signing in with Google or Microsoft. |
| `PHECLOUD_OAUTH_*` | Your own Google and Microsoft app registrations. See [Connections](docs/connections.md). |
| `PHECLOUD_DLNA_LISTEN`, `PHECLOUD_DLNA_NAME` | Turns on the DLNA media server for TVs and players on your home network (for example `:8200`), and sets the name they show. See [Files and photos](docs/files.md). |
| `PHECLOUD_ANDROID_SECRET` | Turns on the Android stream. See [Android](docs/android.md). |
| `PHECLOUD_CATALOGUE_DIR`, `PHECLOUD_CATALOGUE_MAX_FILE` | Folder for uploaded and kept installation files, and the largest file size in bytes. Default folder: `/data/catalogue`. See [Catalogue](docs/catalogue.md). |
| `PHECLOUD_PORTAINER_URL`, `PHECLOUD_PORTAINER_TOKEN` | A Portainer server for **Settings → Services**. See [Services and Portainer](docs/portainer.md). |
| `PHECLOUD_LINK_LISTS` | Another address to download the lists of harmful sites from, or `off`. See [Links in messages](docs/links.md). |
| `PHECLOUD_AI_OLLAMA_URL`, `PHECLOUD_AI_URL`, `PHECLOUD_AI_KIND`, `PHECLOUD_AI_PUBLIC_URL` | An Ollama for the AI gateway; an Open WebUI or Ollama of your own for paired phones. See [AI](docs/ai.md). |
| `PHECLOUD_FILES_DIR` | Folder for Files and the Music library: your files, for every device with **Files** in its list. Public share links are served at `/s/<token>`. Default: `/data/files`. |

Your devices, keys and certificate are stored in the `phecloud-data` volume. Back up this volume regularly;
`phecloud snapshot` writes a copy of the database.

## Host a software catalogue

Cloud Companion can host a software list for Catalogue, the store on Phorepoc OS phones.

1. In the web app, open **Catalogue**.
2. Create a catalogue. It can be public, or private with a secret token in its address.
3. Upload installation files (such as `.sisx`, `.apk`, `.exe`, `.deb`, `.AppImage` and `.zip`) with a name, version and
   description.

Cloud Companion publishes the catalogue as an `index.json` file in the same format as the official list. You can also add
other lists as sources, give each a priority, and have the server keep copies of their files.

To use a catalogue on a phone, add its address (shown in the web app) as a line in `c:\data\pheget\indexes.txt`. Set
`PHECLOUD_PUBLIC_URL` so that the addresses in the list are reachable from your phone. For details, see
[Catalogue](docs/catalogue.md).

## Set up the mail hub

To set up the hub, run:

```sh
sh deploy/hub/hub-init.sh
docker compose --profile hub up -d
```

The hub adds two containers: [Stalwart](https://stalw.art), a mail, calendar and contacts server, and
[Z-Push](https://z-push.org), which provides Exchange ActiveSync, the protocol most older phones use. Each device has
its own revocable password (`phecloud hub apppw add`). Phones that do not support modern TLS can use the tunnel or an
optional TLS 1.0 listener (`--profile hub-legacy`). For phone settings, see [Hub](docs/hub.md).

## Messaging

Cloud Companion routes messages between your devices and your services: SMS through your phones, SIP (your own Asterisk
with `docker compose --profile asterisk`, or a provider), Matrix with encryption, XMPP, IRC, Nextcloud Talk, Signal and
Telegram. You choose which address is routed where in **Connections → Messaging**.

Phones with a SIP or XMPP client, such as the Nokia N9, Symbian phones and softphones, can sign in and chat through
Cloud Companion. Set `PHECLOUD_SIP_LISTEN=:5060`, `PHECLOUD_XMPP_LISTEN=:5222` or both, and create a login for each
phone. For routing rules and phone settings, see [Messaging](docs/messaging.md).

<p align="center">
  <img src=".github/readme/chats.png" width="760" alt="The Chats page: four conversations on the left, and on the right a text conversation about a barbecue with the message box below">
  <br><sub>Chats: your phone's text messages in the browser, sent through your own phone (demo messages).</sub>
</p>

## Connect your other clouds

**Photos** shows your pictures in one timeline, newest first. It includes your Immich library and albums, and any folder
you mark with **Show in Photos**, on Cloud Companion or in another cloud. Your Immich albums also appear in **Files**.

Files from Nextcloud, Seafile or any WebDAV server (such as a NAS, ownCloud or a hosting provider) appear in **Files**,
one folder per account. You add these accounts in **Connections**. Nextcloud uses its own approval page, so your password
is not sent to Cloud Companion. These folders are read-only: you can open, play and download files on any device, and you
change them in the original service.

File managers and phones that support WebDAV (Dolphin, Nautilus, Windows, iOS Files, and Symbian and N9 apps) can open
Files at `/dav/` on your server with a phone login. TVs, consoles and media players on your home network can play your
music, videos and photos over DLNA after you turn it on. For details, see [Files and photos](docs/files.md).

## Security

Cloud Companion provides the following protections by default:

- There are no default passwords. Device keys, the TLS certificate and the key that encrypts your stored account
  passwords are generated on first use. Pairing codes work once and expire after 10 minutes.
- The web app listens only on the local machine. The phone port accepts only TLS 1.3 connections from paired devices,
  and a device's key is never sent over the network after pairing.
- The web app uses a strict Content Security Policy, passkeys with a recovery code, rate limits on pairing and sign-in,
  and signed requests for everything that manages the server.
- Each device gets only the data its list allows, and only a device that can manage Cloud Companion changes the server. See
  [What each device may do](docs/access.md).
- The Android stream requires a short-lived ticket that only a device with **Android** in its list can obtain. The Android container must
  run privileged, so keep it on an internal network.

You are responsible for the following:

- Use HTTPS for any access from other machines.
- Set `PHECLOUD_TRUSTED_PROXIES` to your reverse proxy's address only.
- Back up the data volume.
- If you expose the phone port to the internet, restrict it with a firewall to your phones' networks where possible.
- Review the licences of the optional containers, listed in `NOTICE`.

Report vulnerabilities privately, as described in `SECURITY.md`.

## Develop Cloud Companion

| Folder | Contents |
|---|---|
| `cmd/phecloud` | The server |
| `web/` | The web app |
| `client/` | The phone-side code |
| `android-client/` | The Android app |
| `deploy/` | The additional containers |

For how these components work together, see [How Cloud Companion works](docs/architecture.md).

- `go test -tags goolm ./...` runs the server tests. Every Go build requires the `goolm` tag (or
  `GOFLAGS=-tags=goolm`), which builds Matrix encryption in pure Go.
- The browser tests are in `web/test/`.
- `make -C client check` tests the phone-side code.
- `./gradlew :app:testDebugUnitTest :app:assembleRelease` in `android-client/` tests and builds the Android app. It
  needs the Android SDK, and the Etesian UI libraries: from GitHub Packages with `GITHUB_PACKAGES_TOKEN` set (a token
  with `read:packages`), or from a checkout of [android-ui](https://github.com/Etesian-design/android-ui) given with
  `-PuiDir=`.
- `npm install` installs the Git hooks that lint commit messages and type-check the web app.

## Acknowledgements

Cloud Companion is built on the work of many other projects and of the people who write, review, maintain, package and
document them. We are grateful to all of them. If Cloud Companion is useful to you, please consider supporting them as
well.

(`NOTICE` lists each one's licence.)

**Built into the server**
- Language and core: [Go](https://go.dev) and its [extended libraries](https://pkg.go.dev/golang.org/x) (crypto, net, sync, sys, text, exp)
- Messaging:
  [gotd/td](https://github.com/gotd/td) with [ige](https://github.com/gotd/ige), [neo](https://github.com/gotd/neo) and [log](https://github.com/gotd/log) (Telegram);
  [mautrix-go](https://github.com/mautrix/go) and [go.mau.fi/util](https://github.com/mautrix/go-util) (Matrix);
  [mellium xmpp](https://mellium.im/xmpp), [sasl](https://mellium.im/sasl), [xmlstream](https://mellium.im/xmlstream) and [reader](https://mellium.im/reader) (XMPP);
  [ergochat/irc-go](https://github.com/ergochat/irc-go) (IRC);
  [sipgo](https://github.com/emiago/sipgo) and [icholy/digest](https://github.com/icholy/digest) (SIP);
  [rsc.io/qr](https://github.com/rsc/qr) (QR codes)
- Mail: [go-imap](https://github.com/emersion/go-imap), [go-message](https://github.com/emersion/go-message), [go-sasl](https://github.com/emersion/go-sasl)
- Sign-in and security: [go-webauthn](https://github.com/go-webauthn/webauthn) and [x](https://github.com/go-webauthn/x),
  [golang-jwt](https://github.com/golang-jwt/jwt), [go-tpm](https://github.com/google/go-tpm),
  [edwards25519](https://github.com/FiloSottile/edwards25519), [uTLS](https://github.com/refraction-networking/utls),
  [bluemonday](https://github.com/microcosm-cc/bluemonday) with [douceur](https://github.com/aymerick/douceur) and [gorilla/css](https://github.com/gorilla/css)
- Databases: [modernc.org/sqlite](https://gitlab.com/cznic/sqlite) with [libc](https://gitlab.com/cznic/libc), [memory](https://gitlab.com/cznic/memory)
  and [mathutil](https://gitlab.com/cznic/mathutil), [bigfft](https://github.com/remyoudompheng/bigfft);
  [pgx](https://github.com/jackc/pgx), [puddle](https://github.com/jackc/puddle), [pgpassfile](https://github.com/jackc/pgpassfile),
  [pgservicefile](https://github.com/jackc/pgservicefile); [go-sql-driver/mysql](https://github.com/go-sql-driver/mysql)
- Web and browser: [coder/websocket](https://github.com/coder/websocket); [gobwas ws](https://github.com/gobwas/ws),
  [httphead](https://github.com/gobwas/httphead) and [pool](https://github.com/gobwas/pool)
- Encoding, compression and tools: [fxamacker/cbor](https://github.com/fxamacker/cbor), [x448/float16](https://github.com/x448/float16),
  [go-faster jx](https://github.com/go-faster/jx), [errors](https://github.com/go-faster/errors) and [xor](https://github.com/go-faster/xor),
  [segmentio/asm](https://github.com/segmentio/asm), [klauspost/compress](https://github.com/klauspost/compress),
  [brotli](https://github.com/andybalholm/brotli), [xxhash](https://github.com/cespare/xxhash), [easyjson](https://github.com/mailru/easyjson),
  [intern](https://github.com/josharian/intern), [msgp](https://github.com/tinylib/msgp) with [fwd](https://github.com/philhofer/fwd),
  [gjson](https://github.com/tidwall/gjson), [sjson](https://github.com/tidwall/sjson), [match](https://github.com/tidwall/match),
  [pretty](https://github.com/tidwall/pretty), [mapstructure](https://github.com/go-viper/mapstructure), [go-yaml](https://github.com/yaml/go-yaml),
  [google/uuid](https://github.com/google/uuid), [go-humanize](https://github.com/dustin/go-humanize),
  [backoff](https://github.com/cenkalti/backoff), [zerolog](https://github.com/rs/zerolog),
  [go-colorable](https://github.com/mattn/go-colorable), [go-isatty](https://github.com/mattn/go-isatty),
  [goid](https://github.com/petermattis/goid), [uber-go/atomic](https://github.com/uber-go/atomic),
  [multierr](https://github.com/uber-go/multierr), [OpenTelemetry Go](https://github.com/open-telemetry/opentelemetry-go)

**The web app**
[Vue](https://vuejs.org), [Vue Router](https://router.vuejs.org), the [Etesian Design Language](https://etesian-design.com) packages (the desktop, windows and components), [Quasar](https://quasar.dev) and [Quasar extras](https://github.com/quasarframework/quasar/tree/dev/extras)
(with Google's [Material Symbols](https://github.com/google/material-design-icons)), [Fira Sans](https://github.com/mozilla/Fira) via
[Fontsource](https://fontsource.org), [noble-hashes](https://github.com/paulmillr/noble-hashes), [cbor-x](https://github.com/kriszyp/cbor-x),
[Vite](https://vite.dev), [TypeScript](https://www.typescriptlang.org) and [vue-tsc](https://github.com/vuejs/language-tools), and
[Playwright](https://playwright.dev) for the browser tests.

**The phone client**
[Mbed TLS](https://github.com/Mbed-TLS/mbedtls), [libpng](http://www.libpng.org/pub/png/libpng.html) and [libjpeg-turbo](https://libjpeg-turbo.org).

**The containers the compose files run**
- [Stalwart Mail Server](https://stalw.art), [Z-Push](https://github.com/Z-Hub/Z-Push), [Radicale](https://radicale.org),
  [Asterisk](https://www.asterisk.org) (packaged by [Alpine Linux](https://alpinelinux.org)),
  [signal-cli-rest-api](https://github.com/bbernhard/signal-cli-rest-api) and [signal-cli](https://github.com/AsamK/signal-cli)
- [Caddy](https://caddyserver.com), [Traefik](https://traefik.io), [PostgreSQL](https://www.postgresql.org), [MariaDB](https://mariadb.org),
  [docker-socket-proxy](https://github.com/Tecnativa/docker-socket-proxy), [nginx](https://nginx.org), [PHP](https://www.php.net),
  [Docker](https://www.docker.com)
- Android: [Redroid](https://github.com/remote-android/redroid-doc), the [Android Open Source Project](https://source.android.com)
  and its SDK tools, [Gradle](https://gradle.org), [Eclipse Temurin](https://adoptium.net) and [scrcpy](https://github.com/Genymobile/scrcpy)
- The base systems under all of them: [Debian](https://www.debian.org), [Alpine Linux](https://alpinelinux.org), [Node.js](https://nodejs.org),
  [OpenSSL](https://www.openssl.org) and [fontTools](https://github.com/fonttools/fonttools)

**The boards**
[Raspberry Pi OS](https://www.raspberrypi.com/software/) and [pi-gen](https://github.com/RPi-Distro/pi-gen) for the board image,
[Docker Engine](https://docs.docker.com/engine/) with [Compose](https://github.com/docker/compose), [NetworkManager](https://networkmanager.dev)
with [dnsmasq](https://thekelleys.org.uk/dnsmasq/doc.html) for the setup hotspot, [Avahi](https://avahi.org) for `cloud-companion.local`,
[systemd](https://systemd.io), [restic](https://restic.net) for backups (and its [REST server](https://github.com/restic/rest-server) in the tests), and [QEMU](https://www.qemu.org) with [binfmt](https://github.com/tonistiigi/binfmt) for building it on x86.

**The servers the tests run against**
[Conduit](https://conduit.rs) (Matrix), [Prosody](https://prosody.im) (XMPP), [Ergo](https://ergo.chat) (IRC),
[Nextcloud](https://nextcloud.com) and [Nextcloud Talk](https://github.com/nextcloud/spreed), [Seafile](https://www.seafile.com) (with
[Redis](https://redis.io) beside it), [Immich](https://immich.app) (with [Valkey](https://valkey.io), and PostgreSQL with
[VectorChord](https://github.com/tensorchord/VectorChord) and [pgvecto.rs](https://github.com/tensorchord/pgvecto.rs)), [curl](https://curl.se),
[rclone](https://rclone.org), [async-upnp-client](https://github.com/StevenLooman/async_upnp_client)
with [Python](https://www.python.org), and [slixmpp](https://codeberg.org/poezio/slixmpp).

## Licensing

This is Phorepoc code, licensed under the [GNU Affero General Public License, version 3 only](LICENSE) (`AGPL-3.0-only`), with the [additional terms](ADDITIONAL-TERMS.md) its section 7 allows: keep the attribution "Phorepoc, founded by Kyriakos Bompotis" and the legal notices (also where your version shows notices, such as an About screen), and no rights to the Phorepoc names and logos ([TRADEMARKS.md](TRADEMARKS.md)). If you run a modified version for users over a network, AGPL section 13 asks you to offer them its source.

The third-party modules built in keep their own licences, and the optional containers the compose files can start are separate programs under their own licences; `NOTICE` lists them.

Phorepoc is dual-licensed. Commercial licences or licence exceptions (for example to ship it inside a closed product without the AGPL obligations) are available on request from the founder, Kyriakos Bompotis.

Contributions are welcome; see [CONTRIBUTING.md](CONTRIBUTING.md) for the licence grant they need.
