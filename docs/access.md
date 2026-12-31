<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# What each device may do

Every device you pair has its own list: which of your data it gets, and whether it can change it. Services that reach your
data have the same kind of list where Cloud Companion can enforce it. A change applies at once, to devices that are connected
too.

## Change what a device may do

1. Open **Settings → Devices** on a device that can manage Cloud Companion.
2. Select the device.
3. Choose a level for each kind.

To choose before you pair a device, open **Settings → Pair a new device**, set the list, and select **Generate a pairing
code**. The code carries the list.

## The kinds

A kind that is **Off** isn't shown on the device, and the server doesn't send it.

| Kind | Read only | Read and change | A new device |
|---|---|---|---|
| **Text messages** | Shows all your text messages. | Shows them, sends through your phones and marks as read. | Read only |
| **Chats** | Shows your chats on the connected networks. | Shows them, sends and marks as read. | Read and change |
| **Mail** | Shows your mail. | Shows it, sends, marks, moves and deletes. | Read and change |
| **Contacts** | Shows your contacts. | Shows, adds, changes and deletes them. | Read and change |
| **Calendar** | Shows your calendar. | Shows, adds, changes and deletes events. | Read and change |
| **Files** | Opens and downloads your files. | Opens, uploads, renames, deletes and shares them. | Read and change |
| **Feeds** | Shows your feeds. | Shows, adds, removes and marks them as read. | Read and change |

The other kinds are on or off:

| Kind | On | A new device |
|---|---|---|
| **Photos** | Shows your photos. | On |
| **Music** | Plays your music. | On |
| **Browser** | Opens web pages through the server. | On |
| **Android** | Uses Android on the server. | Off |
| **AI models** | Uses your connected AI models. | On |
| **Other devices** | Shows your other devices, sends them pages and music, and runs what they allow. | Off |

**Can manage Cloud Companion** is separate from the kinds. A device with it pairs and signs out devices, changes what they may
do, and opens the pages for connections, features, updates, backups, AI and the server. It also adds, changes and deletes
agents.

- A phone that syncs its own text messages does so with **Text messages** at **Read only** too. Messages that you send through
  that phone from another device reach it as well.
- A conversation in **Text messages** shows names only on a device that also has **Contacts**.
- To play music on another device, a device needs **Music** and **Other devices**, and the other device needs **Music**.
- What the browser downloads is kept in **Files → Downloads**. A device with **Browser** can open that folder there
  without **Files** as well.
- The [AI workspace](agents.md#which-devices-see-it) can hold mail, files, text messages and more. A device sees it only
  with **AI models** and access to every kind that is in it.
- **AI models** also shows your [agents](agents.md) and lets the device write to them. When you switch it off while an agent
  answers that device, the answer ends.
- A device can limit itself further in its own settings. The server follows the stricter of the two.

## Keep a way back

- When you sign in with a passkey, a recovery code or a password, the browser can manage Cloud Companion and has every kind.
- The last device that can manage keeps that, and can't be signed out, until you have set up a passkey or a password under
  **Settings → Security**.
- On the server, `docker exec phe-cloud phecloud paircode --manage` prints a code for a device that can manage and has every
  kind. `docker exec phe-cloud phecloud paircode` prints one for a device with the list of a new device.

## Go back to an earlier version

A version without access lists treats a device that can manage as one that may do everything, and any other device like a new
one, without text messages. To not give a device more than its list, such a version refuses every device and phone login
whose list is shorter than that. A device that tries to connect then signs itself out and needs a new pairing code. A phone
login works again after the next update. **Read only** on a connected account has no effect there.

## What services may do

| Service | Kinds and levels | Where |
|---|---|---|
| App password for a mail, calendar or contacts app | Mail, contacts and calendar: off, read only, or read and change | **Settings → Devices**, when you create the password |
| Login for an older phone (SIP, XMPP, WebDAV) | Text messages, chats and files: off, read only, or read and change | **Settings → Connections**, on the login |
| Login of a phone's backup | That one backup | **Back up this phone** in the Android app. See [Back up a phone](phone-backup.md) |
| Connected mail, chat or contacts account | Read only, or read and change | **Settings → Connections**, on the account |

- Which phone logins can write to an agent is chosen for each agent, under **Settings → AI**. See
  [Write from a phone's own messaging](agents.md#write-from-a-phones-own-messaging).
- To change what an app password may do, create a new password and revoke the old one. Revoking a password ends the
  connections that use it.
- Folders, calendars and photo libraries that you connect are only read.
- A key of the [AI gateway](ai.md) uses the AI models and nothing else. A shared file, feed or app list gives only what it
  is for, to anyone who has its address.

## API reference

These calls need a device that can manage Cloud Companion and the stronger signature.

| Method and path | Description |
|---|---|
| `PUT /phe/devices/{id}/access` | Sets a device's list. Body: `{manage, access}`. Returns the list as kept. |
| `POST /phe/pair/code` | Makes a pairing code. Body: `{manage, access}`; without `access`, the list of a new device. |
| `PUT /phe/sip/logins/{name}/access` | Sets what a phone login may do. Body: `{access}`. |
| `PUT /phe/connections/{id}/access` | Sets an account to `read` or `change`. Body: `{access}`. |

`access` is an object of kind and level: `sms`, `chat`, `mail`, `contacts`, `calendar`, `files` and `feeds` take `read` or
`change`; `photos`, `music`, `browser`, `android`, `ai` and `devices` take `on`. A kind that is missing is off.

A device learns its own list from `manage` and `access` in the `welcome` frame, and from a frame `access` with the same fields
when it changes. A refused call returns 403 with `code: "access"` and a sentence that says what is missing.

`admin` is the deprecated name of `manage`. The `welcome` frame, the device list and `POST /phe/pair/code` still answer with
it, and `POST /phe/pair/code` and `phecloud paircode --admin` accept it. Use `manage` in new code.
