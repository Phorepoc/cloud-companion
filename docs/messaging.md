# Messaging

Cloud Companion relays messages between your devices and the chat services you use. It does not provide a chat service of
its own. Messaging is built from three parts:

- **Connections.** A connection is one account on a service: SMS through your phones (see [SMS](sms.md)), your own SIP
  devices, a SIP service such as Asterisk or a provider, Matrix, XMPP, IRC, Nextcloud Talk, Signal or Telegram.
- **Rules.** Rules decide which connection receives a message, based on the address you write to.
- **Fronts.** A front is the service your devices sign in to. The **SIP front** serves phones with a SIP client, such as the
  Nokia N9, Symbian phones and softphones. The **XMPP front** serves phones with a Jabber client. Both fronts use the same
  logins.

## Set up rules

To manage rules, open **Connections → Messaging** in the web app.

- Rules are checked in order, and the first matching rule applies. A rule matches either **phone numbers** or addresses
  **starting with** a prefix you choose, such as `signal.` or `home.`. The prefix is removed before the address is passed to
  the connection.
- An SMS rule can name the phone that sends the message. If it does not, the phone that already has the conversation sends
  it; if no phone has the conversation, the phone that synced most recently sends it.
- If no rule matches, a phone number is sent as SMS, and a login name is delivered to the device with that login.
- Replies return through the connection they came from. A message from a connection reaches you from an address that routes
  back to the same connection.
- For each connection, you can choose which logins receive its messages. If you choose none, every login receives them.

| Your device writes to | Rule | Result |
|---|---|---|
| `+491715550100` | None | SMS through the phone that has the conversation |
| `e7` | None | Delivered to your device with the login `e7` |
| `agent.ada` | None | Your [agent](agents.md#write-from-a-phones-own-messaging) Ada answers, for the logins you choose |
| `signal.+491715550100` | **Starting with** `signal.` → Signal | Signal message to +491715550100 |
| `+491715550100` | **Phone numbers** → Signal | Signal message instead of SMS |

### API reference

These calls are available to the owner only.

| Method and path | Description |
|---|---|
| `GET /phe/routing`, `PUT /phe/routing` | Read or replace the rules. |
| `POST /phe/sip/logins` | Create a login. Body: `{name}`. |
| `POST /phe/sip/logins/remove` | Remove a login. Body: `{name}`. |

<p align="center">
  <img src="images/messaging.png" width="720" alt="The Messaging section of Settings → Connections, with phone logins, rules and who receives incoming messages">
  <br><sub>The **Messaging** section of **Settings → Connections**.</sub>
</p>

## Add a connection

1. Open **Connections → Add an account**.
2. Select the type of account, and complete the fields described in the sections below.
3. Select **Test**, then **Add**.
4. Create a prefix rule for the account so that you can write to it, for example **Starting with** `mx.` → your Matrix
   account.

Messages sent before you add an account are not relayed.

### SIP service (Asterisk or a provider)

Enter the server, your user name and your password for the service. Cloud Companion registers with the service as a phone
and renews the registration every 5 minutes. Registration problems are shown on the account.

- With the rule `pbx.` → the service, a message from extension 201 reaches you from `pbx.201`, and your reply is sent back
  through the service.
- Messages are accepted only from the service's own addresses. All other senders are refused.
- Messages arrive on the port set in **Messages arrive on**. Default: `:5070`. Each SIP service account needs its own port,
  and the service must be able to reach it. Within Docker Compose this works without further setup. A provider on the
  internet needs a public address and a forwarded port, and the **contact** setting if the public address differs from the
  server's own.

#### Run your own Asterisk

Asterisk provides your own phone extensions for desk phones, softphones and the N9 as a standard SIP phone, including calls
between them.

1. Start Asterisk with the `asterisk` profile:

   ```sh
   PHECLOUD_ASTERISK_SECRET=<a password> docker compose --profile asterisk up -d --build
   ```

   On first start, Asterisk writes its configuration to the `asterisk-etc` volume, which you can edit. The configuration
   contains the account `cloud-companion`, with the password you set, and extensions 201 and 202.
2. To view the extension passwords, run:

   ```sh
   docker compose exec asterisk grep password= /etc/asterisk/pjsip.conf
   ```

3. Add a SIP service account with the server `asterisk`, the user `cloud-companion` and the password from step 1, and
   create a rule such as **Starting with** `pbx.`.

| Variable | Description |
|---|---|
| `PHECLOUD_ASTERISK_PORT` | Port that phones register on. Port 5060 is used by the Cloud Companion SIP front. Default: `5062`. |
| `PHECLOUD_ASTERISK_BIND` | Address to listen on. Set `0.0.0.0` for phones on your network. Default: `127.0.0.1`. |
| `PHECLOUD_ASTERISK_PUBLIC` | The server's address on your network. Required for calls. |
| `PHECLOUD_ASTERISK_PHONE_201`, `PHECLOUD_ASTERISK_PHONE_202` | Extension passwords set on first start. Default: random. |

A message to an extension is delivered to that extension. A message to `cloud-companion` is delivered to Cloud Companion and
routed by your rules. Calls ring the extension, with audio on UDP ports 10000–10099.

To add an extension:

1. Copy the block for extension 201 in `pjsip.conf` and change it for the new extension.
2. Run:

   ```sh
   docker compose exec asterisk asterisk -rx "module reload res_pjsip.so"
   ```

### Matrix

Enter the homeserver (`https://matrix.example.org`), your user (`@you:example.org`, or only the name on that homeserver) and
your password. Cloud Companion signs in as a separate device with end-to-end encryption, and your other Matrix apps may ask
you to verify it. Its keys are stored in `matrix-<account>.db` in the data folder. It joins the chats you are invited to.

- Direct chats come from `bob` for someone on your homeserver, or `bob=other.org` for anyone else, because a SIP phone cannot
  type `:`. With the rule `mx.`, write to `mx.bob`. If you have no chat with that person, an encrypted chat is created.
  Unknown names are refused.
- Rooms come from `!roomid=example.org`, with the sender shown as "sender (room name)". Replies go to the room.
- Pictures and files arrive as a line that names them.

### XMPP

Enter your address (`you@example.org`) and password. Enter the server only if it cannot be found from the address. Select
**accept a certificate that cannot be checked** only for your own server with a self-signed certificate. TLS is always
required.

Cloud Companion signs in as an additional device on your account and stays online.

- Contacts come from `bob` for someone on your server, or `bob=other.org` for anyone else, because a SIP phone cannot type
  `@`. The name from your contact list is shown. With the rule `xm.`, write to `xm.bob`.
- Messages that the server stored while Cloud Companion was offline arrive when it reconnects.
- **Group chats.** Enter the group chats to join (`team@conference.example.org`, separated by commas) and, optionally, your
  nickname. Default nickname: the first part of your address, with `_` added if it is taken. Only existing group chats can be
  joined. A group chat comes from `#team`, or `#team=conference.example.org` if two group chats share a name, and lines are
  shown as "Bob (team)". Replies go to the group. Your own lines, topic changes and private messages through the group are not
  relayed.

### IRC

Enter the server (`irc.libera.chat`, which uses TLS on port 6697, or `host:port`), your nickname and, if you have one, your
account password. For a bouncer such as ZNC, select **the password is the server's**. Enter the channels to join, separated
by commas. Cloud Companion stays connected and reconnects automatically after a disconnection.

- Private messages come from the sender's nickname (`bob`). With the rule `irc.`, write to `irc.bob`.
- From a channel, only lines that mention you are relayed, shown as "bob (#team)". To relay every line, select **pass on
  every channel line**. To reply, write to `irc.#team`; a SIP phone may need `%23` in place of `#`.
- Long messages are split into several lines. `/me` lines arrive as `* bob waves`.

### Nextcloud Talk

Enter your Nextcloud address, your user name and an app password. To create an app password in Nextcloud, open **Settings →
Security → Create new app password**. Cloud Companion checks your conversations every 5 seconds.

- One-to-one chats come from the user ID (`bob`). With the rule `nc.`, write to `nc.bob`. A new chat is created if needed;
  unknown users are refused.
- Group conversations come from `#token`, where the token is the code in the conversation's link, and lines are shown as
  "Bob (Team)". Replies go to the group. Mentions and files arrive as text (`@Bob`, `[file: plan.pdf]`).
- Messages you send from other Talk apps, system messages and bot messages are not relayed.

### Signal

Cloud Companion connects to Signal through
[signal-cli-rest-api](https://github.com/bbernhard/signal-cli-rest-api), which links to your account as an additional
device, in the same way as Signal Desktop.

1. Run:

   ```sh
   docker compose --profile signal up -d
   ```

   This starts `signal-cli` with no ports open to the outside, because its API has no authentication. Its keys are stored
   in the `signal-cli-config` volume.
2. Add a **Signal** account and select **Link this device**.
3. On your phone, open **Signal → Settings → Linked devices → Link a new device**, and scan the code.
4. Enter your number (`+306912345678`), then select **Test** and **Add**.

- Contacts come from their number, or from their account ID if they hide their number. Phone numbers are sent as SMS unless
  a rule says otherwise, so create a rule such as `sig.` and write to `sig.+306912345678`.
- Groups come from their ID (`group.…`), and lines are shown as "Bob (Team)". Replies go to the group.
- Pictures and files arrive as a line that names them. Read receipts, typing indicators, reactions and messages you send from
  other devices are not relayed.
- Signal unlinks devices that have been inactive for about 30 days. Keep the `signal` profile running.

### Telegram

Cloud Companion signs in to Telegram as an additional device on your account, in the same way as Telegram Desktop. A bot is
not required.

1. On [my.telegram.org](https://my.telegram.org), open **API development tools** and create an app. Copy its **API ID** and
   **API hash**.
2. Add a **Telegram** account, enter both values, and select **Sign in with a QR code**.
3. On your phone, open **Telegram → Settings → Devices → Link Desktop Device**, and scan the code. If your account has a
   two-step verification password, enter it when asked.
4. When **Signed in as …** appears, select **Test**, then **Add**.

- If you end the session on your phone (**Settings → Devices**), the account stops working. Sign in again to restore it.
- Contacts come from their username, or `u<ID>` if they have none. Groups come from `g<ID>` and supergroups from `c<ID>`,
  and lines are shown as "Bob (Team)". You can also write to a contact's `+<number>`. With the rule `tg.`, write to
  `tg.bob_b`.
- Channels and messages you send from other devices are not relayed. Pictures, voice messages and files arrive as a line
  that names them.

These calls are available to the owner only.

| Method and path | Description |
|---|---|
| `POST /phe/telegram/login` | Start a sign-in. Body: `{api_id, api_hash}`. Returns `{id}`. |
| `GET /phe/telegram/login?id=` | Return the sign-in state: `waiting` with a QR image, `password`, `done` or `failed`. |
| `POST /phe/telegram/login/password` | Submit the two-step verification password. Body: `{id, password}`. |

## Create logins for your devices

Each device needs its own login. To create one, open **Connections → Messaging**, or use the command line:

```sh
phecloud sip add n9      # prints the password once
phecloud sip list
phecloud sip rm n9       # also deletes messages waiting only for this login
```

A login name has 1 to 32 characters from `a-z 0-9 . _ -`. Names made only of digits are refused, because they are treated as
phone numbers. A new login receives only messages that arrive after it is created.

## Set up the SIP front

1. Set `PHECLOUD_SIP_LISTEN=:5060`. The front listens on UDP and TCP.
2. Docker Compose publishes the port on 127.0.0.1 only. For phones on your network, set `PHECLOUD_SIP_BIND=0.0.0.0`.
3. On the phone, enter the settings below.

SIP traffic is not encrypted. Use the SIP front only on a trusted network or over a VPN.

| Phone setting | Value |
|---|---|
| User or SIP address | `n9@<server address>` |
| Password | The login's password |
| Registrar or proxy | `<server address>:5060`, UDP or TCP |
| Realm, if requested | `cloud-companion` |

The SIP front handles text messages only, not calls. Messages for an offline device are held, in order, until it connects.
A message to an address that no rule matches is refused. A message to a connection that cannot send at that moment, such as
SMS with no phone online, returns an error.

## Set up the XMPP front

1. Set `PHECLOUD_XMPP_LISTEN=:5222`.
2. Docker Compose publishes the port on 127.0.0.1 only. For phones on your network, set `PHECLOUD_XMPP_BIND=0.0.0.0`.
3. On the phone, enter the settings below. The XMPP front uses the same logins as the SIP front.

The XMPP front is a small chat server for your logins only. Every address is a contact at `cloud-companion`:

- `+306912345678@cloud-companion` sends an SMS.
- `xm.bob@cloud-companion` is routed by your `xm.` rule.
- `e7@cloud-companion` reaches your other device.

Messages arrive from the same contacts, with the sender's name, so you can reply directly. You do not need to maintain a
contact list. Characters that are not allowed in an XMPP name are escaped; for example, `bob@other.org` becomes
`bob\40other.org`.

TLS is required. The front uses its own certificate, `legacy.crt` in the data folder, which is created on first start; its
fingerprint is printed in the log. For compatibility with older phones, the front also accepts TLS 1.0, which is less
secure. Use it only on a trusted network or over a VPN.

| Phone setting (on the N9: **Settings → Accounts → Jabber → Advanced**) | Value |
|---|---|
| Address or user name | `n9@cloud-companion` |
| Password | The login's password |
| Server | `<server address>` |
| Port | `5222` |
| Encryption | Required. Ignore certificate errors, and compare the fingerprint if possible. |

Messages for an offline device are held, in order, until it connects. A login signed in on two devices receives messages on
both. Group chats and file transfers are not supported on the XMPP front.

## Build from source

Matrix encryption requires the build tag `goolm`. Build with `go build -tags goolm`, or set `GOFLAGS=-tags=goolm`.
