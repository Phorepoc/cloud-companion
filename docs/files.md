# Files and photos

Cloud Companion displays files and photos from your other services alongside its own. It can also share your files with
other apps over WebDAV, and with TVs and media players on your home network over DLNA.

## Add files from another cloud

1. Open **Connections → Add**.
2. Select one of the following and enter the details:

   | Connection | Details |
   |---|---|
   | **Files: Nextcloud** | Enter your Nextcloud address and select **Sign in with Nextcloud**. Nextcloud opens in a new tab and asks you to approve Cloud Companion. You can revoke this access in Nextcloud under **Settings → Security**. Alternatively, enter an app password yourself; you can sign in with your email address. |
   | **Files: WebDAV** | Enter the folder address, a user name and a password. Works with any WebDAV server, such as a NAS, ownCloud, Apache, nginx or a hosting provider. |
   | **Files: Seafile** | Enter your Seafile address, email address and password. If you use two-factor authentication, use a Web API token instead (Seafile → **Settings → Web API Auth Token**). Each library appears as a folder. Encrypted libraries are not shown. |
3. Select **Accept a certificate that cannot be checked** only for your own server with a self-signed certificate.

Each account appears as a folder at the top of **Files**. You can open, play and download its files on any device; they
are read directly from the service, and audio and video support seeking. These folders are read-only. Uploading,
renaming, deleting and share links are available only for files stored in Cloud Companion.

### API for paired devices

| Endpoint | Description |
|---|---|
| `GET /phe/files` | Lists the accounts at the top level, with `source` and `readonly`. Their paths start with `~<account id>/`. |
| `POST /phe/files/ticket` | Returns a streaming link for a file. |

<p align="center">
  <img src="images/files.png" width="720" alt="The Files page with the Documents, Music and Pictures folders">
  <br><sub>**Files**, with your own folders and one folder for each connected account.</sub>
</p>

## Photos

**Photos** shows your pictures and videos in one timeline, newest first and grouped by month, and lists your albums.
Photos is read-only and has two sources:

- **Immich.** Open **Connections → Add → Photos: Immich** and enter your Immich address and an API key (in Immich:
  **Account settings → API keys**). The timeline and albums come from Immich. Albums also appear as folders in **Files**.
- **Photo folders.** In **Files**, open a folder's menu and select **Show in Photos** (owner only). The photos and videos
  in the folder, and in its subfolders up to four levels deep and up to 5000 files, are added to the timeline, and the
  folder becomes an album. The folder can be in Cloud Companion or in another service. To view or remove photo folders,
  open **Photo folders** in **Photos**.

### API for paired devices

| Endpoint | Description |
|---|---|
| `GET /phe/photos` | The timeline, in pages. Use `before` to request the next page. |
| `GET /phe/photos/albums` | The list of albums. |
| `GET /phe/photos/album?src=&id=` | The contents of one album. |
| `GET /phe/photos/img?t=&src=&id=&size=thumb\|preview` | A picture. Pass the `ticket` from the listing as `t`. |

## Use your files in other apps (WebDAV)

Cloud Companion is a WebDAV server at `/dav/` on its web address. To view the address, open **Files → Use from other
apps**. File managers and phones open it as a network drive, including Dolphin and Nautilus (`davs://`), Windows (**Map
network drive**), macOS (**Connect to Server**), iOS Files, rclone, and WebDAV apps on Symbian and the N9.

Sign in with a phone login (**Connections → Messaging → Phone logins**). Create one login per device. The device's SIP
and XMPP apps use the same login, so removing it signs the device out of all three. After each wrong password, the next
attempt is delayed by one more second.

You can read and change your own files. Each connected service (Nextcloud, WebDAV, Seafile and Immich albums) appears as
a read-only folder, from which you can copy files into your own. Uploads have the same size limit as in **Files**.

## Play on TVs and media players (DLNA)

Cloud Companion can act as a DLNA media server. Smart TVs, game consoles, receivers, Kodi, VLC, BubbleUPnP and the media
apps on the N9 and Symbian discover it automatically and play your music, videos and photos. It shares the folders in
**Files**, including those from your other services, and shows only music, videos and pictures.

DLNA has no authentication: anyone on your network can browse and play the shared media. For this reason, DLNA is off by
default.

### Turn on DLNA

1. In `docker-compose.yml`, add the following to the `phecloud` service:

   ```yaml
   services:
     phecloud:
       network_mode: host          # players find servers by multicast, which needs the home network itself
       environment:
         PHECLOUD_DLNA_LISTEN: ":8200"
         PHECLOUD_DLNA_NAME: "Living room cloud"   # the name TVs show; "Cloud Companion" when unset
   ```
2. Remove any `ports:` entries from the service. With `network_mode: host`, Cloud Companion uses the host's ports
   directly.
3. If the server is reachable from the internet, block port 8200 from outside your home network.

| Variable | Description |
|---|---|
| `PHECLOUD_DLNA_LISTEN` | Address on which the DLNA server listens, for example `:8200`. DLNA is off when unset. |
| `PHECLOUD_DLNA_NAME` | Name that TVs and players display. Default: `Cloud Companion`. |
