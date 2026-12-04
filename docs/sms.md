# SMS through your own phones

Each phone that syncs its text messages brings its own SIM to Cloud Companion. Your messages are kept on your server and shown in
**Chats**, and a message you write there goes out through the phone you pick.

## Chats
Conversations are listed by **number**. `+49 171 ...` and `0171 ...` are the same conversation, and messages from several phones
join one thread. If a hub contact has that number, its name is shown.

In a conversation, **Send from** picks the phone (by default one that already has the conversation). A message you send shows
**waiting for the phone**, then **sent**, **delivered**, or **not sent** with the reason. **New** starts a conversation with any
number. Short codes and names like `BANK` get conversations too.

Reading and sending need the **owner** (an admin device). A phone's own key can't read other messages.

## Device API (for the phone app)
A phone pairs with a one-time code from `phecloud paircode`:

```
POST /sms/pair {"code":"ABCD-EF12","name":"Pixel"} -> {"dev":"...","key":"<64 hex>"}
```

Wrong codes are slowed down. After pairing, the phone signs each request with its key, in the header
`X-Phe-Auth: <device id>.<unix time>.<hex HMAC-SHA256(key, "<id>.<time>.<METHOD> <path>")>`. The phone's clock may be off by up
to a minute.

One call does everything:

```
POST /sms/sync
{ "messages": [ { "id": "<the phone's own message id>", "number": "+49 171 5550100", "dir": "in"|"out", "body": "...", "ts": 1760000000, "status": "sent" } ],
  "acks":     [ { "out_id": 12, "id": "<the phone's id for it>", "status": "sent"|"delivered"|"failed", "error": "no signal" } ] }
->
{ "accepted": 3, "pending": [ { "out_id": 12, "number": "0171 5550100", "body": "text to send" } ] }
```

- **Nothing is lost or doubled.** Each message is known by its phone and the phone's message ID, so sending it again changes
  nothing. A phone can resend a whole batch after a dropped connection. Up to 500 messages per call.
- **Each phone has its own outbox.** `pending` lists what the web app asked this phone to send. The phone sends them, then
  reports back in `acks` with the `out_id` and its own ID. A message stays in `pending` until it is acknowledged, so a phone that
  was off picks it up later.

The Android app is in `android/`.
