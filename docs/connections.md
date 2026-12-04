# Connections: your mail, contacts and calendars

Cloud Companion does not host your mail. Instead you connect the accounts you already have, and their mail, contacts and events
are copied into the hub (the local store on your server, see [hub.md](hub.md)). Set them up in **Settings → Connections** in the
web app (owner only).

| Kind | What happens |
|---|---|
| Mail (IMAP + SMTP) | The folders you pick (default INBOX, the last 3 months) are copied into the hub, one hub folder per account and folder (`<account> / INBOX`). Read marks and dates are kept, and each message is copied once. Up to 300 messages per run, so a big mailbox fills in over a few runs. Mail you send goes out through **that account's own server**, and a copy goes into its **Sent** folder. |
| Contacts (CardDAV) | One address book. New and changed cards are copied into the hub; cards deleted at the source are deleted from the hub copy. |
| Calendar (CalDAV) | The same, for one calendar. |
| Calendar link (ICS) | Any read-only `.ics` or `webcal://` link. Each sync writes its events into the hub calendar and removes events that left the feed. |

Copying is one way: from the account to the hub. Accounts sync when added, when you press **Sync**, and every 15 minutes. The page
shows the status, the last sync and the last error.

Passwords and tokens are encrypted before they are stored, and never sent back to the browser. The key is `PHECLOUD_SECRET_KEY`
(64 hex digits) or a random `connectors.key` next to the database. **Back up the key together with the database.** Use an app
password where your provider offers one.

Removing an account stops the sync. What was already copied stays in the hub.

## Sending as an account
When a mail account is connected, the mail composer has a **From** list: the hub address, or one of your accounts. Mail sent from an
account goes out through that account's server, with a copy in its Sent folder. **Replies use the account the message came from.**
If the account's server refuses (wrong login, bad recipient), the composer shows why.

## Duplicate contacts
**Look for duplicates** finds hub contacts that look the same: the same phone number (the last 9 digits, so +49 171 and 0171
match), the same email, or the same name in any word order. For each pair:

- **Keep A** or **Keep B** merges the other into it. Phones and emails are combined, empty fields filled, and notes joined.
- **Not the same** hides the pair.

A merge changes only the hub. Your accounts (a phone, Google, Radicale) are never changed, and later syncs don't bring the merged
contact back.

### Merging on the account itself
If both entries come from the same contacts account, you can also pick **Merge on <account>**. This changes the account's own list,
so the dialog first shows exactly what will happen: which entry is rewritten and what it gains, and which entry is deleted. If the
entries changed on the device in the meantime, nothing is touched. For 10 minutes, **Undo** puts both original cards back.

## Sign in with Google or Microsoft
Gmail and Outlook no longer accept an ordinary password for mail; they want you to sign in through their own page (OAuth). <!-- docs-check: allow -->
Cloud Companion does this with **your own app registration**: a client ID and secret you create at the provider. Set these
variables and restart, and the Connections page shows **Sign in with Google** or **Sign in with Microsoft**:

| Variable | Meaning |
|---|---|
| `PHECLOUD_OAUTH_GOOGLE_ID`, `PHECLOUD_OAUTH_GOOGLE_SECRET` | your Google OAuth client |
| `PHECLOUD_OAUTH_MS_ID`, `PHECLOUD_OAUTH_MS_SECRET`, `PHECLOUD_OAUTH_MS_TENANT` | your Microsoft app (tenant defaults to `common`: work, school and personal accounts) |
| `PHECLOUD_PUBLIC_URL` | your public address, such as `https://cloud.example.org`. Behind a reverse proxy, set `PHECLOUD_TRUSTED_PROXIES` instead ([reverse-proxy.md](reverse-proxy.md)). |

The **redirect address** to register at the provider is `<public address>/phe/oauth/callback`, for example
`https://cloud.example.org/phe/oauth/callback`. It must be a real domain name with https; an IP address won't work.

**At Google** (Google Cloud console):

1. Make a project. Under *APIs & Services*, turn on the *Gmail API*, *CardDAV API* and *Google Calendar API* (the ones you want).
2. Set up the *OAuth consent screen* (External) with the scopes `https://mail.google.com/`,
   `https://www.googleapis.com/auth/carddav` and `https://www.googleapis.com/auth/calendar`.
3. *Credentials* → *Create credentials* → *OAuth client ID*, type *Web application*. Add the redirect address. Copy the ID and
   secret.

For just your own account, keep the app in **Testing** and add yourself as a test user. Google then asks you to sign in again every
7 days. A Google Workspace admin can mark the app *Internal*, which has no such limit.

**At Microsoft** (Microsoft Entra admin center):

1. *App registrations* → *New registration*. Add a redirect URI of type *Web* with the address above.
2. *Certificates & secrets* → new client secret. Copy its *value*.
3. *API permissions* → *Add a permission*:
   - *APIs my organization uses* → *Office 365 Exchange Online* → *Delegated*: `IMAP.AccessAsUser.All` and `SMTP.Send`;
   - *Microsoft Graph* → *Delegated*: `Contacts.Read`, `Calendars.Read` and `offline_access`.

A Microsoft 365 mailbox must allow *Authenticated SMTP* to send. A company may need an admin to approve the app.

**What you get.** Pick Mail, Contacts and/or Calendar; each becomes a normal account on the page. Sign-ins renew themselves. If you
revoke the app at the provider, or the sign-in expires, the account says "sign in again". Removing the account deletes its tokens
(revoke the app at the provider too if you want it gone there).

Outlook contacts and calendar are copied one way, like other accounts. The calendar covers 30 days back to 180 days ahead.
Repeating events show up as separate events in that window.

## Proton Mail
Proton has no ordinary mail access of its own. Use Proton's official **Mail Bridge** (paid Proton plans), running on a machine you
control, and add it as a normal Mail account:

- **User and password**: use the ones the Bridge shows for each account (Bridge → account → Mailbox configuration), **not** your
  Proton password.
- **Address**: the Bridge listens only on its own machine (IMAP 1143, SMTP 1025). Cloud Companion runs in a container, so make the
  Bridge reachable from it: for example through Docker's `host-gateway`, a small forwarder such as
  `socat TCP-LISTEN:1143,fork,bind=<docker bridge ip> TCP:127.0.0.1:1143`, or the Bridge's command-line build (`bridge --cli`) in a
  container on the same network. Security: STARTTLS, for incoming and outgoing.
- **Certificate**: the Bridge has its own certificate. Press **Test** once: it fails and shows the certificate's fingerprint.
  Check it against the one the Bridge shows (Settings → Export TLS certificates) and paste it into the **fingerprint** field.
  From then on only that certificate is trusted.

Proton Calendar, Contacts and Drive are not supported, because Proton offers no way for other apps to reach them.

## API
For admin devices, signed like the other `/phe` calls:
`GET/POST /phe/connections`, `POST /phe/connections/test|sync|remove`, `GET /phe/duplicates`,
`POST /phe/duplicates/merge|dismiss`, `GET /phe/links?hub=<id>`.
