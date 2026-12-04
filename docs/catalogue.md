<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# Your own app catalogue

Catalogue is the app store on a Phorepoc phone. It reads the official list of apps,
<https://phorepoc.github.io/index/index.json>. Cloud Companion can serve **your own list in the same format**. You add
installation files, and it publishes a list (an `index.json`) with each file's size and checksum (SHA-256). It can also
take in other lists, like the official one or a friend's, and keep copies of their files, so your phone downloads
everything from one place.

## Getting started

1. Open **Catalogue** in the web app (owner only) and make a catalogue. Choose **public** (anyone with the address can read
   it) or **private** (the address contains a secret token).
2. **Add apps:** put the files in the library folder and press **Rescan**, or press **Upload a file**. The name, version,
   vendor and icon are read from the file. Select entries and press **Publish**. Use the pencil to change any detail, like
   the description.
3. Copy the **address for Catalogue** shown under the catalogue:
   `https://you.example.org/catalogue/<id>/index.json`, or `.../catalogue/<id>/<token>/index.json` for a private one. The
   address uses `PHECLOUD_PUBLIC_URL` if set, else the address your browser used. Behind a reverse proxy, set
   `PHECLOUD_TRUSTED_PROXIES` (see [reverse-proxy.md](reverse-proxy.md)).
4. **Sources** (optional): add other lists by their `index.json` address. See [Other lists](#other-lists).

### On the phone

Catalogue reads the official list plus every address in `c:\data\pheget\indexes.txt`, one per line (`#` starts a comment).
Put your catalogue's address there. For a private catalogue, use the address with the token in it.

The phone checks the checksum of every download before installing it, and only shows apps built for its own processor.
If the same app id is in the official list and yours, the phone shows the official one, so give your own apps their own
ids.

## The library

All your installation files live in **one library folder**. Each catalogue publishes entries from it, and one file can be
in several catalogues.

Put `.sis`, `.sisx` and `.apk` files there, in any subfolders. Other files (`.exe`, `.msi`, `.deb`, `.rpm`, `.zip` and so
on) work too, but you type their details in yourself. Files and folders whose names start with a dot are ignored.

The library is scanned at start, every 15 minutes, and when you press **Rescan**:

- **New file:** a new entry, unpublished.
- **Changed file:** its details are read again. A published entry stays published and serves the new file.
- **Moved or renamed file:** still the same entry.
- **Removed file:** the entry is unpublished everywhere at once and marked **File missing**. Delete the entry, or put the
  file back and rescan. It is not published again on its own.
- **Unreadable file:** listed with the reason. You can publish it after filling in its details by hand.

**Upload a file** stores the file in the library's `uploads/` folder and scans it.

### What is read from a file

| file | what is read |
|---|---|
| SIS / SISX (Symbian 9) | name, vendor, version, app id (`uid-xxxxxxxx`), languages, target devices, processor, and the app icon |
| APK | app id, version, name, minimum Android version, processors, and the icon (PNG icons only) |
| anything else | the name from the file name, the platform from its extension; you enter the version |

The description is never read, because packages don't carry one: you write it. Nothing in a package is ever run or
installed on the server.

### Editing entries

You can change any detail of an entry: name, app id, version, summary, description, homepage, category, licence, authors,
platform, processors, boards and icon. Your changes are kept apart from what was read, so a rescan never loses them.

When the file itself changes: if it's the same app, your changes stay, except the version, which is always read from the
new file. If it's a different app (a different app id), your changes are dropped.

### Publishing

**Publish** and **Unpublish** act on the selected entries in the open catalogue. An entry needs an app id, a version and a
name to be published. One catalogue can't publish the same app id and version twice.

Deleting an entry removes it from every catalogue. Tick "also delete the file" to remove the file too; otherwise the next
scan finds it again.

## Settings

| variable | default | what |
|---|---|---|
| `PHECLOUD_CATALOGUE_DIR` | `/data/catalogue` | where the catalogue's files are kept (inside the data volume, so back it up with the rest) |
| `PHECLOUD_CATALOGUE_LIBRARY` | `<catalogue dir>/library` | the library folder inside the container |
| `PHECLOUD_CATALOGUE_LIBRARY_DIR` | | a folder on the host for the compose file to mount as the library |
| `PHECLOUD_CATALOGUE_SCAN_INTERVAL` | `900` | seconds between library scans; `0` scans only when you press Rescan |
| `PHECLOUD_CATALOGUE_MAX_FILE` | 2 GiB | the largest file, in bytes |

App ids must match `^[a-z0-9][a-z0-9.-]{1,62}$`. Private tokens are stored in the database as they are, not encrypted.

## The published list

It's the same format as the official list:

```json
{"format": 1, "generated": "2026-10-28T12:00:00Z",
 "catalogue": {"id": "mine", "name": "My catalogue"},
 "items": [ {"id": "my-app", "name": "...", "summary": "...", "category": "app", "license": "...",
             "source": {"type": "companion", "catalogue": "mine"},
             "releases": ["1.0"], "compatibility": {"arch": ["arm"]},
             "icon_url": "...", "screenshot_urls": [],
             "resolved": [{"tag": "1.0", "published": "2026-10-28T12:00:00Z", "asset": "my-app.sisx",
                           "url": "https://.../catalogue/mine/files/<sha256>/my-app.sisx", "size": 12345, "sha256": "<64 hex>"}]} ]}
```

A Symbian entry looks just like an official one, apart from `source.type`, which is `companion`.

### Other platforms

Two optional fields let a list carry apps for other systems. Phones ignore them.

- `platform` on an item: `symbian`, `android`, `windows`, `linux`, `macos`, `ios` or `other`. Missing means `symbian`.
- `package` on a release: the file type, like `sisx`, `apk`, `exe`, `deb` or `zip`. Missing means `sis` or `sisx`.

Both are guessed from the file name. For apps that aren't for Symbian, `compatibility.arch` holds names like `aarch64`,
`x86_64` or `any`, so a phone never offers them.

## Who can read a catalogue

- **Public:** `GET /catalogue/<id>/index.json` and its files, with no sign-in.
- **Private:** the same with the token in the address (`/catalogue/<id>/<token>/index.json`), or the token sent as
  `Authorization: Bearer <token>`. Wrong addresses get "not found", so nobody can tell the catalogue exists. Wrong tokens
  are limited to 8 a minute per address. **Make a new token** stops the old address at once. Use HTTPS outside your home
  network, since the token is part of the address.
- A file is only served if the catalogue lists it.
- **Owner API** (`/phe/catalogue...`): owner devices only, signed like the other owner calls. The calls are listed at the
  top of `internal/webui/catalogue.go`. Uploads are `multipart/form-data` to `/phe/catalogue/upload` with the fields
  `catalogue, app_id, version, name, file`, plus optional `summary, description, category, license, homepage, authors,
  platform, package, arch, boards, min_core, legacy, needs_platsec_hack, icon, screenshot`. An upload is published at once
  (send `publish=0` to stop that).

## Other lists

A source is any list in the same format: the official one, another Cloud Companion's catalogue (with its token in the
address, or typed as the source's token), or anything compatible. Only the owner can add sources.

**Syncing.** The server fetches each source on its catalogue's schedule (every 6 hours by default) or when you press
**Sync now**. Broken items are skipped and counted. If a fetch fails, the last good copy is kept and the source shows the
error.

**When two lists have the same app.** Each list has a priority: your own entries have the catalogue's priority (100 by
default), each source its own (50 by default). The **highest priority wins**, and the whole app comes from it. On a tie the
newest release wins. Versions aren't compared, so a higher-priority list wins even with an older version. The page shows
for each app which list won and why.

**Keeping copies.** Turn on **Keep copies of its files here** for a source, or for a single app, and the server downloads
its files when it syncs. A copy is kept only if its checksum matches the list; otherwise it is deleted and the source shows
**mismatch**. Icons and screenshots aren't copied.
