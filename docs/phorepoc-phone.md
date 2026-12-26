# Use Cloud Companion from a Phorepoc phone

The Phorepoc browser can use Cloud Companion as its engine. Firefox on your server loads each page and sends it to the
phone as images over a single secure connection. The phone scrolls locally and sends taps and text to the server. Modern
sites, sign-ins and cookies work because they run on your server.

## Before you begin

- Turn on Browser on your Cloud Companion server. See [Browser](browser.md).
- Install the **Cloud Companion** engine package on the phone, alongside the Phorepoc browser.

## Open the phone port

Phones connect on TCP port 7400, which accepts only paired devices over TLS 1.3.

1. Open port 7400 in the server's firewall.
2. Where possible, make the port reachable only through a VPN or your home network, not the open internet.

## Pair the phone

1. On the server, create a pairing code:

   ```
   docker exec phe-cloud phecloud paircode
   ```

   The command prints the **server certificate fingerprint** (64 characters that identify your server) and a **pairing
   code** such as `ABCD-EF12`. The code works once and expires after 10 minutes. Keep this output open.
2. On the phone, open the browser and select the **Cloud Companion** engine. If it is the only engine installed, it is
   already selected.
3. Load any address, or `phecloud:setup`, to open the setup screen.
4. Tap **Server** and enter your server's address as `host` or `host:port`. The default port is 7400.
5. Tap **Pairing code** and enter the code from step 1.
6. Tap **Pair**. The phone shows **Trust this server?** and the fingerprint on four lines.
7. Compare the fingerprint with the one from step 1:
   - If every character matches, tap **Trust**.
   - If it does not match, tap **Cancel**. Either the address is wrong or a different machine is responding.

The phone saves its settings in `C:\data\phecloud.ini` and opens your page. It then connects without a code and refuses
any server whose certificate does not match.

To pair again, load `phecloud:setup` or delete `C:\data\phecloud.ini`.

### Pair without the setup screen

1. Create a pairing code on the server, as described above.
2. Create `C:\data\phecloud.ini` on the phone with the following content:

   ```
   host=your.server.example
   port=7400
   pin=<the 64-character fingerprint from step 1>
   code=<a fresh pairing code>
   name=My phone
   ```

On the first connection, the phone pairs, adds its device key to the file and removes the code.

<p align="center">
  <img src="images/pair.png" width="720" alt="The Pair a new device page in Settings, with the list of what the new device may do and a Generate a pairing code button">
  <br><sub>**Settings → Pair a new device**.</sub>
</p>

## Use the browser

- Visit any site, sign in, fill in forms, follow links, and go back and forward.
- Respond to page dialogs and password prompts.
- Keep two pages open at the same time.
- Downloaded files are saved to **Files → Downloads** on your server, not on the phone.

Zoom and find in page are not available on the phone.

## Manage your phones

`docker exec phe-cloud phecloud devices` lists paired devices, and `phecloud revoke <id>` signs a device out
immediately. The web app shows the same list in **Settings → Devices**, where you also choose what each device may do. See
[What each device may do](access.md).

<p align="center">
  <img src="images/devices.png" width="720" alt="The Devices page in Settings listing a laptop and a Nokia N9, each with the time it was last seen">
  <br><sub>**Settings → Devices**.</sub>
</p>

## Troubleshooting

| Message | Cause and solution |
|---|---|
| **Cannot reach the phecloud server** | The address or port is wrong, or a firewall blocks port 7400. To test the connection from another computer, run `openssl s_client -connect host:7400`. |
| **The server certificate does not match the pinned fingerprint** | The server's certificate has changed, for example after a reinstallation. Pair again and compare the new fingerprint. |
| **Pairing or authentication failed** | The code was already used, has expired or was entered incorrectly. Create a new code. |
