# Nodes and events

Every paired device uses the same API: CBOR frames on the WebSocket `/ws` (or on the TLS phone port), and the REST routes
under `/phe/`. Each device has two roles:

- **Client.** The device syncs data, such as SMS, chats, contacts, calendars, files, music and feeds, and is notified when
  that data changes.
- **Node.** Other devices can use the device, for example to send an SMS through a phone or to play music on it.

Each device decides what it allows in its own settings; on an Etesian phone, open **Settings → Accounts → Cloud Companion**.
The device announces what it allows. The server routes only what was announced and never extends it, and the device still
refuses anything it did not allow.

## Frames

| Frame | Direction | Fields |
|---|---|---|
| `node` | Device to server | `caps` (commands other devices may run on this device), `sync` (topics to push), `info` (model, operating system and similar details) |
| `nodes` | Device to server | None |
| `nodelist` | Server to device | `list`: `dev`, `name`, `online`, `self`, `caps`, `sync`, `info`, `seen` |
| `event` | Server to device | `topic`, `kind`, `data` |
| `cmd` | Device to server | `id` (chosen by the sender), `to`, `cap`, `args` |
| `cmd` | Server to device | `id` (chosen by the server), `from`, `from_name`, `cap`, `args` |
| `cmdres` | Both directions | `id`, `ok`, `err`, `data` |

Send `node` after `hello`, and again whenever the user changes what the device allows. Names are lower case, in the form
`topic` or `topic.action`, with letters, digits, `.` and `-`, and at most 40 characters.

- `nodes` lists the devices the sender may reach. The owner's admin devices see every device; any other device sees only
  itself. What a device last announced is kept while it is offline.
- `cmd` reaches the target only if the target is connected and has announced that capability. Otherwise, the sender
  immediately receives a `cmdres` with `err`. Only the owner's devices may control another device. If the target does not
  answer within 30 seconds, the sender receives `err: "no answer from the device"`, and any later result is discarded.
- `event` is sent to the connected devices that announced the topic. When a device announces what it allows, every device
  receives the event `nodes`/`changed`.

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
| `feeds` | `changed` | None | The feeds, or the read and starred marks, changed on another device (through `/phe/feeds/...`, or `feeds.read` in a browser). The device fetches them again. |

| Command | Description | Result data |
|---|---|---|
| `sms.send` | The device allows SMS to be sent through it. `POST /sms/send` also accepts a device that is online and has announced this command. | None |

## SMS read status and history

- A received message carries `unread` when the phone uploads it, through the `sms` frame or the REST call `/sms/sync`.
- When a message is read on the phone, the next `sms` frame lists the phone's message IDs in `read`. When a message is read
  in the web app, the app calls `POST /sms/read {key}`. In both cases, every device that syncs `sms` receives
  `event{topic:"sms", kind:"read", data:{key}}`, once for each conversation that changed.
- `smshistory{id, after, limit}` returns `smshistoryres{id, messages, next}` and pages through every stored message from any
  phone, except queued outgoing messages, so that a new phone can restore its texts. It is available only to a device that
  lists `sms` in its `sync` field, which the user turns on on that device.

## Chat history

Every message on a chat connection (Matrix, XMPP, Signal, Telegram, IRC, Nextcloud Talk and SIP services), in both
directions, is stored in `chat_log` with its read status. SMS has its own history, and messages between your own devices are
not stored as chats. A device that syncs `chat` uses one frame, `chat{id, op, …}`, which returns
`chatres{id, convs | messages, err}`:

| `op` | Fields | Result |
|---|---|---|
| `list` | None | Every conversation, newest first, with `conn`, `label`, `peer`, `name`, `address` (the address to write to through the rules), `last`, `ts`, `seq` and `unread`. |
| `thread` | `conn`, `peer`, `after`, `limit` | The conversation's messages with a `seq` greater than `after`, oldest first. |
| `send` | `conn`, `peer`, `body` | Sends the message on that connection regardless of the current rules, and stores it in the history. |
| `read` | `conn`, `peer` | Marks the conversation as read on every device. |

The events `chat/new` and `chat/read` carry `{conn, peer, address}`.
