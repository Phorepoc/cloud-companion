# Files and photos

Cloud Companion can show the files and photos you keep in other services, next to its own. It can also share your files
with other apps, and with TVs and media players at home.

## Files from your other clouds

In **Connections → Add**, pick one of these:

- **Files: Nextcloud.** Type your Nextcloud's address and press **Sign in with Nextcloud**. Nextcloud opens in a new tab
  and asks you to approve Cloud Companion. You can take that access back any time in Nextcloud → Settings → Security. You
  can also paste an app password yourself, and sign in with your email address.
- **Files: WebDAV.** The folder's address, a user name and a password. Works with any WebDAV server: a NAS, ownCloud,
  Apache or nginx, a hosting provider.
- **Files: Seafile.** Your Seafile's address, email and password. If you use two-step login, use a Web API token instead
  (Seafile → Settings → Web API Auth Token). Each library shows as a folder. Encrypted libraries are left out.

Tick **Accept a certificate that cannot be checked** only for your own server with a self-made certificate.

Each account shows as a folder at the top of **Files**. Its files open, play and download on any device, read straight
from the service, and you can jump around in a video or song. These folders are read-only: uploading, renaming, deleting
and share links work only in Cloud Companion's own files.

**API for paired devices:** `GET /phe/files` lists the accounts at the top, with `source` and `readonly`. Their paths
start with `~<account id>/`. `POST /phe/files/ticket` gives a streaming link for a file.

## Photos

**Photos** shows your pictures and videos in one timeline, newest first and grouped by month, plus albums. It has two
sources:

- **Immich.** In **Connections → Add → Photos: Immich**, enter your Immich's address and an API key (Immich → Account
  settings → API keys). The timeline and albums come from Immich. The albums also show as folders in Files.
- **Photo folders.** In Files, a folder's menu has **Show in Photos** (owner only). Its photos and videos join the
  timeline, including those in folders inside it (up to four levels deep, 5000 files), and the folder becomes an album.
  The folder can be in Cloud Companion or in another service. **Photo folders** in Photos lists them and lets you remove
  them.

Photos is read-only.

**API for paired devices:** `GET /phe/photos` (the timeline, in pages with `before`), `GET /phe/photos/albums`,
`GET /phe/photos/album?src=&id=`, and `GET /phe/photos/img?t=&src=&id=&size=thumb|preview` for the pictures, with the
`ticket` from the listing as `t`.

## Using your files in other apps (WebDAV)

Cloud Companion is also a WebDAV server at `/dav/` on its web address. **Files → Use from other apps** shows the address.
File managers and phones open it like a network drive: Dolphin and Nautilus (`davs://`), Windows (Map network drive),
macOS (Connect to Server), iOS Files, rclone, and the WebDAV apps on Symbian and the N9.

Sign in with a phone login (**Connections → Messaging → Phone logins**). Use one login per device; it's the same one the
device's SIP and XMPP apps use, so removing it shuts the device out of all three. After a wrong password, each further try
waits a second longer.

You can read and change your own files there. Each of your other services (Nextcloud, WebDAV, Seafile, Immich albums) is a
read-only folder beside them; you can copy files from it into your own. Uploads have the same size limit as in Files.

## On TVs and media players (DLNA)

Cloud Companion can be a DLNA media server. Smart TVs, game consoles, receivers, Kodi, VLC, BubbleUPnP and the media apps
on the N9 and Symbian find it by themselves and play your music, videos and photos. It shares the folders in Files, yours
and your other services', showing only music, videos and pictures.

DLNA has no passwords: anyone on your network can browse and play what it shares. So it's off until you turn it on:

```yaml
services:
  phecloud:
    network_mode: host          # players find servers by multicast, which needs the home network itself
    environment:
      PHECLOUD_DLNA_LISTEN: ":8200"
      PHECLOUD_DLNA_NAME: "Living room cloud"   # the name TVs show; "Cloud Companion" when unset
```

With `network_mode: host`, Cloud Companion uses the machine's ports directly, so remove any `ports:` entries. If the server
can be reached from the internet, make sure port 8200 can't: keep it to your home network.
