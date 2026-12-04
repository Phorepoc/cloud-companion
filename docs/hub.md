# Hub: mail, calendar and contacts for old phones

The hub gives old phones mail, contacts and a calendar. It runs as the `hub` compose profile, next to Cloud Companion, with these
containers:

| Container | What it does | Licence |
|---|---|---|
| `phe-stalwart` | Stalwart: mail (IMAP, SMTP), calendar (CalDAV), contacts (CardDAV), JMAP, web admin | AGPL-3.0 |
| `phe-zpush` | Z-Push: Exchange ActiveSync for phones with "Mail for Exchange", backed by Stalwart | AGPL-3.0 |
| `phe-caddy` | HTTPS in front (the `tls` profile) | Apache-2.0 |
| `phe-legacytls` | optional older-TLS listener for old phones (the `hub-legacy` profile) | BSD-2-Clause |

Stalwart and Z-Push run unmodified in their own containers. Cloud Companion talks to them only over the network.

## Set up

```
sh deploy/hub/hub-init.sh                     # HUB_DOMAIN=hub.lan HUB_OWNER=owner by default (HUB_DOMAIN falls back to PHECLOUD_DOMAIN)
docker compose --profile hub up -d            # for later starts
```

`hub-init.sh`:

1. writes `deploy/hub/.env.hub` (readable by you only) with random secrets, and starts Stalwart;
2. finishes Stalwart's first-time setup (host name and mail domain) and saves the admin login in `.env.hub`;
3. creates the **owner account** (`owner@<domain>`, random password in `.env.hub`);
4. creates an API key for Cloud Companion and writes it to `deploy/hub/.env.phecloud`, so Cloud Companion never needs the owner
   password;
5. builds and starts Z-Push.

If it stops half way, run `docker compose --profile hub down -v`, delete `deploy/hub/.env.*`, and run it again.

## A password for each phone
Give every phone its own app password. You can revoke one without touching the others.

```
docker exec phe-cloud phecloud hub apppw add "old phone" [days]   # prints the user and password once
docker exec phe-cloud phecloud hub apppw list
docker exec phe-cloud phecloud hub apppw revoke <id>              # that phone can no longer sign in
docker exec phe-cloud phecloud hub status
```

App passwords look like `app_...` and are 43 characters long. Stalwart picks them, so you type one into the phone once. Revoking
takes effect at once for mail, contacts, calendar and ActiveSync. It does not wipe the phone.

## Addresses
Everything sits behind Caddy on one name:

```
CADDYFILE=./deploy/hub/Caddyfile.hub PHECLOUD_DOMAIN=<lan name or ip> docker compose --profile hub --profile tls up -d
```

- **At home (LAN)**: Caddy uses its own certificate authority (`tls internal`). Get its root certificate with
  `docker exec phe-caddy cat /data/caddy/pki/authorities/local/root.crt`.
- **On the internet**: remove `tls internal` and set `PHECLOUD_DOMAIN` to a domain name. Caddy gets a Let's Encrypt certificate.

| Path | Goes to |
|---|---|
| `/Microsoft-Server-ActiveSync` | Z-Push |
| `/.well-known/caldav`, `/.well-known/carddav` | Stalwart (redirects to `/dav/cal`, `/dav/card`) |
| `/dav/cal/<user>/default/`, `/dav/card/<user>/default/` | Stalwart; `<user>` is like `owner%40hub.lan` |
| `/jmap`, `/.well-known/jmap`, `/admin`, `/api`, `/auth`, `/oauth` and the OAuth discovery paths | Stalwart |
| everything else | the Cloud Companion web app |

Because `/auth` goes to Stalwart, Cloud Companion's passkey sign-in lives under `/passkey/`. For passkeys behind the hub's Caddy,
set `PHECLOUD_TRUSTED_PROXIES` to Caddy's address ([reverse-proxy.md](reverse-proxy.md)) and browse by domain name, not IP.

Desktop mail apps can use IMAPS (993) and SMTPS (465): uncomment the `ports` line in `docker-compose.hub.yml`. Mail from the
internet (port 25, MX records) is not set up.

## Old phones and TLS
Caddy accepts only modern TLS (1.2 and 1.3). Old phones, such as Symbian ones, only speak TLS 1.0, so they can't connect to it.
You have two choices:

1. **Plain HTTP through a tunnel (simplest).** If the phone reaches the server through a WireGuard tunnel, the tunnel already
   encrypts. Set `PHECLOUD_EAS_PLAIN_BIND` to the server's tunnel address; Z-Push then answers on port 8081. On the phone, turn
   SSL off and use port 8081. **Never** bind this to your home network or the internet.
2. **The legacy TLS listener.** Start it with `docker compose --profile hub --profile hub-legacy up -d`. It listens on port 8443
   (`PHECLOUD_LEGACY_TLS_PORT`), accepts TLS 1.0 to 1.2, and passes on ActiveSync only. Use it on your home network or in a tunnel,
   not on the internet. Install its certificate authority on the phone from `https://<host>:8443/ca.cer` (or `/ca.crt`).

## Phone settings (Mail for Exchange)
Set the account up by hand. Field names vary a little between phones.

| Setting | Plain HTTP in a tunnel | Legacy TLS listener | Modern phones (Caddy) |
|---|---|---|---|
| Server | the server's tunnel address | host name or LAN address | `hub.lan` or your domain |
| Port | `8081` | `8443` | `443` |
| Secure connection (SSL) | off | on (certificate authority installed) | on |
| Domain | empty | empty | empty |
| User name | `owner@hub.lan` (the full address) | same | same |
| Password | the app password from `hub apppw add` | same | same |
| Sync | contacts, calendar, tasks, mail; push on | same | same |

## Backup and restore
`phecloud hub backup <dir>` writes one folder, `hub-backup-<time>/`, with:

| File | What |
|---|---|
| `stalwart-data.tgz`, `stalwart-etc.tgz` | mail, contacts, calendars, accounts and settings. Stalwart stops for a few seconds while they are saved. |
| `phecloud.db` | Cloud Companion's database (devices, settings, and more), saved while it keeps running |
| `tls.crt`, `tls.key` | the server certificate (phones check its fingerprint) |
| `manifest.json` | what's in the backup, with a checksum for each file |

The folder holds your keys and secrets. Keep it on a disk you trust, or encrypt it before it leaves the machine.

The command uses `docker` (containers `phe-stalwart` and `phe-cloud`; change them with `PHE_STALWART`, `PHE_CLOUD`). On a host
without Go, use the helper image:

    docker build -t phe-backup:dev -f deploy/hub/Dockerfile.backup .
    docker run --rm -v /var/run/docker.sock:/var/run/docker.sock -v /srv/backups:/backup phe-backup:dev phecloud hub backup /backup

`phecloud hub restore <backup dir> [--prefix p-] [--force]` checks every file first and refuses a damaged backup. It then creates
the volumes `<p->stalwart-data`, `<p->stalwart-etc` and `<p->phecloud-data` and fills them. It won't overwrite volumes that hold
data unless you add `--force`. App passwords and the API key are part of the backup, so phones keep working.

**Before an update**, save a copy of the database: `sh deploy/hub/snapshot.sh [backup-dir] [container]`. Each run writes a new
file (`phehub-YYYYmmdd-HHMMSS.db`) and keeps the newest 10 (`KEEP=n` changes that). To restore one, stop Cloud Companion, copy the
file over `phecloud.db` in its data volume, and start it again.
