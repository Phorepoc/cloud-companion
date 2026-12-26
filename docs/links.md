<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# Links in messages

A link in a message opens only after a question that shows the site it leads to. It makes no difference who sent it: people
you know and agents can be tricked or hacked too. The question comes in text messages, chats, answers of
[agents](agents.md) and the AI workspace.

## What the question warns about

- **The address looks like a trap.** It begins with the name of another site, has letters that look like others, or leads
  to a number and not to a name, or to a device in your own network. Your browser finds that out from the address alone.
- **The site is on a list of harmful sites.** Your server looks the site up in two public lists. The question names the
  list.

A link without a warning isn't always safe. New harmful sites can be missing from the lists, and a list can name a harmless
site by mistake. You can open the link in either case.

## The lists

| List | Sites, about | License |
|---|---|---|
| [HaGeZi Threat Intelligence Feeds](https://github.com/hagezi/dns-blocklists), medium | 260,000 | GPL-3.0 |
| [Phishing.Database](https://github.com/Phishing-Database/Phishing.Database) | 390,000 | MIT |

- Your server downloads both lists twice a day, about 5 MB each time they have changed, and looks in its own copy. No link
  and no name of a site leaves your server. The pages of the lists see the address of your server when it downloads them.
- Your devices ask your server, and tell it only the name of the site, not the whole address. The server doesn't keep or log
  it.
- Phishing.Database also has well-known sites that somebody misused once. Cloud Companion leaves those out, and names that
  many people share, such as `github.io`.
- A list that couldn't be renewed for two weeks isn't used until it is there again.

## Turn the lists off

1. Open **Settings → Security** on a device that can manage Cloud Companion.
2. Turn off **Look links up in lists of harmful sites**.

This holds for all your devices, and the server deletes its copies. The question before a link stays.

To download the lists from another place, such as a mirror of your own, set `PHECLOUD_LINK_LISTS` to its address. The
server then asks it for `hagezi.txt` and `phishing.txt`. Set it to `off` for a server that never downloads any.

## For apps

The welcome frame has the feature `linkcheck`. Requests are signed like all others, and every paired device may ask.

```
GET  /phe/linkcheck                                {"on": true, "lists": [{"name", "home", "sites", "ts", "error"}]}
POST /phe/linkcheck/check  {"site": "example.org"}  {"ready": true, "lists": ["Phishing.Database"]}
```

`ready` is false when the lists are off or not there yet: nothing is known about the site then. Send the site in ASCII
(`xn--…`), without a port.
