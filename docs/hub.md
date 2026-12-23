# Hub

The hub provides mail, contacts and calendars for older phones. It runs as the `hub` Docker Compose profile alongside Cloud
Companion and consists of the following containers:

| Container | Description | Licence |
|---|---|---|
| `phe-stalwart` | Stalwart: mail (IMAP, SMTP), calendars (CalDAV), contacts (CardDAV), JMAP and web administration. | AGPL-3.0 |
| `phe-zpush` | Z-Push: Exchange ActiveSync for phones with Mail for Exchange, backed by Stalwart. | AGPL-3.0 |
| `phe-caddy` | HTTPS front end (the `tls` profile). | Apache-2.0 |
| `phe-legacytls` | Optional listener that accepts older TLS versions for older phones (the `hub-legacy` profile). | BSD-2-Clause |

Stalwart and Z-Push run unmodified in their own containers. Cloud Companion communicates with them only over the network.

## Set up the hub

1. Run the setup script:

   ```
   sh deploy/hub/hub-init.sh
   ```

   Defaults: `HUB_DOMAIN=hub.lan` and `HUB_OWNER=owner`. If `HUB_DOMAIN` is not set, `PHECLOUD_DOMAIN` is used.

2. For all later starts, run:

   ```
   docker compose --profile hub up -d
   ```

The setup script does the following:

1. Writes `deploy/hub/.env.hub`, readable only by you, with random secrets, and starts Stalwart.
2. Completes Stalwart's initial setup (host name and mail domain) and saves the administrator login in `.env.hub`.
3. Creates the owner account, `owner@<domain>`, with a random password stored in `.env.hub`.
4. Creates an API key for Cloud Companion and writes it to `deploy/hub/.env.phecloud`, so that Cloud Companion never needs the
   owner password.
5. Builds and starts Z-Push.

If the script stops before it finishes, run `docker compose --profile hub down -v`, delete `deploy/hub/.env.*`, and run the
script again.

## Create an app password for each phone

Give each phone its own app password, so that you can revoke one without affecting the others.

```
docker exec phe-cloud phecloud hub apppw add "old phone" [days]   # prints the user and password once
docker exec phe-cloud phecloud hub apppw list
docker exec phe-cloud phecloud hub apppw revoke <id>              # the phone can no longer sign in
docker exec phe-cloud phecloud hub status
```

App passwords start with `app_` and are 43 characters long. Stalwart generates them, and you enter each one on its phone
once. Revoking an app password takes effect immediately for mail, contacts, calendars and ActiveSync. It does not erase data
on the phone.

## Addresses

All services are available through Caddy under one name. To start the hub with Caddy, run:

```
CADDYFILE=./deploy/hub/Caddyfile.hub PHECLOUD_DOMAIN=<lan name or ip> docker compose --profile hub --profile tls up -d
```

- **On your local network**, Caddy uses its own certificate authority (`tls internal`). To get its root certificate, run
  `docker exec phe-caddy cat /data/caddy/pki/authorities/local/root.crt`.
- **On the internet**, remove `tls internal` and set `PHECLOUD_DOMAIN` to a domain name. Caddy obtains a Let's Encrypt
  certificate.

| Path | Destination |
|---|---|
| `/Microsoft-Server-ActiveSync` | Z-Push |
| `/.well-known/caldav`, `/.well-known/carddav` | Stalwart, which redirects to `/dav/cal` and `/dav/card` |
| `/dav/cal/<user>/default/`, `/dav/card/<user>/default/` | Stalwart. `<user>` has the form `owner%40hub.lan`. |
| `/jmap`, `/.well-known/jmap`, `/admin`, `/api`, `/auth`, `/oauth` and the OAuth discovery paths | Stalwart |
| All other paths | The Cloud Companion web app |

Because `/auth` is routed to Stalwart, Cloud Companion's passkey sign-in uses `/passkey/`. To use passkeys behind the hub's
Caddy, set `PHECLOUD_TRUSTED_PROXIES` to Caddy's address (see [Reverse proxy](reverse-proxy.md)), and open the web app by
domain name, not by IP address.

Desktop mail apps can use IMAPS (port 993) and SMTPS (port 465) after you uncomment the `ports` line in
`docker-compose.hub.yml`. Incoming mail from the internet (port 25 and MX records) is not configured.

## Connect older phones

Caddy accepts only TLS 1.2 and 1.3. Older phones, such as Symbian phones, support only TLS 1.0 and cannot connect to it. Use
one of the following methods:

- **Plain HTTP through a tunnel.** If the phone reaches the server through a WireGuard tunnel, the tunnel provides the
  encryption. Set `PHECLOUD_EAS_PLAIN_BIND` to the server's tunnel address; Z-Push then answers on port 8081. On the phone,
  turn SSL off and use port 8081. Never bind this listener to your home network or the internet.
- **The legacy TLS listener.** Start it with `docker compose --profile hub --profile hub-legacy up -d`. It listens on port
  8443 (set by `PHECLOUD_LEGACY_TLS_PORT`), accepts TLS 1.0 to 1.2, and forwards ActiveSync only. Use it on your home network
  or through a tunnel, not on the internet. Install its certificate authority on the phone from `https://<host>:8443/ca.cer`
  or `https://<host>:8443/ca.crt`.

### Phone settings (Mail for Exchange)

Set up the account manually. Field names vary slightly between phones.

| Setting | Plain HTTP through a tunnel | Legacy TLS listener | Current phones (Caddy) |
|---|---|---|---|
| Server | The server's tunnel address | Host name or local network address | `hub.lan` or your domain |
| Port | `8081` | `8443` | `443` |
| Secure connection (SSL) | Off | On, with the certificate authority installed | On |
| Domain | Empty | Empty | Empty |
| User name | `owner@hub.lan` (the full address) | Same | Same |
| Password | The app password from `hub apppw add` | Same | Same |
| Sync | Contacts, calendar, tasks and mail, with push on | Same | Same |

## Files and pictures in mail

The Mail page and the Android app read mail through Cloud Companion, never from the hub directly. These rules apply to
every message:

**Files**

- A file is asked for by its message and its place in that message. Nothing else can be fetched that way.
- A file is always sent as a download. It is never shown in the page, whatever kind its sender gave it. In the Android
  app, a file that would run or install something when opened (a page, a script, an app) can only be saved.
- A file's name is made safe: folders, control characters and characters that change the direction of text are removed,
  and the name is cut to 120 characters.
- A file can be up to 25 MB. A message can carry up to 20 files and 25 MB in all.
- A file you attach is kept on the server for two hours, until you send the message.

**Pictures**

- A message opens without its pictures. They are fetched only when you choose **Show pictures**, for that message, that
  one time.
- Your device never fetches a picture. The server fetches it and puts it into the message, so a sender learns nothing
  about your device: not its address, and not its browser. A sender can still see that your server fetched the picture,
  and when.
- The server sends no cookies, no referrer and no sign-in with the request, and follows up to three redirects.
- Only `http` and `https` addresses on ports 80 and 443 are fetched. Addresses on your own network, on the server itself
  and other private or reserved addresses are refused, also after a redirect.
- Only PNG, JPEG, GIF and WebP pictures are shown, recognised by their content and not by what the sender says. SVG is
  refused.
- A picture can be up to 2 MB. A message can show up to 20 pictures from the internet and 6 MB in all. A picture that
  takes longer than 10 seconds is left out.
- Pictures sent inside the message follow the same rules for kind and size.

The page tells you how many pictures were left out.

## Backup and restore

### Back up

`phecloud hub backup <dir>` writes one folder, `hub-backup-<time>/`, with the following files:

| File | Contents |
|---|---|
| `stalwart-data.tgz`, `stalwart-etc.tgz` | Mail, contacts, calendars, accounts and settings. Stalwart stops for a few seconds while they are saved. |
| `phecloud.db` | The Cloud Companion database, including devices and settings. Cloud Companion keeps running while it is saved. |
| `tls.crt`, `tls.key` | The server certificate, whose fingerprint phones check. |
| `manifest.json` | A list of the backup's contents, with a checksum for each file. |

The backup folder contains your keys and secrets. Store it on a trusted disk, or encrypt it before it leaves the server.

The command uses `docker` and the containers `phe-stalwart` and `phe-cloud`. To use other container names, set `PHE_STALWART`
and `PHE_CLOUD`. On a host without Go, use the helper image:

```
docker build -t phe-backup:dev -f deploy/hub/Dockerfile.backup .
docker run --rm -v /var/run/docker.sock:/var/run/docker.sock -v /srv/backups:/backup phe-backup:dev phecloud hub backup /backup
```

### Restore

`phecloud hub restore <backup dir> [--prefix p-] [--force]` checks every file first and refuses a damaged backup. It then
creates the volumes `<p->stalwart-data`, `<p->stalwart-etc` and `<p->phecloud-data` and fills them. It does not overwrite
volumes that contain data unless you add `--force`. App passwords and the API key are included in the backup, so phones
continue to work after a restore.

### Save a database snapshot before an update

1. Before you update, run `sh deploy/hub/snapshot.sh [backup-dir] [container]`. Each run writes a new file,
   `phehub-YYYYmmdd-HHMMSS.db`, and keeps the 10 newest files. To keep a different number, set `KEEP=n`.
2. To restore a snapshot, stop Cloud Companion, copy the file over `phecloud.db` in its data volume, and start Cloud
   Companion again.
