# Connections

Cloud Companion does not host your mail. Instead, you connect the accounts you already have, and their mail, contacts and
events are copied into the hub, the local store on your server (see [Hub](hub.md)). Only the owner can manage connections, in
**Settings → Connections** in the web app.

| Account type | What is copied |
|---|---|
| Mail (IMAP and SMTP) | The folders you choose. Default: INBOX, the last 3 months. Each account folder becomes a hub folder named `<account> / INBOX`. Read status and dates are kept, and each message is copied once. Up to 300 messages are copied per run, so a large mailbox fills in over several runs. Mail you send goes out through the account's own server, and a copy is saved in its **Sent** folder. |
| Contacts (CardDAV) | One address book. New and changed cards are copied into the hub; cards deleted at the source are deleted from the hub. |
| Calendar (CalDAV) | One calendar, copied in the same way as contacts. |
| Calendar link (ICS) | Any read-only `.ics` or `webcal://` link. Each sync writes the events into the hub calendar and removes events that have left the feed. |

Copying is one-way, from the account to the hub. Accounts sync when you add them, when you select **Sync**, and every 15
minutes. The page shows each account's status, last sync and last error.

Passwords and tokens are encrypted before they are stored and are never sent back to the browser. The encryption key is
`PHECLOUD_SECRET_KEY` (64 hexadecimal digits) or, if that is not set, a random `connectors.key` file next to the database.
Back up the key together with the database. Use an app password wherever your provider offers one.

When you remove an account, syncing stops. Data that was already copied stays in the hub.

<p align="center">
  <img src="images/connections.png" width="720" alt="The Connections page in Settings, with the Add an account button and the Messaging section">
  <br><sub>**Settings → Connections**.</sub>
</p>

<p align="center">
  <img src="images/connections-add.png" width="420" alt="The Add an account dialog for a mail account, with fields for the IMAP and SMTP servers, user name and password, and Cancel, Test and Add buttons">
  <br><sub>The **Add an account** dialog for a mail account.</sub>
</p>

## Send mail from an account

When a mail account is connected, the mail composer shows a **From** list with the hub address and each of your accounts.
Mail sent from an account goes out through that account's server, with a copy in its **Sent** folder. Replies are sent from
the account that received the original message. If the account's server refuses a message, for example because of a wrong
login or an invalid recipient, the composer shows the reason.

## Merge duplicate contacts

**Look for duplicates** finds hub contacts that appear to be the same person: the same phone number (compared on the last 9
digits, so +49 171 and 0171 match), the same email address, or the same name in any word order. For each pair, select one of
the following:

- **Keep A** or **Keep B** merges the other contact into the selected one. Phone numbers and email addresses are combined,
  empty fields are filled, and notes are joined.
- **Not the same** hides the pair.

A merge changes only the hub. Your accounts, such as a phone, Google or Radicale, are not changed, and later syncs do not
bring the merged contact back.

### Merge on the account

If both contacts come from the same contacts account, you can also select **Merge on <account>**. This changes the
account's own address book, so a dialog first shows exactly what will happen: which contact is rewritten, what it gains, and
which contact is deleted. If either contact has changed on the device in the meantime, nothing is changed. For 10 minutes
after the merge, **Undo** restores both original cards.

## Sign in with Google or Microsoft

Gmail and Outlook no longer accept an ordinary password for mail; they require OAuth sign-in through their own page. <!-- docs-check: allow -->
Cloud Companion uses your own app registration, a client ID and secret that you create at the provider. When you set the
following variables and restart, **Settings → Connections** shows **Sign in with Google** or **Sign in with Microsoft**.

| Variable | Description |
|---|---|
| `PHECLOUD_OAUTH_GOOGLE_ID`, `PHECLOUD_OAUTH_GOOGLE_SECRET` | Your Google OAuth client ID and secret. |
| `PHECLOUD_OAUTH_MS_ID`, `PHECLOUD_OAUTH_MS_SECRET` | Your Microsoft app's client ID and secret. |
| `PHECLOUD_OAUTH_MS_TENANT` | Microsoft tenant. `common` allows work, school and personal accounts. Default: `common`. |
| `PHECLOUD_PUBLIC_URL` | Your public address, such as `https://cloud.example.org`. Behind a reverse proxy, set `PHECLOUD_TRUSTED_PROXIES` instead (see [Reverse proxy](reverse-proxy.md)). |

The redirect address to register at the provider is `<public address>/phe/oauth/callback`, for example
`https://cloud.example.org/phe/oauth/callback`. It must use HTTPS and a domain name; an IP address does not work.

### Register an app at Google

1. In the Google Cloud console, create a project. Under **APIs & Services**, enable the APIs you need: **Gmail API**,
   **CardDAV API** and **Google Calendar API**.
2. Configure the **OAuth consent screen** as **External**, with the scopes `https://mail.google.com/`,
   `https://www.googleapis.com/auth/carddav` and `https://www.googleapis.com/auth/calendar`.
3. Select **Credentials → Create credentials → OAuth client ID**, and choose **Web application**.
4. Add the redirect address, then copy the client ID and secret.

To use the app for your own account only, leave it in **Testing** and add yourself as a test user. Google then asks you to
sign in again every 7 days. A Google Workspace administrator can mark the app as **Internal**, which removes this limit.

### Register an app at Microsoft

1. In the Microsoft Entra admin center, select **App registrations → New registration**. Add a redirect URI of type **Web**
   with the redirect address.
2. Select **Certificates & secrets**, create a client secret, and copy its value.
3. Select **API permissions → Add a permission**, and add these delegated permissions:
   - **APIs my organization uses → Office 365 Exchange Online**: `IMAP.AccessAsUser.All` and `SMTP.Send`.
   - **Microsoft Graph**: `Contacts.Read`, `Calendars.Read` and `offline_access`.

To send mail, a Microsoft 365 mailbox must allow **Authenticated SMTP**. In a company, an administrator may need to approve
the app.

### Use the accounts

When you sign in, choose **Mail**, **Contacts**, **Calendar** or any combination. Each becomes a normal account on the page.
Sign-ins renew automatically. If you revoke the app at the provider, or the sign-in expires, the account shows **sign in
again**. Removing the account deletes its tokens; to remove access at the provider as well, revoke the app there.

Outlook contacts and calendars are copied one way, like other accounts. The calendar covers the period from 30 days before to
180 days after the current date. Each occurrence of a repeating event appears as a separate event within that period.

## Connect Proton Mail

Proton Mail does not offer direct IMAP access. Use Proton Mail Bridge, which is available on paid Proton plans, on a
computer you control, and add it as a normal mail account:

- **User and password.** Use the credentials that Bridge shows for each account (**Bridge → account → Mailbox
  configuration**), not your Proton password.
- **Address.** Bridge listens only on its own computer (IMAP on port 1143, SMTP on port 1025). Cloud Companion runs in a
  container, so Bridge must be reachable from it. You can use Docker's `host-gateway`, a forwarder such as
  `socat TCP-LISTEN:1143,fork,bind=<docker bridge ip> TCP:127.0.0.1:1143`, or the command-line version of Bridge
  (`bridge --cli`) in a container on the same network. Set security to STARTTLS for both incoming and outgoing mail.
- **Certificate.** Bridge uses its own certificate. Select **Test** once; the test fails and shows the certificate's
  fingerprint. Compare it with the fingerprint shown in Bridge (**Settings → Export TLS certificates**), and paste it into
  the **fingerprint** field. From then on, only that certificate is trusted.

Proton Calendar, Contacts and Drive are not supported, because Proton offers no access to them for other apps.

## API reference

These calls are available to devices that can manage Cloud Companion and are signed like the other `/phe` calls.

| Method and path | Description |
|---|---|
| `GET /phe/connections`, `POST /phe/connections` | List the accounts with their status and last sync, without secrets. `POST` adds an account. Body: `{kind, provider, name, config, secret}`. The account is tested first, then stored and synced. |
| `POST /phe/connections/test` | Test an account's settings. Body: `{kind, config, secret}`. Returns `{ok, detail}`. |
| `POST /phe/connections/sync` | Sync an account now. Body: `{id}`. |
| `POST /phe/connections/remove` | Remove an account. Body: `{id}`. |
| `GET /phe/duplicates` | List possible duplicate contacts. |
| `POST /phe/duplicates/merge` | Merge `drop` into `keep`, then delete `drop`. Body: `{keep, drop}`. |
| `POST /phe/duplicates/dismiss` | Mark a pair as not the same person. Body: `{a, b}`. |
| `GET /phe/links?hub=<id>` | List the account entries that a hub contact is linked to. |
