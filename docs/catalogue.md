<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# App catalogue

Catalogue is the app store on Phorepoc phones. It reads the official app list at
<https://phorepoc.github.io/index/index.json>. Cloud Companion can publish your own list in the same format: you add
installation files, and Cloud Companion publishes an `index.json` file with the size and SHA-256 checksum of each file. It
can also import other lists, such as the official list or another person's catalogue, and store copies of their files, so
that your phone downloads everything from one server.

## Create a catalogue

1. In the web app, open **Catalogue**. This page is available to the owner only.
2. Create a catalogue and choose **public** or **private**. A public catalogue can be read by anyone who has its address.
   The address of a private catalogue contains a secret token.
3. Add apps in one of these ways:
   - Copy the files to the library folder and select **Rescan**.
   - Select **Upload a file**.

   The name, version, vendor and icon are read from each file.
4. Select the entries and select **Publish**. To change a detail such as the description, select the pencil icon.
5. Copy the **address for Catalogue** shown under the catalogue. It has the form
   `https://you.example.org/catalogue/<id>/index.json`, or `.../catalogue/<id>/<token>/index.json` for a private
   catalogue.
6. Optionally, add other lists as sources. See [Import other lists](#import-other-lists).

The address uses `PHECLOUD_PUBLIC_URL` if it is set, and otherwise the address your browser used. Behind a reverse proxy,
set `PHECLOUD_TRUSTED_PROXIES` (see [Configure a reverse proxy](reverse-proxy.md)).

<p align="center">
  <img src="images/catalogue.png" width="720" alt="The Catalogue page in Settings, with a New catalogue button">
  <br><sub>**Settings → Catalogue**.</sub>
</p>

## Add the catalogue to a phone

Catalogue on the phone reads the official list and every address in `c:\data\pheget\indexes.txt`.

1. Open `c:\data\pheget\indexes.txt` on the phone. The file contains one address per line; lines that start with `#` are
   comments.
2. Add your catalogue's address. For a private catalogue, use the address that contains the token.

The phone verifies the checksum of every download before installing it, and shows only apps built for its processor. If
the official list and your catalogue contain the same app ID, the phone shows the official entry, so give your own apps
unique IDs.

## Manage the library

All installation files are stored in one library folder. Each catalogue publishes entries from the library, and one file
can belong to several catalogues.

The library accepts `.sis`, `.sisx` and `.apk` files in any subfolder. Other files, such as `.exe`, `.msi`, `.deb`, `.rpm`
and `.zip`, are accepted, but you enter their details manually. Files and folders whose names start with a dot are
ignored.

The library is scanned at start-up, every 15 minutes, and when you select **Rescan**. A scan handles files as follows:

| File | Result |
|---|---|
| New | A new, unpublished entry is created. |
| Changed | Its details are read again. A published entry remains published and serves the new file. |
| Moved or renamed | The entry is kept. |
| Removed | The entry is unpublished from every catalogue and marked **File missing**. Delete the entry, or restore the file and rescan. The entry is not published again automatically. |
| Unreadable | The entry is listed with the reason. You can publish it after you enter its details manually. |

**Upload a file** stores the file in the library's `uploads/` folder and scans it.

### Details read from files

| File type | Details read |
|---|---|
| SIS and SISX (Symbian 9) | Name, vendor, version, app ID (`uid-xxxxxxxx`), languages, target devices, processor and app icon. |
| APK | App ID, version, name, minimum Android version, processors and icon (PNG icons only). |
| Other | Name from the file name and platform from the extension. You enter the version. |

Packages do not contain a description, so you write it yourself. Cloud Companion never runs or installs package contents
on the server.

### Edit an entry

You can change an entry's name, app ID, version, summary, description, homepage, category, licence, authors, platform,
processors, boards and icon. Your changes are stored separately from the details read from the file, so a rescan keeps
them.

When the file changes and contains the same app, your changes are kept, except the version, which is always read from the
new file. When the file contains a different app ID, your changes are discarded.

### Publish an entry

**Publish** and **Unpublish** apply to the selected entries in the open catalogue. To be published, an entry needs an app
ID, a version and a name. A catalogue cannot publish the same app ID and version twice.

Deleting an entry removes it from every catalogue. To delete the file as well, select **also delete the file**; otherwise
the next scan adds the file again.

## Settings

| Variable | Description |
|---|---|
| `PHECLOUD_CATALOGUE_DIR` | Folder for catalogue files, inside the data volume so it is backed up with your other data. Default: `/data/catalogue`. |
| `PHECLOUD_CATALOGUE_LIBRARY` | Library folder inside the container. Default: `<catalogue dir>/library`. |
| `PHECLOUD_CATALOGUE_LIBRARY_DIR` | Host folder that the compose file mounts as the library. |
| `PHECLOUD_CATALOGUE_SCAN_INTERVAL` | Seconds between library scans. `0` scans only when you select **Rescan**. Default: `900`. |
| `PHECLOUD_CATALOGUE_MAX_FILE` | Maximum file size, in bytes. Default: 2 GiB. |

App IDs must match `^[a-z0-9][a-z0-9.-]{1,62}$`. Private tokens are stored unencrypted in the database.

## Published list format

The published list uses the same format as the official list:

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

A Symbian entry is identical to an official entry, except that `source.type` is `companion`.

### Apps for other platforms

Two optional fields describe apps for other operating systems. Phones ignore them.

| Field | Description |
|---|---|
| `platform` (item) | `symbian`, `android`, `windows`, `linux`, `macos`, `ios` or `other`. Default: `symbian`. |
| `package` (release) | The file type, such as `sisx`, `apk`, `exe`, `deb` or `zip`. Default: `sis` or `sisx`. |

Both fields are derived from the file name. For apps that are not for Symbian, `compatibility.arch` contains values such as
`aarch64`, `x86_64` or `any`, so phones never offer them.

## Access control

| Access | Description |
|---|---|
| Public catalogue | `GET /catalogue/<id>/index.json` and the listed files require no sign-in. |
| Private catalogue | The token is required, either in the address (`/catalogue/<id>/<token>/index.json`) or as `Authorization: Bearer <token>`. |
| Files | A file is served only if the catalogue lists it. |
| Owner API | `/phe/catalogue...` accepts only devices that can manage Cloud Companion, with requests signed like other owner requests. |

For a private catalogue, wrong addresses return "not found", so the catalogue's existence is not revealed. Wrong tokens are
limited to 8 per minute per address. **Make a new token** invalidates the old address immediately. Because the token is
part of the address, use HTTPS outside your home network.

The owner API calls are listed at the top of `internal/webui/catalogue.go`. To upload a file, send `multipart/form-data` to
`/phe/catalogue/upload` with the fields `catalogue, app_id, version, name, file`, and optionally `summary, description,
category, license, homepage, authors, platform, package, arch, boards, min_core, legacy, needs_platsec_hack, icon,
screenshot`. Uploaded entries are published immediately; send `publish=0` to prevent this.

## Import other lists

A source is any list in the same format: the official list, another Cloud Companion catalogue, or any compatible list. For
a private catalogue, include the token in the address or enter it as the source's token. Only the owner can add sources.

### Synchronization

The server fetches each source on its catalogue's schedule (default: every 6 hours) and when you select **Sync now**.
Invalid items are skipped and counted. If a fetch fails, the last valid copy is kept and the source shows the error.

### Priority

Each list has a priority. Your own entries use the catalogue's priority (default: 100), and each source has its own
priority (default: 50). When several lists contain the same app, the list with the highest priority provides the whole
app. If priorities are equal, the newest release is used. Versions are not compared, so a list with higher priority is
used even if its version is older. The page shows which list provides each app and why.

### File copies

To store a source's files on the server, turn on **Keep copies of its files here** for the source or for a single app. The
server downloads the files during synchronization. A copy is kept only if its checksum matches the list; otherwise it is
deleted and the source shows **mismatch**. Icons and screenshots are not copied.
