<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# Feeds

Feeds is the owner's list of RSS and Atom feeds. The server fetches the feeds, because most feeds cannot be read directly
from a browser, and shows their posts, newest first, on the **Feeds** page, in the Feeds widget and in Events. A device
with **Feeds** in its list reads the posts; with **Read and change** it also adds and removes feeds (see
[What each device may do](access.md)). Read and unread marks are shared across browsers.

## Use Feeds on a paired device

A paired device, such as an Etesian phone with a Cloud Companion account, keeps read and starred marks in sync with the web
app and can add or remove feeds, with **Feeds** at **Read and change**. A post you read on the phone is marked as read in every browser.

Only a device that can manage Cloud Companion can add a feed whose address is on your own network, or share the feeds.

| Method and path | Description |
|---|---|
| `GET /phe/feeds/state` | Returns `{read, starred}`, each a list of post IDs. |
| `POST /phe/feeds/mark` | Changes marks. Body: `{op, ids}`, where `op` is `read`, `unread`, `star` or `unstar`. |
| `POST /phe/feeds/add` | Adds a feed. Body: `{url, title?}`. |
| `POST /phe/feeds/remove` | Removes a feed. Body: `{url}`. |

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

Only the feed list and the posts are shared. Read marks, devices and all other data remain private.

### API reference

These calls are available to devices that can manage Cloud Companion and are signed like the other `/phe` calls.

| Method and path | Description |
|---|---|
| `GET /phe/feeds/share` | Returns `{mode, addresses}`. |
| `POST /phe/feeds/share` | Changes sharing. Body: `{mode?, rotate_token?}`, where `mode` is `off`, `public` or `private`. |
