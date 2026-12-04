# Messaging: connections, rules and fronts

Cloud Companion passes messages between your devices and the chat services you use. It is not a chat service of its own. Three
ideas make it work:

- A **connection** is one service account: SMS through your phones ([sms.md](sms.md)), your own SIP devices, a SIP service
  (your Asterisk or a provider), Matrix, XMPP, IRC, Nextcloud Talk, Signal or Telegram.
- **Rules** say which connection an address goes to.
- A **front** lets your devices join in. The **SIP front** is for phones with a SIP client (the Nokia N9, Symbian, softphones).
  The **XMPP front** is for phones with a Jabber chat app. Both use the same logins.

## Rules
Open Connections → **Messaging** in the web app.

- Rules are tried in order, and the first match wins. A rule matches **phone numbers**, or addresses **starting with** a prefix
  you pick (`signal.`, `home.`). The prefix is removed before the connection sees the address.
- For SMS, a rule can name the phone to send through. Without that, the phone that already has the conversation sends it, or else
  the phone that synced last.
- **With no rule**, a phone number goes out as SMS, and a login name goes to that device.
- **Replies go back the way they came.** A message from a connection reaches you from an address that routes back to it.
- **Who gets what**: for each connection, choose the logins that receive its messages. Choose none and every login gets them.

| Your device writes to | With these rules | Goes to |
|---|---|---|
| `+491715550100` | none | SMS through the phone that has that conversation |
| `e7` | none | your device with the login `e7` |
| `signal.+491715550100` | `starting with signal.` → Signal | Signal, to +491715550100 |
| `+491715550100` | `phone numbers` → Signal | Signal instead of SMS |

API (owner only): `GET/PUT /phe/routing`, `POST /phe/sip/logins {name}`, `POST /phe/sip/logins/remove {name}`.

## Adding a connection
Every service below is added the same way: Connections → **Add an account**, pick the kind, fill in the fields, press **Test**,
then **Add**. Give each account a prefix rule (for example `starting with mx.` → your Matrix account) so you can write to it.

Messages sent before an account was added are not passed on.

### SIP service (Asterisk or a provider)
Give the server, your user name and your password there. Cloud Companion signs in like a phone and renews the sign-in every
5 minutes. A problem shows on the account.

- With a rule `pbx.` → the service, a message from extension 201 reaches you from `pbx.201`, and your reply goes back through
  the service.
- Only the service's own addresses may deliver messages. Everything else is refused.
- Messages arrive on the port in **Messages arrive on** (default `:5070`, one port per SIP service account). The service must be
  able to reach it. Inside Docker Compose it can. A provider on the internet needs a public address and a forwarded port, plus the
  **contact** setting if that address is different.

#### Your own Asterisk
Asterisk gives you your own phone extensions: desk phones, softphones, the N9 as a plain SIP phone, and calls between them. Start it
with the `asterisk` profile:

```sh
PHECLOUD_ASTERISK_SECRET=<a password> docker compose --profile asterisk up -d --build
```

The first start writes a setup into the `asterisk-etc` volume, which is yours to edit. It has an account `cloud-companion` (with
the password above) and extensions 201 and 202. To see their passwords, run
`docker compose exec asterisk grep password= /etc/asterisk/pjsip.conf`.

Then add a SIP service account: server `asterisk`, user `cloud-companion`, that password, and a rule such as `starting with pbx.`.

| Setting | Default | |
|---|---|---|
| `PHECLOUD_ASTERISK_PORT` | `5062` | the port phones sign in at (5060 is Cloud Companion's SIP front) |
| `PHECLOUD_ASTERISK_BIND` | `127.0.0.1` | set `0.0.0.0` for phones on your network |
| `PHECLOUD_ASTERISK_PUBLIC` | | this machine's address on your network; calls need it |
| `PHECLOUD_ASTERISK_PHONE_201`, `_202` | random | the extensions' passwords on the first start |

A message to an extension goes to that extension. A message to `cloud-companion` goes to Cloud Companion and through your rules.
Calls ring the extension (audio on UDP ports 10000-10099). To add an extension, copy a 201 block in `pjsip.conf`, then run
`docker compose exec asterisk asterisk -rx "module reload res_pjsip.so"`.

### Matrix
Give the homeserver (`https://matrix.example.org`), your user (`@you:example.org`, or just the name on that homeserver) and your
password. Cloud Companion signs in as a device of its own, with **end-to-end encryption**. Your other Matrix apps may ask you to
verify it. Its keys are kept in `matrix-<account>.db` in the data folder. It joins the chats you are invited to.

- **Direct chats** come from `bob` (someone on your homeserver) or `bob=other.org` (anyone else; a SIP phone cannot type `:`).
  With the rule `mx.`, write to `mx.bob`. If you have no chat with that person yet, an encrypted one is made. Unknown names are
  refused.
- **Rooms** come from `!roomid=example.org`, named "sender (room name)". Replies go to the room.
- Pictures and files arrive as a line naming them.

### XMPP (Jabber)
Give your address (`you@example.org`) and password. Fill in the server only if it can't be found from the address. Tick "accept a
certificate that cannot be checked" only for your own server with a self-made certificate. TLS is always required.

Cloud Companion signs in as one more device of your account and stays online.

- People come from `bob` (your server) or `bob=other.org` (anyone else; a SIP phone cannot type `@`), with the name from your
  contact list. With the rule `xm.`, write to `xm.bob`.
- Messages the server kept while Cloud Companion was offline arrive when it is back.
- **Group chats**: list the ones to join (`team@conference.example.org`, comma separated) and, if you like, your name there.
  The default is the first part of your address, with `_` added if it's taken. Join group chats that already exist. A group chat
  comes from `#team` (or `#team=conference.example.org` if two share a name), with lines named "Bob (team)". Replies go to the
  group. Your own lines, the topic and private messages through the group are not passed on.

### IRC
Give the server (`irc.libera.chat` uses TLS on port 6697; or `host:port`), your nick, and your account password if you have one.
Tick "the password is the server's" for a bouncer such as ZNC. List channels to join, comma separated. Cloud Companion stays
connected and reconnects after a drop.

- Private messages come from the nick (`bob`). With the rule `irc.`, write to `irc.bob`.
- From a channel, only lines that mention you are passed on, named "bob (#team)". Tick "pass on every channel line" to get all
  of them. Reply with `irc.#team` (a SIP phone may need `%23` for `#`).
- Long messages are split into several lines. `/me` lines arrive as `* bob waves`.

### Nextcloud Talk
Give your Nextcloud's address, your user name and an app password (Nextcloud → Settings → Security → Create new app password).
Cloud Companion checks your conversations every 5 seconds.

- One-to-one chats come from the user ID (`bob`). With the rule `nc.`, write to `nc.bob`. A new chat is made if needed; unknown
  users are refused.
- Group conversations come from `#token` (the code in the conversation's link), named "Bob (Team)". Replies go to the group.
  Mentions and files arrive written out (`@Bob`, `[file: plan.pdf]`).
- Your own messages from other Talk apps, system lines and bots are not passed on.

### Signal
Signal has no API for other apps, so Cloud Companion uses
[signal-cli-rest-api](https://github.com/bbernhard/signal-cli-rest-api). It links to your account as one more device, like
Signal Desktop.

1. Run `docker compose --profile signal up -d`. This starts `signal-cli` with no ports open to the outside, because its API has
   no login. Its keys are kept in the `signal-cli-config` volume.
2. Add a **Signal** account and press **Link this device**. On your phone, open Signal → Settings → Linked devices → Link a new
   device, and scan the code.
3. Give your number (`+306912345678`), then Test and Add.

- People come from their number (or account ID if they hide it). Numbers go out as SMS unless a rule says otherwise, so add a
  rule like `sig.` and write to `sig.+306912345678`.
- Groups come from their ID (`group.…`), named "Bob (Team)". Replies go to the group.
- Pictures and files arrive as a line naming them. Read receipts, typing, reactions and messages you send from other devices
  are not passed on.
- Signal unlinks devices it hasn't seen for about 30 days, so keep the profile running.

### Telegram
Cloud Companion signs in to Telegram as one more device of your account, like Telegram Desktop. No bot is needed.

1. On [my.telegram.org](https://my.telegram.org) → API development tools, make an app. Copy its **API ID** and **API hash**.
2. Add a **Telegram** account, enter both, and press **Sign in with a QR code**. On your phone, open Telegram → Settings →
   Devices → Link Desktop Device, and scan the code. If you have a two-step password, you'll be asked for it.
3. When it says "Signed in as …", press Test and Add.

- Ending the session on your phone (Settings → Devices) stops the account. Sign in again to fix it.
- People come from their username, or `u<ID>` if they have none. Groups come from `g<ID>` and supergroups from `c<ID>`, named
  "Bob (Team)". You can also write to a contact's `+<number>`. With the rule `tg.`, write to `tg.bob_b`.
- Channels and messages you send from other devices are not passed on. Pictures, voice and files arrive as a line naming them.

API (owner only): `POST /phe/telegram/login {api_id, api_hash}` → `{id}`; `GET /phe/telegram/login?id=` → the state (`waiting`
with a QR image, `password`, `done`, or `failed`); `POST /phe/telegram/login/password {id, password}`.

## Logins for your devices
Each device gets its own login. Make one in Connections → Messaging, or on the command line:

```sh
phecloud sip add n9      # prints the password once
phecloud sip list
phecloud sip rm n9       # also drops messages waiting only for it
```

A login is 1 to 32 characters from `a-z 0-9 . _ -`. Names of only digits are refused, because those are phone numbers. A new
login gets messages that arrive after it was made.

## The SIP front
Set `PHECLOUD_SIP_LISTEN=:5060` (UDP and TCP). Docker Compose opens the port on 127.0.0.1 only. Set `PHECLOUD_SIP_BIND=0.0.0.0`
for phones on your network. SIP is not encrypted, so use it only on a network you trust or over a VPN.

| Phone setting | |
|---|---|
| User / SIP address | `n9@<server address>` |
| Password | the login's password |
| Registrar / proxy | `<server address>:5060`, UDP or TCP |
| Realm (if asked) | `cloud-companion` |

The front handles text messages, not calls. Messages wait, in order, for a device that is offline. A message to an address no
rule knows is refused. One to a connection that can't send right now (say, SMS with no phone online) gets an error back.

## The XMPP front
Set `PHECLOUD_XMPP_LISTEN=:5222`. Docker Compose opens the port on 127.0.0.1 only. Set `PHECLOUD_XMPP_BIND=0.0.0.0` for phones on
your network. It uses the same logins as the SIP front.

It is a small chat server just for your logins. Every address is a contact at `cloud-companion`:

- `+306912345678@cloud-companion` sends an SMS;
- `xm.bob@cloud-companion` goes wherever your `xm.` rule points;
- `e7@cloud-companion` reaches your other device.

Messages arrive from those same contacts, with the sender's name, so replying just works. There is no contact list to keep.
Characters an XMPP name can't hold are escaped (`bob@other.org` becomes `bob\40other.org`).

TLS is required. The front has its own certificate (`legacy.crt` in the data folder, made on first start; the log prints its
fingerprint). To work with old phones it also accepts TLS 1.0, which is weaker, so keep it on a network you trust or a VPN.

| Phone setting (N9: Settings → Accounts → Jabber → Advanced) | |
|---|---|
| Address / user name | `n9@cloud-companion` |
| Password | the login's password |
| Server | `<server address>` |
| Port | `5222` |
| Encryption | required; ignore certificate errors (compare the fingerprint if you can) |

Messages wait, in order, for a device that is offline. A login signed in on two devices gets them on both. Group chats and file
transfers are not supported on the front.

## Building from source
Builds need the tag `goolm` (`go build -tags goolm`, or `GOFLAGS=-tags=goolm`) for Matrix encryption.
