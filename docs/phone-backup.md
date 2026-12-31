# Back up a phone

Cloud Companion can keep the backup of a whole Android phone: its apps, their data and, if you choose them, its files. The
phone encrypts everything before it leaves, so the server can't read it.

It works with Seedvault, the backup app that is part of LineageOS, CalyxOS, Etesian and other versions of Android. To see
whether your phone has it, open the phone's **Settings → System → Backup**.

## Before you start

- The server needs a web address that starts with `https://`, and the phone must be connected with that address. See
  [Reverse proxy](reverse-proxy.md) and [Tailscale](tailscale.md).
- If the server signs its own certificate, install that certificate on the phone first, under **Settings → Security → Install
  a certificate**.
- The server needs free space for the backup. Installed apps are part of it.

## Set up the backup

1. On the phone, open the Cloud Companion app and select **Back up this phone**.
2. Select **Set up backup**.
3. On an Etesian phone, the backup app opens with everything filled in. Check the address and confirm.
   On another phone, the page shows a server address, a user name and a password. Open the phone's backup settings, choose
   **WebDAV** as the storage location and enter them. The password is shown only once.
4. The backup app shows a recovery code of 12 words. Write it down and keep it away from the phone. Without it, nobody can
   restore the backup.

What is backed up, and when, is set in the phone's backup settings. Apps can refuse to be backed up; the backup app lists them.

## Restore a phone

1. Connect the phone to Cloud Companion as a new device. To restore the backup of another phone, or of the same phone from
   before it was reset, let the device manage Cloud Companion, under **Settings → Devices**.
2. Open **Back up this phone** and select **Restore** next to the backup.
3. Confirm the address in the backup app, enter the recovery code and choose what to restore.

The phone then goes on with that backup. A phone that used it before stops backing up here.

## If a phone is lost

Sign it out under **Settings → Devices**. That phone then has no access to its backup. The backup itself stays until
you restore it to another phone or delete it.

## Delete a backup

Open **Back up this phone** and select **Delete this backup**, or **Delete** next to another phone's backup. Everything in it is
deleted from the server. A device sees its own backup; a device that can manage Cloud Companion sees all of them.

## Where it is kept

Each backup has its own hidden folder in the server's files folder, and its own login. That login opens this one backup and
nothing else on the server. **Files**, the network drive and shared links don't show these folders.

## API reference

| Method and path | Description |
|---|---|
| `GET /phe/phone-backups` | Lists the device's backups; all of them for a device that can manage. Returns `{backups: [{id, name, mine, paired, created, used, size}]}`. |
| `POST /phe/phone-backups` | Makes a backup for the device. Body: `{name}`. Returns `{id, name, path, user, password}`. |
| `POST /phe/phone-backups/{id}/take` | Gives the backup to the device that asks, with a new password. Returns the same. |
| `POST /phe/phone-backups/{id}/delete` | Deletes the backup and its files. |
| `/backup/` | The WebDAV server for backup apps, with the user name and password of a backup. |

The `POST` calls need the stronger signature. See [Architecture](architecture.md).
