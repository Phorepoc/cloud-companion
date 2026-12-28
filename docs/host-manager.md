# Cloud Companion on a board

You can run Cloud Companion on a small board, such as a Raspberry Pi, without using Docker directly. You flash an image,
complete setup from a web page on your phone or computer, and then turn features on and off in Cloud Companion's
**Settings**.

A program on the board called the **manager** (`phehost`) performs all Docker and system operations. Cloud Companion has
no direct access to Docker; it sends requests to the manager through a private socket, which limits the damage a
compromise of Cloud Companion can cause.

## Before you begin

| Hardware | Installation method |
|---|---|
| Raspberry Pi 4 or 5 | Flash the Raspberry Pi image. |
| Debian or Ubuntu machine (arm64 or amd64) | Run the install script. |

Each feature states how much memory it needs, and some features run only on amd64. Setup and the **Features** page offer
only the features your hardware supports. For example, Browser requires 8 GB of memory, and Android requires 4 GB.

## Install Cloud Companion on a board

**On a Raspberry Pi 4 or 5**

1. Download `cloud-companion-raspberry-pi-vX.Y.Z.img.gz` from the newest [release](https://github.com/Phorepoc/cloud-companion/releases) that has it. Releases without changes to the image do not have one.
2. Flash the image with Raspberry Pi Imager. You can add your Wi-Fi details in Raspberry Pi Imager.

The image has no login account. You manage the board from the setup page and from Cloud Companion.

**On a Debian or Ubuntu machine**

1. Run:

   ```
   curl -fsSL https://github.com/phorepoc/cloud-companion/releases/latest/download/install.sh | sudo sh
   ```

2. Open `http://<machine>/` in a browser.

The script does not change the machine's host name or network configuration.

### Boot from an SSD

SD cards wear out under the frequent small writes of a server. When possible, flash the image onto a USB SSD (Raspberry
Pi 4 or 5) or an NVMe drive (Raspberry Pi 5) and boot from it. The setup page displays a warning when the board runs from
an SD card.

When the board runs from an SD card, it reduces writes to the card: swap and `/tmp` are kept in memory, system logs are
kept in memory and written to the card every hour, and container logs are size-limited. Your data, including the
database, mail and files, is still written to the card.

## Set up the board

1. Start the board. It appears on your network as `cloud-companion.local`.
2. If the board has no network connection, it opens an open Wi-Fi network named **Cloud setup** after about 90 seconds.
   Join this network; your phone displays the setup page. Select your Wi-Fi network, then reconnect to that network and
   open `http://cloud-companion.local`.
3. Enter the **setup code**. To set a code, rename `cloud-setup.txt.example` on the card's boot partition to
   `cloud-setup.txt` and edit the code in it. If no code is set, anyone who opens the page within 30 minutes of start-up
   can set up the board.
4. Choose a **recovery passphrase**, the features you want, and your time zone. Setup requires an internet connection to
   download and start the components, and displays its progress.
5. Optional: with the features, select **Also use Tailscale** to add an address that works away from home. When the
   download is done, the page [connects the board to Tailscale](tailscale.md#connect-in-the-first-setup).
6. When Cloud Companion is ready, the page opens it at `https://cloud-companion.local`, and you are signed in.

The board serves Cloud Companion over HTTPS from the start, with certificates it makes itself. Browsers warn, because
they don't know the board's root certificate. The setup page shows its SHA-256 fingerprint, so you can compare it with
the one your browser shows, and has a **Download certificate** button: install the certificate on a phone or computer
as a trusted certificate, and the warning stops for good. The Android app connects only to a server whose certificate
the phone trusts, so install it on the phone before you connect the app.

If you tell a browser to go on past the warning instead, it remembers the one certificate it saw, for the name or
address you used. The board keeps each certificate for 820 days and replaces it after about 18 months, and the browser
then warns again. A page that is open at that time can lose its connection and then says that it can't reach your
server: select **Try again**, and the browser shows its warning.

If the board restarts before you have opened Cloud Companion for the first time, open `http://cloud-companion.local` again
and enter the recovery passphrase. The page then takes you to Cloud Companion.

After that, `http://cloud-companion.local` sends you to the HTTPS address. You can turn HTTPS off in Settings,
Features; Cloud Companion is then at `http://cloud-companion.local:8080`.

To use Cloud Companion away from home at an address without this warning, add Tailscale in setup or later. The address at
home stays, and is your way in if Tailscale has a problem. See [Tailscale](tailscale.md).

## Turn on a feature

1. Open **Settings → Features**. This page is available to the owner only.
2. Turn on the switch for the feature. If the feature requires settings, enter them when prompted. The page displays the
   progress.

Turning a feature off stops it and keeps its data. If a change fails, the board returns to its previous state.

Each installed feature shows how it is doing. If a feature stops working, its row says **Not working** and what happened;
select it to see its containers and their latest log lines. **Parked** means the feature is stopped while nobody uses it
and starts again when you open it, as Android apps do. A feature that stops working never stops Cloud Companion or an
update.

### Feature definitions

Each feature is defined in a file in `deploy/features/`, which names the compose files and profiles it enables:

```yaml
id: postgres
title: PostgreSQL database
files: [docker-compose.db.yml]   # extra compose files
profiles: [db-postgres]
conflicts: [mariadb]
needs: { memory: 256M }          # and arch: [amd64] where it only runs there
# in-setup: true                 # always switched on by setup (HTTPS); after-setup: true: only after setup
settings:                        # generate: made by the manager; secret: never shown back
  - { key: password, label: Database password, env: PHECLOUD_DB_PASSWORD, generate: true, secret: true }
env:
  PHECLOUD_DB: postgres://phecloud:${PHECLOUD_DB_PASSWORD}@postgres:5432/phecloud?sslmode=disable
url: https://www.postgresql.org/ # the service's website: the card's "More info"
logo: postgresql                 # a Simple Icons slug; without one the card shows the title's initial
```

After adding or changing a `logo`, run `node --experimental-strip-types web/scripts/logos.ts` from `web/` to update
`internal/host/logos.json`. The logos and their licences are listed in `web/public/LOGOS.md`.

## Back up and restore

**Settings → Backups** (owner only) turns on nightly backups of Cloud Companion's database and files, mail, chats, the data
of every feature, and the board's own settings. Backups are made with [restic](https://restic.net).

| Setting | Description |
|---|---|
| Destination | A USB disk connected to the board (mounted only during the backup and never formatted), an SFTP server, S3-compatible storage, or a restic REST server. For SFTP, the board displays its public key for you to add to `authorized_keys`. |
| Backup password | Encrypts the backups. Minimum: 10 characters. Backups cannot be read without it; store it securely. |
| Time | The daily backup time. Default: 03:30. Cloud Companion stops for one to two minutes during the backup. |

The board keeps 7 daily, 4 weekly and 6 monthly backups, and checks the backups every Sunday.

To restore a backup:

1. Set up a new board, and select **Restore from a backup** on the setup page.
2. Select the backup destination and enter the backup password.
3. Select a backup.

All data is restored, and your devices continue to work without pairing again. If you use Tailscale, the setup page asks
you to connect the new board to it: the old board's Tailscale identity is not in the backup. If you didn't use it before,
select **Also use Tailscale** when you choose the backup.

## Update Cloud Companion

**Settings → Updates** shows whether a new version is available. Updates are downloaded only from this project's GitHub
releases, over HTTPS. When automatic updates are on (the default), new versions install at night, after the backup. To
install an update immediately, select **Update now**.

During an update, the board:

1. Makes a backup, if backups are on. If the backup fails, the update stops and nothing changes.
2. Downloads and verifies the new files.
3. Starts the new version and waits up to ten minutes for Cloud Companion to work. Features are not waited for: if one
   does not start, the Features page shows it.

If Cloud Companion does not start, the board restores the previous version and the page reports the failure. No data is
lost.

Debian security updates install automatically. The board never restarts on its own.

## Turn on SSH

SSH is off by default.

1. Open **Settings → System** and turn on SSH.
2. The first time, choose a user name and a password of at least 10 characters.
3. From your home network, run:

   ```
   ssh <name>@cloud-companion.local
   ```

The account can use `sudo`. Turning SSH off locks the account and stops the SSH service.

## Recovery

If Cloud Companion does not work for 5 minutes, the setup page is available again on port 80, protected by your recovery
passphrase. From this page you can restart Cloud Companion, read its logs or restart the board. The page closes when Cloud
Companion works again.

## Manager API

Cloud Companion communicates with the manager over a Unix socket that only the Cloud Companion container can reach, and
forwards only the owner's requests. The API uses JSON over HTTP.

| Method and path | Description |
|---|---|
| `GET /v1/system` | Returns the board, memory, disk, storage type (`sd`, `usb` or `nvme`) and versions. |
| `GET /v1/features` | Returns every feature, whether it is on, and whether the board can run it. |
| `GET /v1/features/status` | Returns how each installed feature is doing: its containers (running, starting, parked, restarting, stopped), exit codes, restarts, last start, a plain message and the end of the logs of the containers that are not well. |
| `POST /v1/features/{id}` | Turns a feature on with its settings. Returns a job. |
| `DELETE /v1/features/{id}` | Turns a feature off. |
| `GET /v1/tailscale` | Returns the state of the Tailscale connection: the sign-in link, account, name, addresses, HTTPS and when the sign-in ends. |
| `POST /v1/tailscale/connect` | Connects with `{name, authKey, renew}`, all optional. Returns the sign-in link, or the connection when an auth key is given. |
| `PUT /v1/tailscale/name`, `POST /v1/tailscale/disconnect` | Renames the machine on the tailnet; signs it out. |
| `GET`, `PUT /v1/backup` | Returns the backup settings (without secrets) and the SFTP key; changes the settings. |
| `POST /v1/backup/run` | Starts a backup. |
| `GET /v1/backup/snapshots` | Returns the existing backups. |
| `GET /v1/backup/usb` | Returns the USB disks available for backups. |
| `GET`, `PUT /v1/ssh` | Returns or changes the SSH settings. |
| `GET`, `PUT /v1/update` | Returns whether an update is available; turns automatic updates on or off. |
| `POST /v1/update/check`, `POST /v1/update` | Checks for an update; installs it. |
| `GET /v1/jobs`, `GET /v1/jobs/{id}` | Returns the progress of running jobs. |
