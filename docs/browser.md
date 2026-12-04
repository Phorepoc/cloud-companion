# The Browser page

The Browser page runs Firefox on your server and shows it in the web app. The tabs, address bar, menus and dialogs are
Cloud Companion's own. There is one Firefox shared by all your devices, so a tab you open on your phone is there on your
laptop too.

## Turning it on

- **On a board** (installed from a Cloud Companion image): open **Settings → Features → Browser**. It needs a board with
  8 GB of memory, and asks for the server's address on your network.
- **By hand**: run `docker compose -f docker-compose.yml -f docker-compose.browser.yml up -d`. Set
  `PHECLOUD_BROWSER_PASSWORD` and `PHECLOUD_BROWSER_SECRET` to long random strings, and `PHE_BROWSER_IP` to the address
  your devices reach the server at.

The picture goes straight to your devices over UDP ports 59100 to 59120, so those must be reachable. The page also needs
a secure address (https, or localhost).

| Setting | What it does |
|---|---|
| `PHE_BROWSER_MEM` (default `3g`), `PHE_BROWSER_CPUS` (default `2`) | the container's memory and CPU limits. The memory also decides how many tabs stay loaded |
| `PHE_BROWSER_CA` | a CA certificate (PEM file, path inside the container) that Firefox should trust, for sites on your own network |
| `PHECLOUD_DOWNLOADS_AT` | where the Downloads folder is, if you moved `PHECLOUD_FILES_DIR` |

## What it does

- **Tabs**: as many as you like. When there are more than fit in memory, the tabs you haven't used for longest are
  unloaded. They stay in the list and load again when you pick them. **Settings → Browser** shows the limit and lets you
  set your own.
- **Desktop site**: a switch per tab. Off, sites show their phone version.
- **Send to device**: open the page on another of your devices. That device asks whether to open it in the Browser page
  or in its own browser.
- **Files**: when a site asks you to choose a file, you pick it from the device you are using. Downloads go to
  **Files → Downloads**.
- **Clipboard**: paste from your device into a page, and copy from a page back to your device.
- **Bookmarks, history and zoom** work as in any browser.

## Passkeys

When a site asks for a passkey, the request goes to the device you are using, and that device's own passkeys answer
(your phone or computer, a security key, or a password manager). Cloud Companion keeps no keys.

A web page can't answer for another site by itself, so this needs a helper app on your device that offers
`window.phePasskeys` to the Browser page (see `web/src/passkeys.ts`). Without one, the page tells you, and the site is told
"not allowed" so it can offer another way to sign in.

## Old phones

Phones that can't run modern web pages, like the Nokia 701, use the same Firefox through the phone link. The server lays
the page out at the phone's width and sends it as pictures. The phone scrolls on its own and sends taps and typing back.
[architecture.md](architecture.md) explains how.

Each phone has its own cookies, so signing in on one phone doesn't sign you in on another phone or in the Browser page.
When a site's certificate isn't trusted, the phone asks whether to continue. Files a page downloads are saved to
**Files → Downloads**. To set up a Phorepoc phone, see [phorepoc-phone.md](phorepoc-phone.md).

Without the browser add-on, the rest of Cloud Companion works as usual, and a phone's browser says it is not set up.

## Your data

The Firefox container keeps nothing itself:

- your sign-ins, cookies, settings, bookmarks and history are in the `phecloud-browser` volume;
- downloads go to **Files → Downloads** (the `phecloud-downloads` volume, the only part of your data Firefox can see);
- on a board, the nightly backup copies both.
