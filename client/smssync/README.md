# phesmssync

`phesmssync` is a background program for Phorepoc phones. It copies the phone's text messages to your Cloud Companion
server, where they appear in **Chats**, and sends the messages you write in **Chats** through the phone. For how
**Chats** uses it, see [Text messages](../../docs/sms.md).

## Turn on phesmssync

1. Pair the phone with the Cloud Companion browser engine. See
   [Use Cloud Companion from a Phorepoc phone](../../docs/phorepoc-phone.md). The program uses the same
   `C:\data\phecloud.ini`.
2. Add `!phesmssync` to the phone's startup list (`bootui.txt`), or start it from the shell.

If the phone is not paired, the program stays idle and checks again every five minutes.

## How it works

- Every 10 seconds, and whenever a message arrives, it uploads new messages from the **Inbox** and **Sent** folders.
  Each message keeps its phone ID, so no message is uploaded twice.
- It downloads the messages you wrote in **Chats** for this phone and sends them through the Outbox. When the phone
  marks a message as sent or failed, it reports the status to the server.
- Without a connection, no messages are lost. It records its position in `C:\data\phesmssync\state.txt` and retries on
  the next attempt.

## Files

| File | Description |
|---|---|
| `phesmssync.cpp` | The Symbian component, which reads and sends messages. |
| `ss_net.c` | The secure connection to the server, in plain C. |
| `../phc*.c` | The shared protocol library. See [../README.md](../README.md). |
| `group/phesmssync.mmp` | The build file. |
