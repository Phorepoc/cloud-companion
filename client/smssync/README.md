# phesmssync: text messages from a Phorepoc phone

`phesmssync` is a background program for a Phorepoc phone. It copies the phone's text messages to your Cloud Companion
server, where they appear in **Chats**, and sends the messages you write there through the phone. See
[docs/sms.md](../../docs/sms.md) for how Chats uses it.

## Turning it on

1. Pair the phone with the Cloud Companion browser engine first (see
   [docs/phorepoc-phone.md](../../docs/phorepoc-phone.md)). The program uses the same `C:\data\phecloud.ini`.
2. Add `!phesmssync` to the phone's startup list (`bootui.txt`), or start it from the shell.

Until the phone is paired, it does nothing and checks again every five minutes.

## What it does

- Every 10 seconds, or as soon as a message arrives, it uploads new messages from the **Inbox** and **Sent** folders.
  Each message keeps its phone ID, so nothing is uploaded twice.
- It fetches the messages you wrote in Chats for this phone and sends them the normal way, through the Outbox. When the
  phone marks one sent or failed, it tells the server.
- With no connection, nothing is lost: it keeps its place in `C:\data\phesmssync\state.txt` and tries again next time.

## Files

| File | What it is |
|---|---|
| `phesmssync.cpp` | the Symbian side: reads and sends messages |
| `ss_net.c` | the secure connection to the server, in plain C |
| `../phc*.c` | the shared protocol library (see [../README.md](../README.md)) |
| `group/phesmssync.mmp` | the build file |
