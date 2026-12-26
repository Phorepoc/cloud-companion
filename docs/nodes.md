# Nodes and events

Every paired device uses the same API: CBOR frames on the WebSocket `/ws` (or on the TLS phone port), and the REST routes
under `/phe/`. Each device has two roles:

- **Client.** The device syncs data, such as SMS, chats, contacts, calendars, files, music and feeds, and is notified when
  that data changes.
- **Node.** Other devices can use the device, for example to send an SMS through a phone or to play music on it.

Each device decides what it allows in its own settings; on an Etesian phone, open **Settings → Accounts → Cloud Companion**.
The device announces what it allows. The owner sets what each device gets in
**Settings → Devices** (see [What each device may do](access.md)). The server routes only what both allow and never extends it, and the device still
refuses anything it did not allow.

## Frames

| Frame | Direction | Fields |
|---|---|---|
| `node` | Device to server | `caps` (commands other devices may run on this device), `sync` (topics to push), `info` (model, operating system and similar details) |
| `nodes` | Device to server | None |
| `nodelist` | Server to device | `list`: `dev`, `name`, `online`, `self`, `caps`, `sync`, `info`, `seen` |
| `access` | Server to device | `manage`, `access`: what this device may do, sent when it changes. The `welcome` frame has the same fields. |
| `event` | Server to device | `topic`, `kind`, `data` |
| `cmd` | Device to server | `id` (chosen by the sender), `to`, `cap`, `args` |
| `cmd` | Server to device | `id` (chosen by the server), `from`, `from_name`, `cap`, `args` |
| `cmdres` | Both directions | `id`, `ok`, `err`, `data` |
| `beat` | Device to server | `every` (seconds between beats; 0 stops them), or `ack` to answer a beat |
| `beat` | Server to device | None |

Send `node` after `hello`, and again whenever the user changes what the device allows. Names are lower case, in the form
`topic` or `topic.action`, with letters, digits, `.` and `-`, and at most 40 characters.

- `nodes` lists the devices the sender may reach. A device with **Other devices** in its list sees every device; any other device sees only
  itself. What a device last announced is kept while it is offline.
- `cmd` reaches the target only if the target is connected and has announced that capability. Otherwise, the sender
  immediately receives a `cmdres` with `err`. The sender needs **Other devices**, and both ends need the kind that the
  command is about. If the target does not
  answer within 30 seconds, the sender receives `err: "no answer from the device"`, and any later result is discarded.
- `event` is sent to the connected devices that announced the topic. When a device announces what it allows, every device
  receives the event `nodes`/`changed`.

## Staying connected

A device that stays connected while nobody uses it, such as a phone that waits for notifications, sends `beat` with `every`.
The server then sends an empty `beat` at that interval, between 20 seconds and 30 minutes, and the device answers each with
`beat{ack: true}`. Beats keep routers, mobile networks and proxies from dropping the connection as idle, and a sleeping phone
needs no timer of its own for them. If a beat is still unanswered when the next one is due, the server closes the
connection. A server that supports this lists `beat` in the `features` of its `welcome` frame.

After a gap, a device asks for what it missed: `smshistory` and the chat operations `list` and `thread` page by `seq`, and
the hub operation `mail.unread` lists the unread messages of every inbox, newest first, at most 50.

## Topics and commands

| Topic | Kind | Data | Sent when |
|---|---|---|---|
| `sms` | `pending` | `id` | An SMS was queued for this phone to send. The phone should sync. |
| `sms` | `new` | `count`, `dev` | A phone uploaded new messages. |
| `nodes` | `changed` | `dev` | A device announced what it allows. |
| `contacts` | `changed` | None | A device saved or deleted a contact (`hub` frames). Devices that keep a copy of the address book fetch it again. |
| `calendar` | `changed` | None | A device saved or deleted an event. |
| `media.play` | `play` | `from`, `name`, `paths`, `index` | Music was sent to this device with `POST /phe/music/cast` while it was connected and allowed it. The device plays it immediately. `from` is the sending device and `name` is its name. |
| `media.play` | `control` | `from`, `op` | `POST /phe/music/control` was called. The device applies `pause`, `resume`, `next`, `prev` or `stop` to what it is playing. |
| `mail` | `changed` | None | The unread mail of the inboxes changed: a message arrived, or one was read, moved or deleted on any device or in a mail app. The server checks once a minute while a device that syncs `mail` is connected. The device asks for the list with the hub operation `mail.unread`. |
| `feeds` | `changed` | None | The feeds, or the read and starred marks, changed on another device (through `/phe/feeds/...`, or `feeds.read` in a browser). The device fetches them again. |
| `feeds` | `summary` | None | The [summary of the feeds](feeds.md#summary), or who makes it and when, changed. Sent to devices with `ai` and `feeds`. |
| `agents` | Several | See [Agents](agents.md#for-client-developers) | An agent or a conversation with one changed. |

| Command | Description | Result data |
|---|---|---|
| `sms.send` | The device allows SMS to be sent through it. `POST /sms/send` also accepts a device that is online and has announced this command. | None |

## SMS read status and history

- A received message carries `unread` when the phone uploads it, through the `sms` frame or the REST call `/sms/sync`.
- When a message is read on the phone, the next `sms` frame lists the phone's message IDs in `read`. When a message is read
  in the web app, the app calls `POST /sms/read {key}`. In both cases, every device that syncs `sms` receives
  `event{topic:"sms", kind:"read", data:{key}}`, once for each conversation that changed.
- `smshistory{id, after, limit}` returns `smshistoryres{id, messages, next, last}` and pages through every stored message from
  any phone, except queued outgoing messages, so that a new phone can restore its texts. Each message carries its `seq` and
  the `key` of its conversation. `last` is the `seq` of the newest stored message; with `after: -1` the answer holds `last`
  and no messages, for a device that only wants what arrives from now on. It is available only to a device that lists `sms`
  in its `sync` field, which the user turns on on that device.

## Chat history

Every message on a chat connection (Matrix, XMPP, Signal, Telegram, IRC, Nextcloud Talk and SIP services), in both
directions, is stored in `chat_log` with its read status. SMS has its own history, and messages between your own devices are
not stored as chats. A device that syncs `chat` uses one frame, `chat{id, op, …}`, which returns
`chatres{id, convs | messages | conns, err}`:

| `op` | Fields | Result |
|---|---|---|
| `list` | None | Every conversation, newest first, with `conn`, `label`, `peer`, `name`, `address` (the address to write to through the rules), `last`, `ts`, `seq` and `unread`. |
| `thread` | `conn`, `peer`, `after`, `limit` | The conversation's messages with a `seq` greater than `after`, oldest first. |
| `thread` | `conn`, `peer`, `before`, `limit` | The newest `limit` messages with a `seq` less than `before`, oldest first. With `before: -1`, the newest of all: a conversation is opened at its end and read further back. |
| `send` | `conn`, `peer`, `body` | Sends the message on that connection regardless of the current rules, and stores it in the history. A `peer` with no history starts a conversation. The answer's `peer` is the conversation the message was stored under: an address written another way (`@bob:example.org` for `bob`) belongs to the same one. |
| `conns` | None | `conns`: the chat connections, each with `conn` and `label`. Text messages and your own devices are not among them. |
| `read` | `conn`, `peer` | Marks the conversation as read on every device. |

The events `chat/new` and `chat/read` carry `{conn, peer, address}`. A server that supports `thread` with `before` and the
`conns` operation lists `chatpage` in the `features` of its `welcome` frame.

## Push for other apps

A phone can take the push messages of the other apps on it over this connection (the Android app is a
[UnifiedPush](https://unifiedpush.org) distributor, see [Other apps](notifications.md#other-apps)).
A server that supports this lists `push` in the `features` of its `welcome` frame. The device uses one frame,
`apppush{id, op, …}`, which returns `apppushres{id, reg | regs, err}`:

| `op` | Fields | Result |
|---|---|---|
| `add` | `vapid` (optional: the key the app's server signs with) | `reg`: a new registration. Its address is `/push/<reg>` at the server. |
| `remove` | `reg` | The registration and what is kept for it are gone. Its address answers 404 from then on. |
| `list` | None | `regs`: the device's registrations. From then on, this connection receives the messages. |
| `min` | `min`: `very-low`, `low`, `normal` or `high` | Messages less urgent than this are held back until the device lowers it. |

A message arrives as `apppushmsg{mid, reg, body}` with the bytes its sender posted. The device answers
`apppushack{mids}` once it has handed them to their apps. A message that was not acknowledged is sent again on the
device's next connection, so a device may see one twice and tells them apart by `mid`.

The address takes Web Push ([RFC 8030](https://www.rfc-editor.org/rfc/rfc8030)) from anyone who has it, without a
sign-in: the address is the secret.

| Request | Answer |
|---|---|
| `POST /push/<reg>` with a `TTL` header and a body of 1 to 4096 bytes | `201`, with the `TTL` the server keeps it for |
| The same without `TTL` | `201`, kept for a day |
| The same with `Urgency` | Held back while the phone wants only more urgent messages |
| The same with `Topic` | Takes the place of the message with that topic that is still kept |
| `GET /push/<reg>` | `200` and `{"unifiedpush":{"version":1}}` |
| An address that does not exist, or was removed | `404` |
| An empty body, or a `TTL`, `Urgency` or `Topic` that is not valid | `400` |
| A body over 4096 bytes | `413` |
| More than 60 messages a minute for one address, or more than 30 requests a minute from one client to addresses that do not exist | `429` with `Retry-After` |
| A registration made with `vapid`, and no `Authorization: vapid …` header | `401` |
| The same, with a header signed by another key, for another server, or out of date ([RFC 8292](https://www.rfc-editor.org/rfc/rfc8292)) | `403` |

The server keeps a message until the device acknowledges it, for the `TTL` its sender asked for and at most 7 days.
With `TTL: 0` a message goes to a phone that is connected and is dropped otherwise. At most 50 messages are kept for a
registration and 500 for a phone; the oldest go first. A device has at most 5000 registrations. Removing a device
removes its registrations.

The body is encrypted by its sender for the app ([RFC 8291](https://www.rfc-editor.org/rfc/rfc8291)). The server
cannot read it, stores it as it came, and writes nothing about a message to its log.
