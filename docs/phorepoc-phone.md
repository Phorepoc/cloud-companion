# Use Cloud Companion from a Phorepoc phone

The Phorepoc browser can use Cloud Companion as its engine. Your server's Firefox loads each page and sends it to the
phone as pictures over one secure connection. Scrolling happens on the phone; taps and typing go back to the server.
Modern sites, sign-ins and cookies work, because they run on your server.

You need:

- a Cloud Companion server with the browser add-on turned on (see [browser.md](browser.md));
- the **Cloud Companion** engine package installed on the phone next to the Phorepoc browser.

## 1. Open the phone port

Phones connect on TCP port **7400**, which only accepts paired devices over TLS 1.3. Open it in the server's firewall.
If you can, keep it on a VPN or your home network rather than the open internet.

## 2. Make a pairing code

```
docker exec phe-cloud phecloud paircode
```

This prints two things:

- the **server certificate fingerprint**: 64 characters that identify your server;
- a **pairing code** such as `ABCD-EF12`. It works once, within 10 minutes.

Keep this window open.

## 3. Pair the phone

1. Open the browser and choose the **Cloud Companion** engine. If it is the only engine installed, it is already chosen.
2. Load any address, or `phecloud:setup`. The setup screen asks for:
   - **Server**: your server's address, as `host` or `host:port` (the port is 7400 unless you changed it);
   - **Pairing code**: the code from step 2.

   Tap a field to type, then tap **Pair**.
3. The phone shows **Trust this server?** with a fingerprint in four lines. Compare it with the one from step 2. If every
   character matches, tap **Trust**. If not, tap **Cancel**: you typed the wrong address, or another machine is answering.

The phone saves its settings in `C:\data\phecloud.ini` and opens your page. From now on it connects without a code, and
refuses any server whose certificate doesn't match.

To pair again, load `phecloud:setup` or delete `C:\data\phecloud.ini`.

### Pairing without the setup screen

Write `C:\data\phecloud.ini` yourself:

```
host=your.server.example
port=7400
pin=<the 64-character fingerprint from step 2>
code=<a fresh pairing code>
name=My phone
```

The first connection pairs the phone, adds its device key to the file and removes the code.

## What you can do

- Visit any site, sign in, fill in forms, follow links, go back and forward.
- Answer page dialogs and password prompts.
- Keep two pages open at once.
- Files a page downloads are saved to **Files → Downloads** on your server, not on the phone.

Zoom and find in page aren't available on the phone.

## Managing your phones

`docker exec phe-cloud phecloud devices` lists paired devices, and `phecloud revoke <id>` signs one out at once. The web
app has the same list under **Devices**.

## If it doesn't connect

- **"Cannot reach the phecloud server"**: the address or port is wrong, or a firewall blocks port 7400. From another
  computer, try `openssl s_client -connect host:7400`.
- **"The server certificate does not match the pinned fingerprint"**: the server's certificate changed, for example after
  a fresh install. Pair again and compare the new fingerprint.
- **"Pairing or authentication failed"**: the code was already used, ran out, or was mistyped. Make a new one.
