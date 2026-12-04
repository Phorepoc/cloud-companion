# Running Cloud Companion on a board

You can run Cloud Companion on a small board, like a Raspberry Pi, without touching Docker. Flash a card, power the board
on, open a page on your phone or laptop and answer a few questions. After that you switch features on and off in Cloud
Companion's Settings.

A small program on the board, the **manager** (`phehost`), does the work. It is the only part that touches Docker and the
system. Cloud Companion asks it for things through a private socket and never gets Docker itself, so a break-in to Cloud
Companion doesn't hand over the whole board.

## What you can run it on

| machine | how |
|---|---|
| Raspberry Pi 4 or 5 | flash the Raspberry Pi image |
| any Debian or Ubuntu machine (arm64 or amd64) | run the install script |

Each feature says how much memory it needs, and a few only run on amd64. Setup and the Features page only offer what your
machine can run. For example, the browser needs an 8 GB board and Android apps need an amd64 machine.

## Installing

**Raspberry Pi 4 or 5:** download `cloud-companion-raspberry-pi-vX.Y.Z.img.xz` from the release page and flash it with
Raspberry Pi Imager, which can also add your Wi-Fi details. The image has no login: you run the board from the setup page and
from Cloud Companion.

**Any Debian or Ubuntu machine:**

```
curl -fsSL https://github.com/phorepoc/cloud-companion/releases/latest/download/install.sh | sudo sh
```

Then open `http://<machine>/`. The script leaves the machine's name and network alone.

### Booting from an SSD

SD cards wear out under a server's constant small writes. If you can, boot a Pi from a USB SSD (Pi 4 or 5) or NVMe (Pi 5):
flash the same image onto it. The setup page warns you when the board runs from an SD card.

On a card, the board spares it where it can: swap and `/tmp` live in memory, system logs are kept in memory and saved to the
card every hour, and container logs are capped. Your data (database, mail, files) is still written to the card.

## First start

1. The board starts and calls itself `cloud-companion.local` on your network.
2. If it has no network (no cable, no Wi-Fi details), after about 90 seconds it opens its own open Wi-Fi called
   **Cloud setup**. Join it and your phone shows the setup page. Pick your Wi-Fi network there, then go back to that
   network and open `http://cloud-companion.local`.
3. The setup page asks for the **setup code**. To set one, rename `cloud-setup.txt.example` on the card's boot partition to
   `cloud-setup.txt` and change the code. Without a code, the first person to open the page within 30 minutes of start-up
   can set the board up.
4. Choose a **recovery passphrase**, the features you want and your time zone. Setup needs the internet: it downloads and
   starts everything, showing its progress.
5. When Cloud Companion is ready, the page sends you there, already signed in.

## Features

Settings, **Features** (owner only) lists each feature with a switch, what it does and what it needs. Switching one on may
ask for a few settings first, and shows its progress. Switching one off stops it but keeps its data. If a change fails, the
board goes back to how it was.

Each feature is a file in `deploy/features/`. It names the parts of the compose files it turns on:

```yaml
id: postgres
title: PostgreSQL database
files: [docker-compose.db.yml]   # extra compose files
profiles: [db-postgres]
conflicts: [mariadb]
needs: { memory: 256M }          # and arch: [amd64] where it only runs there
settings:                        # generate: made by the manager; secret: never shown back
  - { key: password, label: Database password, env: PHECLOUD_DB_PASSWORD, generate: true, secret: true }
env:
  PHECLOUD_DB: postgres://phecloud:${PHECLOUD_DB_PASSWORD}@postgres:5432/phecloud?sslmode=disable
```

## Backups

Settings, **Backups** (owner only) turns on nightly backups of everything: Cloud Companion's database and files, mail,
chats, every feature's data and the board's own settings. Backups are made with [restic](https://restic.net).

- **Where:** a USB disk plugged into the board (only mounted for the backup, never formatted), an SFTP server (the board
  shows you its key to add to `authorized_keys`), S3-compatible storage, or a restic REST server.
- **Encrypted** with a backup password of at least 10 characters. Without it nobody can read the backups, so keep it safe.
- **When:** once a day at the time you choose (03:30 by default). Cloud Companion stops for a minute or two during the copy
  and starts again afterwards.
- **Kept:** 7 daily, 4 weekly and 6 monthly backups. On Sundays the backups are also checked.
- **Restore:** set up a new board and choose **Restore from a backup** on the setup page. Pick the place, enter the
  password and choose a backup. Everything comes back, and your devices keep working without pairing again.

## Updates

Settings, **Updates** shows whether a new version is out. Updates come only from this project's GitHub releases, over
HTTPS. With automatic updates on (the default), a new version installs at night, after the backup. You can also press
**Update now**.

An update:

1. makes a backup first, if backups are on (if that fails, nothing changes);
2. downloads the new files and checks them;
3. starts the new version and waits up to ten minutes for it to work.

If the new version doesn't start, the old one comes back and the page tells you. No data is lost.

Debian's security updates install by themselves. The board never restarts on its own.

## Remote login (SSH)

Off by default. Settings, **System** has a switch. The first time you turn it on, choose a user name and a password (at
least 10 characters). Then, from your home network:

```
ssh <name>@cloud-companion.local
```

That account can use `sudo`. Turning the switch off locks the account and stops SSH.

## Recovery

If Cloud Companion stays broken for 5 minutes, the setup page comes back on port 80, locked with your recovery passphrase.
From there you can try starting it again, read its logs or restart the board. When Cloud Companion works again, the page
goes away.

## The manager's API

Cloud Companion talks to the manager over a Unix socket that only its container can reach, and passes on only the owner's
requests. JSON over HTTP:

| call | what |
|---|---|
| `GET /v1/system` | the board, memory, disk, storage type (`sd`, `usb`, `nvme`), versions |
| `GET /v1/features` | every feature, whether it is on, and whether this board can run it |
| `POST /v1/features/{id}` | switch a feature on, with its settings; returns a job |
| `DELETE /v1/features/{id}` | switch a feature off |
| `GET`, `PUT /v1/backup` | backup settings (without secrets) and the SFTP key; change them |
| `POST /v1/backup/run` | back up now |
| `GET /v1/backup/snapshots` | the backups made so far |
| `GET /v1/backup/usb` | USB disks you can back up to |
| `GET`, `PUT /v1/ssh` | remote login |
| `GET`, `PUT /v1/update` | whether an update is out; automatic updates on or off |
| `POST /v1/update/check`, `POST /v1/update` | look for an update; install it now |
| `GET /v1/jobs`, `GET /v1/jobs/{id}` | progress of running jobs |
