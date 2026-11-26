# Nodes and events

Every paired device speaks the same API: CBOR frames on the WebSocket `/ws` (or the TLS phone port), plus the REST routes
under `/phe/`. A device is two things at once:

- a **client**: it syncs data (SMS, chats, contacts, calendar, files, music, feeds) and is told when something changes;
- a **node**: other devices may use it, for instance to send an SMS through a phone or play music on it.

What a device allows is decided **on the device**, in its own settings (on an Etesian phone: Settings → Accounts →
Cloud Companion). The device announces it; the server only routes what was announced and never widens it, and the device
still refuses anything it did not allow.

## Frames

| Frame | Direction | Fields |
|---|---|---|
| `node` | device → server | `caps` (commands others may run here), `sync` (topics to push), `info` (model, os…) |
| `nodes` | device → server | — |
| `nodelist` | server → device | `list`: `dev`, `name`, `online`, `self`, `caps`, `sync`, `info`, `seen` |
| `event` | server → device | `topic`, `kind`, `data` |
| `cmd` | device → server | `id` (the asker's own), `to`, `cap`, `args` |
| `cmd` | server → device | `id` (the server's), `from`, `from_name`, `cap`, `args` |
| `cmdres` | both | `id`, `ok`, `err`, `data` |

Send `node` after `hello`, and again whenever the user changes what is allowed. Names are lower case, `topic` or
`topic.action` (letters, digits, `.` and `-`, at most 40).

- `nodes` lists the devices the asker may reach: the owner's (admin) devices see every device, any other device only itself.
  What a device last announced is kept while it is offline.
- `cmd` reaches the target only if it is connected and announced that cap; otherwise the asker gets a `cmdres` with `err` at
  once. Only the owner's devices may control another device. A command with no answer in 30 s gets
  `err: "no answer from the device"`; a late result is dropped.
- `event` goes to the connected devices that announced the topic. Every device hears `nodes`/`changed` when another device
  announces.

## Topics and commands so far

| Topic | Kind | Data | When |
|---|---|---|---|
| `sms` | `pending` | `id` | an SMS was queued for this phone to send (sync now) |
| `sms` | `new` | `count`, `dev` | a phone uploaded new messages |
| `nodes` | `changed` | `dev` | a device announced what it allows |
| `contacts` | `changed` | — | a device saved or deleted a contact (`hub` frames); devices keeping the address book in step fetch it |
| `calendar` | `changed` | — | the same for an event |
| `media.play` | `play` | `from`, `paths`, `index` | music sent to this device (`POST /phe/music/cast` while it is connected and allows it): play it now |
| `media.play` | `control` | `from`, `op` | `POST /phe/music/control`: `pause`, `resume`, `next`, `prev` or `stop` what it plays |
| `feeds` | `changed` | — | the feeds or the read and starred marks changed on another device (`/phe/feeds/...`, or `feeds.read` read in a browser): fetch them |

| Command | Args | Result data |
|---|---|---|
| `sms.send` | the device lets SMS be sent through it (`POST /sms/send` also accepts a device that is online with it) | — |

## SMS: read state and history

- A received message carries `unread` when the phone uploads it (`sms` frame, or REST `/sms/sync`).
- Read on the phone: the next `sms` frame lists the phone's ids in `read`. Read on the web: `POST /sms/read {key}`.
  Either way every device that syncs `sms` gets `event{topic:"sms", kind:"read", data:{key}}`, once per conversation
  that changed.
- `smshistory{id, after, limit}` → `smshistoryres{id, messages, next}` pages through every stored message (any phone's,
  queued outbound ones left out), so a new phone gets its texts back. Only for a device that announced `sms` in its
  `sync` list, which its user switched on on that device.

## Chat history

Every message on a chat connection (Matrix, XMPP, Signal, Telegram, IRC, Nextcloud Talk, SIP services), both ways, is kept
in `chat_log` with read state. SMS keeps its own history, and messages between your own devices are not chats. A device that
syncs `chat` uses one frame, `chat{id, op, …}` → `chatres{id, convs | messages, err}`:

| op | gives | answer |
|---|---|---|
| `list` | | every conversation, newest first: `conn`, `label`, `peer`, `name`, `address` (how to write to it through the rules), `last`, `ts`, `seq`, `unread` |
| `thread` | `conn`, `peer`, `after`, `limit` | its messages after `seq` [after], oldest first |
| `send` | `conn`, `peer`, `body` | sent on that connection, whatever the rules say now; kept in the history |
| `read` | `conn`, `peer` | read everywhere |

Events: `chat/new` and `chat/read` with `{conn, peer, address}`.
