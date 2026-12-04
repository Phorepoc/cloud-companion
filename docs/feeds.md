<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# Feeds

Feeds is the owner's list of RSS and Atom feeds. The server reads them (most feeds can't be read straight from a browser) and
shows their posts, newest first, on the **Feeds** page, in the Feeds widget and in Events. Any paired device can read the posts;
only the owner adds and removes feeds. Read and unread marks follow you between browsers.

## Paired devices
A paired device, such as an Etesian phone with a Cloud Companion account, keeps read and starred marks in step with the web app
and can add or remove feeds. A post read on the phone is read in every browser.

    GET  /phe/feeds/state    {read, starred}: post ids
    POST /phe/feeds/mark     {op: read | unread | star | unstar, ids}
    POST /phe/feeds/add      {url, title?}
    POST /phe/feeds/remove   {url}

Only the owner's admin devices may add a feed whose address is on your own network.

## Sharing with feed readers
You can share your feeds with readers that aren't paired devices: Feeds on an Etesian phone, FreshRSS, a desktop reader. Sharing
is **off** until you turn it on under **Share** on the Feeds page. Then it is either:

- **public**: anyone with the address can read the feeds; or
- **private**: the address contains a secret token. **New token** makes a new one, and the old addresses stop working at once.

Each share has three addresses (`.../feeds/<token>/...` when private):

| Address | What it is |
| --- | --- |
| `https://you.example.org/feeds/index.json` | the feeds and their posts as JSON (`{title, feeds, posts, errors}`), for Feeds on an Etesian phone |
| `https://you.example.org/feeds/opml` | the list as OPML, to import into any reader |
| `https://you.example.org/feeds/atom.xml` | the posts of all feeds as one Atom feed |

A reader can also use the plain address with the header `Authorization: Bearer <token>`. A wrong token looks like a missing page,
and too many wrong tries from one address are blocked. The addresses use `PHECLOUD_PUBLIC_URL`, or else the address your browser
used (behind a reverse proxy, set `PHECLOUD_TRUSTED_PROXIES`; see [reverse-proxy.md](reverse-proxy.md)).

Only the feed list and the posts are shared. Read marks, devices and everything else stay private.

Owner API (admin devices, signed like the other `/phe` calls):

    GET  /phe/feeds/share    {mode, addresses}
    POST /phe/feeds/share    {mode?: "off" | "public" | "private", rotate_token?}
