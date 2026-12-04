# Signing in to the web app: passkeys and a recovery code

You can open the web app with a **pairing code**, or with a **passkey**: your fingerprint, face, phone or security key. A
**recovery code** is the backup if you lose every passkey. Signing in makes the browser an admin device, just like pairing it.
Phones keep pairing with codes.

## Set up (once)
1. On a new server, find the **first-start code** in the log (`docker logs phe-cloud`), or set your own with
   `PHECLOUD_FIRST_OWNER_CODE`. It works once, and only while the server has no owner. For more admins, make an admin pairing
   code: `docker exec phe-cloud phecloud paircode --admin`.
2. Open the web app, enter the code, and press **Set up a passkey**. Your browser asks you to create one.
3. A **recovery code** (like `ABCD-EFGH-JKLM-NPQR`) is shown once. Save it somewhere safe, then press **I saved it**.

## Sign in
Press **Sign in with a passkey**. Lost every passkey? Press **Use the recovery code instead**. Dashes, spaces and capitals don't
matter. The code works once; a **new** one is shown for next time.

A plain (non-admin) pairing code can't set up a passkey. After more than eight wrong tries from one address in a minute, further
tries are refused for the rest of that minute.

## Settings → Security
When you're signed in as an admin, **Settings → Security** has:

- **Passkeys**: each one's name, when it was added and last used, and **Remove**. Browsers already signed in stay signed in.
- **Add a passkey**: give it a name. No pairing code is needed. A security key that already holds a passkey for this site
  refuses a second one.
- **Make a new recovery code**: shows a new code once; the old one stops working. The old code can't be shown again, because the
  server keeps only a fingerprint (hash) of it.

## What you need
- Passkeys only work on a **secure address**: `https://`, or `http://localhost`. Use the HTTPS reverse proxy
  (`deploy/Caddyfile*`). A proxy must send `X-Forwarded-Proto: https` and keep the `Host` header.
- Browse by **domain name**, not IP address. A passkey made at `https://cloud.example.org` only works there. If you open the page
  by IP address, a note explains this and the buttons are off. `PHECLOUD_RP_ID` and `PHECLOUD_RP_ORIGINS` (comma separated) set
  the name and addresses yourself, for example when a proxy changes the host.
- Passkeys are stored in the server database (`/data/phecloud.db`). Back it up with everything else (see [hub.md](hub.md),
  Backup and restore).

## API
On the web port, under `/passkey/`: `register/begin|finish` (needs an unused admin code), `login/begin|finish`, `recover`,
`status`. A sign-in creates an admin device you can revoke on the Devices page.
