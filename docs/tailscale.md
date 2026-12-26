<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# Use Cloud Companion away from home with Tailscale

[Tailscale](https://tailscale.com) connects your own devices over an encrypted private network, called a *tailnet*, wherever
they are. With the Tailscale feature on, your phone and computer can open Cloud Companion from anywhere at an address such as
`https://cloud-companion.tail1234.ts.net`. The address has a certificate that browsers trust, so passkeys work and no warning
appears.

Only devices on your tailnet can open this address. Nothing is opened to the internet, and your router needs no changes.

Tailscale is an addition. The address you use at home, such as `https://cloud-companion.local`, stays as it is, with the
board's own certificate, and doesn't need Tailscale. If Tailscale is down, its sign-in has expired or something is set up
wrong, use the address at home.

<p align="center">
  <img src="images/tailscale.png" width="720" alt="The Tailscale page in Settings, connected, with the server's address and the Open and Copy buttons">
  <br><sub>**Settings → Tailscale**.</sub>
</p>

## Before you begin

- You need a Tailscale account. You can create one while you connect the server.
- Install the [Tailscale app](https://tailscale.com/download) on each phone or computer you want to use, and sign in to the
  same account.
- **The server's name becomes public.** When the address gets its certificate, its full name is recorded in public
  certificate logs, as for every HTTPS certificate. Nobody outside your tailnet can open the address, but anyone can read the
  name, so don't use anything personal in it.

### What Tailscale can see

| Tailscale, the company | |
|---|---|
| Cannot see | What you send and receive. It is encrypted between your devices, and the keys never leave them. When two devices can't connect directly, Tailscale's relays pass on the encrypted data without being able to read it. |
| Can see | Your account, the names and internet addresses of your devices, and which of them connect to each other and when. |

Cloud Companion turns off the Tailscale program's own reports, so its logs are not sent to Tailscale.

## Connect a board

1. Open **Settings → Tailscale** on a device that can manage Cloud Companion and select **Install Tailscale**. On a new board, you can do all of
   this [in the first setup](#connect-in-the-first-setup) instead.
2. Choose a name for the server and select **Connect**.
3. Select **Open the sign-in page**, or scan the code with your phone. Sign in to Tailscale and confirm that you want to
   connect the server. The page in Cloud Companion continues by itself.
4. If the page asks for it, turn on **MagicDNS** and **HTTPS Certificates** on the
   [DNS page](https://console.tailscale.com/admin/dns) of your Tailscale account. The page continues when both are on.
5. When the page shows **Connected**, open the address on a device that has Tailscale.

If your tailnet requires new devices to be approved, open the
[Machines page](https://console.tailscale.com/admin/machines), open the server's menu and select **Approve**.

To connect without signing in, select **Use an auth key** and paste a key from the
[Keys page](https://console.tailscale.com/admin/settings/keys). The key is used once and not stored. Don't use an ephemeral
key: Tailscale removes such a machine when it goes offline.

### Connect in the first setup

1. In the setup page, select **Also use Tailscale** below the features. When you restore a backup, the choice is below the
   list of backups.
2. When the download is done, the page takes you through the same steps as above. To go on without Tailscale, select
   **Skip** at any time, and connect later in **Settings → Tailscale**.
3. The last page shows both addresses. **Open Cloud Companion** opens the Tailscale address once the device you're using
   can reach it. If it can't, install the Tailscale app on it and sign in to the same account; the page checks by itself.
   You can also open the address at home.

If the board restarts before you finish, open `http://cloud-companion.local` again and enter the recovery passphrase to
continue. After a restore, continue in **Settings → Tailscale** instead.

The setup page isn't encrypted. If you connect with an auth key there, leave **Reusable** off when you generate it, so that
the key is worth nothing after the board has used it.

### Sign in at the new address

To a browser, the Tailscale address is a different site from the one you use at home:

- Connect each browser there once, with a pairing code from **Settings → Pair a new device**.
- Passkeys made at another address don't work there. Add a passkey in **Settings → Security** while you use the Tailscale
  address.
- A password also needs two-step verification there, because the address works outside your home.

Being on your tailnet does not sign anyone in to Cloud Companion.

### Phones

Phones that connect on port 7400 can use the same name, or the server's Tailscale address, with port 7400. **Settings →
Tailscale** shows it under **Address for phones**. The phone needs the Tailscale app.

## Keep it connected

A sign-in lasts 180 days, unless your tailnet sets another period. Two weeks before it ends, the page shows the date and a
button to sign in again. To keep the server signed in, open the
[Machines page](https://console.tailscale.com/admin/machines), open the server's menu and select **Disable key expiry**.

| Action | Result |
|---|---|
| Restart or update the board | The server stays connected under the same name. |
| Turn the feature off and on in **Settings → Features** | The server stays signed in and connects again. |
| **Disconnect** in **Settings → Tailscale** | The server signs out. Its address stops working until you connect it again. |
| Rename the server | The address changes. Browsers connect again at the new one, and passkeys made at the old one don't work there. |

### Backups

Backups do not contain the server's Tailscale identity, because two servers must not have the same one. After you restore a
backup, connect again: the setup page asks you to, or open **Settings → Tailscale** later.

If the old server is still in your Tailscale account, the new one gets a similar name, such as `cloud-companion-1`. To use the
old name, and with it your passkeys, remove the old server on the
[Machines page](https://console.tailscale.com/admin/machines), and then rename the new one in **Settings → Tailscale**.

## Connect without a board

With plain Docker Compose, add `docker-compose.tailscale.yml` and connect once from a terminal.

1. Start Cloud Companion with Tailscale:

   ```sh
   docker compose -f docker-compose.yml -f docker-compose.tailscale.yml up -d
   ```

2. Connect the server. Open the link that the command prints, and sign in:

   ```sh
   docker exec -it phe-tailscale tailscale up --accept-dns=false --hostname=cloud-companion
   ```

3. Turn on **MagicDNS** and **HTTPS Certificates** on the [DNS page](https://console.tailscale.com/admin/dns) of your
   Tailscale account.
4. Make the web app and the phone port available on your tailnet:

   ```sh
   docker exec phe-tailscale tailscale serve --bg --https=443 http://phecloud:8080
   docker exec phe-tailscale tailscale serve --bg --proxy-protocol=2 --tcp=7400 tcp://phecloud:7403
   ```

   The first command prints the address.

The settings are kept when the containers restart. To sign out, run `docker exec phe-tailscale tailscale logout`.

If you set `PHECLOUD_TRUSTED_PROXIES` yourself, include the network of the Tailscale container, such as `172.16.0.0/12`.
Do not publish port 7403: it is for the Tailscale container only, and trusts the visitor addresses it receives.

If Tailscale already runs on the machine itself, you can use that instead of the container: run
`tailscale serve --bg --https=443 http://127.0.0.1:8080`, and set `PHECLOUD_TRUSTED_PROXIES` to the address the requests come
from, which is the gateway of Cloud Companion's Docker network.

## What the container can do

Tailscale runs in a container of its own, without administrator rights, extra capabilities or access to the machine's network
devices. It does not change the machine's routes or DNS, does not use routes that other machines offer, and does not offer SSH,
a route or an exit node. It reaches only Cloud Companion, not the other containers.

## Troubleshooting

| Problem | Solution |
|---|---|
| You can't get in through Tailscale. | At home, use the address you use there. It doesn't need Tailscale. |
| The address doesn't open. | Check that the Tailscale app is on and signed in to the same account on the device you use. |
| **The certificate couldn't be created** | The certificate authority limits how often a name can ask for a certificate. The server tries again every 15 minutes; after many tries, it can take a day or two. |
| **Tailscale is offline** | Check the server's internet connection. It reconnects by itself. |
| The name ends in `-1`. | Another machine in your account has the name. Remove or rename that machine, and then rename the server. |
