# Passkeys

You can sign in to the web app with a pairing code or with a passkey, such as your fingerprint, face, phone or security key.
A recovery code lets you sign in if you lose every passkey. A browser that signs in can manage Cloud Companion and has every kind of
data (see [What each device may do](access.md)). Phones continue to pair with codes.

## Before you begin

- Passkeys work only on a secure address: `https://`, or `http://localhost`. The [Tailscale](tailscale.md) feature provides
  one that needs no other settings. With a [reverse proxy](reverse-proxy.md), the proxy must send
  `X-Forwarded-Proto: https` and preserve the `Host` header.
- Open the web app by domain name, not by IP address. A passkey created at `https://cloud.example.org` works only there. If
  you open the page by IP address, a note explains this and the passkey buttons are unavailable.
- If you use more than one address, such as one at home and one through Tailscale, add a passkey at each of them.
- If a proxy changes the host name, set the WebAuthn relying party yourself with the variables below.

| Variable | Description |
|---|---|
| `PHECLOUD_RP_ID` | The domain name that passkeys are created for. |
| `PHECLOUD_RP_ORIGINS` | The addresses the web app is opened from, separated by commas. |
| `PHECLOUD_FIRST_OWNER_CODE` | Your own first-start code, used in place of a generated one. |

## Set up a passkey

1. On a new server, find the first-start code in the log (`docker logs phe-cloud`), or set your own with
   `PHECLOUD_FIRST_OWNER_CODE`. The code works once, and only while the server has no owner. To add a passkey with
   another code, create one with `docker exec phe-cloud phecloud paircode --manage`.
2. Open the web app, enter the code, and select **Set up a passkey**. Your browser asks you to create a passkey.
3. A recovery code, such as `ABCD-EFGH-JKLM-NPQR`, is shown once. Store it in a safe place, then select **I saved it**.

A pairing code without **Can manage Cloud Companion** cannot set up a passkey.

<p align="center">
  <img src="images/security.png" width="720" alt="The Security page in Settings, with Add a passkey and Create a new recovery code">
  <br><sub>**Settings → Security**.</sub>
</p>

## Sign in

1. Select **Sign in with a passkey**.
2. If you have lost every passkey, select **Use the recovery code instead** and enter the code. Dashes, spaces and letter
   case are ignored. Each recovery code works once; after you use it, a new code is shown for next time.

After more than eight failed attempts from one address within a minute, further attempts are refused for the rest of that
minute.

## Manage passkeys

On a device that can manage Cloud Companion, **Settings → Security** contains the following:

- **Passkeys.** Each passkey's name, when it was added and when it was last used, with **Remove**. Removing a passkey does
  not sign out browsers that are already signed in.
- **Add a passkey.** Enter a name for the passkey. A pairing code is not required. A security key that already holds a
  passkey for this site refuses a second one.
- **Make a new recovery code.** Shows a new code once, and the old code stops working. The old code cannot be shown again,
  because the server stores only a hash of it.

Passkeys are stored in the server database, `/data/phecloud.db`. Back it up with the rest of your data (see
[Backup and restore](hub.md#backup-and-restore)).

## API reference

These calls are on the web port, under `/passkey/`. A sign-in creates a device that can manage, which you can revoke on the
**Devices** page.

| Method and path | Description |
|---|---|
| `POST /passkey/register/begin`, `POST /passkey/register/finish` | Create a passkey. `begin` requires an unused pairing code of a device that can manage. |
| `POST /passkey/login/begin`, `POST /passkey/login/finish` | Sign in with a passkey. |
| `POST /passkey/recover` | Sign in with the recovery code. |
| `GET /passkey/status` | Returns `{owner, passkeys}`. |
