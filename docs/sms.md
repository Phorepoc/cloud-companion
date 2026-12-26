# SMS

Each phone that syncs its text messages makes its SIM available to Cloud Companion. Your messages are stored on your server
and shown in **Chats**, and messages you write there are sent through the phone you choose.

## Use Chats

Conversations are listed by phone number. `+49 171 ...` and `0171 ...` belong to the same conversation, and messages from
several phones are combined into one thread. If a hub contact has the number, the contact's name is shown.

- **Send from** selects the phone that sends your message. Default: a phone that already has the conversation.
- A message you send shows **waiting for the phone**, then **sent**, **delivered**, or **not sent** with the reason.
- A link in a message opens only after a question that shows where it leads, whoever sent it. The same holds for links in
  the answers of [agents](agents.md). The question also says when an address looks like a trap: it begins with the name of
  another site, has letters that look like others, or leads to a number and not to a name. Your browser finds that out from
  the address alone; nothing is sent anywhere.
- **New** starts a conversation with any number. Short codes and sender names such as `BANK` also have conversations.

What a device sees of them is set in its list: **Text messages** at **Read only** shows every message, at **Read and change** it
also sends and marks as read. A phone syncs its own messages with either. See [What each device may do](access.md).

## API reference for the phone app

### Pair a phone

A phone pairs with a one-time code created by `phecloud paircode`:

```
POST /sms/pair {"code":"ABCD-EF12","name":"Pixel"} -> {"dev":"...","key":"<64 hex>"}
```

Repeated wrong codes are slowed down. After pairing, the phone signs each request with its key in this header:

```
X-Phe-Auth: <device id>.<unix time>.<hex HMAC-SHA256(key, "<id>.<time>.<METHOD> <path>")>
```

The phone's clock may differ from the server's by up to one minute.

### Sync messages

A single call uploads messages, reports on sent messages and returns messages to send:

```
POST /sms/sync
{ "messages": [ { "id": "<the phone's own message id>", "number": "+49 171 5550100", "dir": "in"|"out", "body": "...", "ts": 1760000000, "status": "sent" } ],
  "acks":     [ { "out_id": 12, "id": "<the phone's id for it>", "status": "sent"|"delivered"|"failed", "error": "no signal" } ] }
->
{ "accepted": 3, "pending": [ { "out_id": 12, "number": "0171 5550100", "body": "text to send" } ] }
```

- **Messages are never lost or duplicated.** Each message is identified by its phone and the phone's message ID, so
  uploading it again has no effect. A phone can resend a whole batch after a dropped connection. Each call accepts up to 500
  messages.
- **Each phone has its own outbox.** `pending` lists the messages the web app has asked this phone to send. The phone sends
  them and reports each one in `acks` with the `out_id` and its own ID. A message stays in `pending` until it is
  acknowledged, so a phone that was switched off receives it when it next syncs.

The Android app is in `android/`.
