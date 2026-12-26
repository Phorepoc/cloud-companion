# Notifications on your phone

The [Android app](../README.md#android-app) can tell you what is new on your server while it is closed: text messages,
chats and mail. It does this with one connection to your own server. No other company's push service is involved, and
nothing about your messages leaves your server and your phone.

It is off until you switch it on.

## Switch it on

1. In the app, open **Notifications** at the end of Home.
2. Switch **Stay connected** on.
3. Android asks whether the app may show notifications, and whether it may keep running in the background. Say yes to
   both. Without the second, Android may stop the app after a while, and you are told nothing until you open it.

While the app stays connected, Android shows a permanent notification that says so. Android requires it of every app
that keeps working out of sight. You can hide it: tap **The permanent notification** on the same page and switch it
off there. The app stays connected.

## What you are told about

| Kind | What arrives | On the notification |
|---|---|---|
| **Text messages** | A text that one of your phones received. | **Reply**, **Mark as read** |
| **Chats** | A message on one of the chat accounts under **Connections**. | **Reply**, **Mark as read** |
| **Mail** | A new unread message in an inbox. | **Mark as read** |

Each needs its kind in the phone's list, and **Reply** and **Mark as read** need **Read and change**. See
[What each device may do](access.md).

A tap opens the conversation or the message. Each kind is a notification channel of its own: tap one on the
**Notifications** page to switch it off, or to make it silent, in the phone's settings.

- You are told about each message once. What arrived while the phone had no network, or while your server was away, is
  shown when the connection is back.
- What you wrote yourself, on any device, is not announced.
- What you read on another device goes from the phone's notifications. Android keeps a notification that you answered
  from in view, with your answer under it, until you dismiss it.
- **Mark as read** marks the conversation or the mail as read on every device. If your server or the mailbox can't be
  reached, the notification stays and says why.
- Mail arrives within about a minute. Your server looks for new mail itself, and only while a phone is waiting for it.
- If the app runs on the phone whose texts your server collects, that phone's own messaging app announces a text as
  well. Switch **Text messages** off there.

## Battery and data

The phone does not ask your server whether there is anything new. It waits, and your server writes when there is. In
between, the server sends a few bytes at long intervals, so the networks on the way keep the connection open. The app
starts with one every four minutes, makes them rarer while the connection holds, up to one every 28 minutes, and more
frequent again on a network that drops quiet connections sooner. It remembers what each kind of network allows.

- No network: the app waits for one, and tries nothing meanwhile.
- Server away: the app tries again after 5 seconds, then ever more rarely. After a quarter of an hour it tries every
  10 to 18 minutes; Android chooses the moment. Opening the app, or a change of network, tries at once.
- After the phone restarts, the app connects again by itself.

## Other apps

Other apps on the phone can get their notifications through your server as well, instead of through Google's push
service, if they support [UnifiedPush](https://unifiedpush.org). Many chat and social apps do. The app is a UnifiedPush
distributor for them. This too is off until you switch it on.

1. With **Stay connected** on, switch **Notifications for other apps** on, on the same page.
2. In the other app, choose **Cloud Companion** where it asks how to get its notifications. An app that finds only one
   distributor on the phone may take it without asking.
3. The phone tells you, once for each app, that the app now gets its notifications through your server. The app is
   listed under **Other apps** from then on. **Remove** there takes it away again: the app is told, and gets nothing
   more this way.

Each app gets an address at your server that only that app knows, and gives it to its own service. The service sends
the app's messages there. Your server passes them to the phone over the connection the app keeps anyway, and the app
hands each to the app it is for. The messages are encrypted for that app: your server and Cloud Companion cannot read
them, and your server keeps none once the phone has it.

**The app's service has to reach your server.** It is somewhere on the internet, so the address the app is connected
to has to be a public one, with HTTPS for most services. With an address of your home network, or of
[Tailscale](tailscale.md), the services of other apps cannot get through, and those apps get no notifications this
way. The page and the notification about a new app say so when that is the case. Other apps' services only ever use
addresses that begin with `/push/`; nothing else of your server is opened to them.

- While the phone is away, your server keeps up to 50 messages for each address and 500 for the phone, for as long as
  their sender asked (a day if it did not say) and at most 7 days.
- A sender marks how urgent a message is. On battery and mobile data the least urgent wait at your server until the
  phone is charging or on Wi-Fi; with a low battery only the urgent ones arrive.
- Switching **Notifications for other apps** or **Stay connected** off tells every app that its registration has
  ended, and its addresses stop working. So does **Disconnect**.

For what a sender may send to an address, see [Push for other apps](nodes.md#push-for-other-apps).

## Switch it off

Switch **Stay connected** off. The permanent notification goes, the connection is closed, and nothing of the app keeps
running. It connects again when you open it, as before.

## What the server needs

Nothing to set up. The phone reaches your server at the address the app is connected to, so away from home that
address must be reachable from where the phone is: a public address, or [Tailscale](tailscale.md) on both. For how the
connection is kept, see [Staying connected](nodes.md#staying-connected).
