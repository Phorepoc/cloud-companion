<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# Feeds

Feeds is the owner's list of RSS and Atom feeds. The server fetches the feeds, because most feeds cannot be read directly
from a browser, and shows their posts, newest first, on the **Feeds** page, in the Feeds widget and in Events. A device
with **Feeds** in its list reads the posts; with **Read and change** it also adds and removes feeds (see
[What each device may do](access.md)). Read and unread marks are shared across browsers.

A story shows its pictures. The server fetches them when you open the story, so the news site doesn't learn your address or
which device you read on. Pictures from addresses on your own network are not fetched, and neither are the invisible ones that
only count readers.

## Daily summary

One of your [agents](agents.md) can sum up your feeds: a few points about the newest stories, above the posts in **All posts**.
Select a source under a point to open its story. Nothing goes to an AI service before you choose an agent.

1. On the **Feeds** page, select **Daily summary**.
2. Choose the agent. The form shows where it runs; the titles, sources and beginnings of up to eight stories go there.
3. Choose the hour, or **Only when I ask**.
4. Select **Save**.

To have a summary made at any time, select **Summarise** in **All posts**. **Stop** ends it.

- The server makes the summary, also when none of your devices is on. If the server was off at that hour, the summary is made
  when it is back on the same day.
- When you choose an hour that has passed, the first summary is made the next day.
- If the agent is busy, the summary is made when its answer is complete.
- When a summary fails, the page says why and keeps the last one. The next attempt is the next day, or when you select
  **Try again**.
- To end it, choose **None** as the agent. Deleting the agent ends it too. The summary is removed; the messages stay in the
  conversation until you delete it.

The question and the answer are messages in your conversation with the agent. That conversation then tells of your feeds, so
until you select **Clear** in it, devices without **Feeds** don't show it, and phones can't write to the agent from
[their own messaging](agents.md#write-from-a-phones-own-messaging).

A device needs **Feeds** and **AI models** to see the summary, and **Feeds** at **Read and change** to choose the agent and the
hour, and to have a summary made.

## Use Feeds on a paired device

A paired device, such as an Etesian phone with a Cloud Companion account, keeps read and starred marks in sync with the web
app and can add or remove feeds, with **Feeds** at **Read and change**. A post you read on the phone is marked as read in every browser.

Only a device that can manage Cloud Companion can add a feed whose address is on your own network, or share the feeds.

| Method and path | Description |
|---|---|
| `GET /phe/feeds` | Returns `{feeds, posts, errors}`, the posts newest first. |
| `GET /phe/feeds/posts/{post}/pictures/{picture}` | Returns a picture of a post. See [Pictures](#pictures). |
| `GET /phe/feeds/state` | Returns `{read, starred}`, each a list of post IDs. |
| `POST /phe/feeds/mark` | Changes marks. Body: `{op, ids}`, where `op` is `read`, `unread`, `star` or `unstar`. |
| `POST /phe/feeds/add` | Adds a feed. Body: `{url, title?}`. |
| `POST /phe/feeds/remove` | Removes a feed. Body: `{url}`. |

### Pictures

A post that has pictures has the field `pictures`, a list of `{id, alt, width, height}`; only `id` is always there. The first one
is the best to show beside the title. In the post's `html`, `<span data-picture="ID"></span>` marks the place of a picture. A
picture without such a place was sent beside the text; show it above the text.

Get a picture with a signed `GET /phe/feeds/posts/{post}/pictures/{picture}`. The answer is the JPEG, PNG, GIF or WebP file, of at
most 2 MB. It is `404` when the post or the picture is not in the feeds, and `502` when the site doesn't give it: show the post
without it.

### Summary

These calls need `ai` as well as `feeds`, and the `v2` signature. The welcome frame of a server that has them has the feature
`newssummary`.

| Method and path | Description |
|---|---|
| `GET /phe/feeds/summary` | Returns the state below. Needs `feeds` at `read`. |
| `PUT /phe/feeds/summary` | Chooses who makes it and when. Body: `{agent, hour, zone}`. `agent` is an agent's `id`, or empty to end it. `hour` is from 0 to 23 by the clock of `zone`, such as `Europe/Berlin`, or `null` for only when asked. |
| `POST /phe/feeds/summary/make` | Has one made now. `409` when one is being made. |
| `POST /phe/feeds/summary/stop` | Ends the one that is being made. |

Each returns the state: `{agent, hour, zone, busy, error, summary}`. `error` is a sentence that says why there is no newer
summary. `summary` is `null`, or the newest one: `{points, ts, agent, chat}`, where `agent` is the agent's name, `ts` a time in
seconds and `chat` the id of the conversation, if it exists. A point is `{text, stories}`, and a story `{id, title, source}`
with the `id` of its post. A story can have left its feed since. Show all of it as plain text.

When any of it changes, devices that sync the topic `feeds` get the [event](nodes.md) `summary`: read the state again.

## Share feeds with feed readers

You can share your feeds with readers that are not paired devices, such as Feeds on an Etesian phone, FreshRSS or a desktop
reader. Sharing is off by default.

1. On the **Feeds** page, open **Share**.
2. Choose one of the following:
   - **Public.** Anyone with the address can read the feeds.
   - **Private.** The address contains a secret token. To replace the token, select **New token**; the old addresses stop
     working immediately.

Each share has three addresses. For a private share, the addresses have the form `.../feeds/<token>/...`.

| Address | Contents |
|---|---|
| `https://you.example.org/feeds/index.json` | The feeds and their posts as JSON (`{title, feeds, posts, errors}`), for Feeds on an Etesian phone. |
| `https://you.example.org/feeds/opml` | The feed list as OPML, for import into any reader. |
| `https://you.example.org/feeds/atom.xml` | The posts of all feeds as a single Atom feed. |

A reader can also use the address without the token and send the header `Authorization: Bearer <token>`. A wrong token
returns the same response as a missing page, and repeated wrong attempts from one address are blocked. The addresses are
based on `PHECLOUD_PUBLIC_URL` or, if it is not set, on the address your browser used. Behind a reverse proxy, set
`PHECLOUD_TRUSTED_PROXIES` (see [Reverse proxy](reverse-proxy.md)).

Only the feed list and the posts are shared, without their pictures. Read marks, devices and all other data remain private.

### API reference

These calls are available to devices that can manage Cloud Companion and are signed like the other `/phe` calls.

| Method and path | Description |
|---|---|
| `GET /phe/feeds/share` | Returns `{mode, addresses}`. |
| `POST /phe/feeds/share` | Changes sharing. Body: `{mode?, rotate_token?}`, where `mode` is `off`, `public` or `private`. |
