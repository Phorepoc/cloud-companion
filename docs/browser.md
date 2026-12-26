# Browser

Browser is an optional add-on that runs Firefox on your Cloud Companion server and displays it in the web app. Your tabs,
sign-ins, bookmarks and history are stored on the server and are available on every device with **Browser** in its [list](access.md).

## Before you begin

- The server needs at least 8 GB of memory.
- Your devices must be able to reach the server on UDP ports 59100–59120.
- The web app must be opened over HTTPS (or on localhost).

## Turn on Browser

**On a Cloud Companion board**

1. Open **Settings → Features**.
2. Select **Browser**, then follow the instructions on screen. You are asked for the server's address on your network.

**With Docker Compose**

1. Set `PHECLOUD_BROWSER_PASSWORD` and `PHECLOUD_BROWSER_SECRET` to long random values.
2. Set `PHE_BROWSER_IP` to the address your devices use to reach the server.
3. Run:

   ```
   docker compose -f docker-compose.yml -f docker-compose.browser.yml up -d
   ```

### Settings

| Variable | Description |
|---|---|
| `PHE_BROWSER_MEM` | Memory limit for the Firefox container. Default: `3g`. Determines how many tabs stay loaded. |
| `PHE_BROWSER_CPUS` | CPU limit for the Firefox container. Default: `2`. |
| `PHE_BROWSER_CA` | Path, inside the container, to an additional CA certificate (PEM) that Firefox trusts. Use it for sites on your own network. |
| `PHECLOUD_DOWNLOADS_AT` | Location of the Downloads folder, if you changed `PHECLOUD_FILES_DIR`. |

## Use Browser

- **Tabs.** You can open any number of tabs. When memory runs low, the tabs you have not used for the longest time are
  unloaded; they reload when you select them. To view or change the limit, go to **Settings → Browser**.
- **Desktop site.** Turn on **Desktop site** for a tab to request the desktop version of a site.
- **Send to device.** Opens the current page on another of your devices. That device asks whether to open it in Browser
  or in its own browser.
- **Uploads and downloads.** When a site asks for a file, you choose it from the device you are using. Downloaded files
  are saved to **Files → Downloads**.
- **Clipboard.** Copy and paste work between the page and your device in both directions.

## Sign in with a passkey

When a site requests a passkey, Browser forwards the request to the device you are using, which answers with its own
passkeys, security key or password manager. Cloud Companion does not store any keys.

This requires a companion app on your device that provides `window.phePasskeys` to the web app (see
`web/src/passkeys.ts`). Without it, Browser shows a message and the site is told the request was not allowed, so it can
offer another way to sign in.

## Use Browser on older phones

Phones that cannot display modern websites, such as the Nokia 701, connect to the same Firefox through the phone link.
The server lays out each page at the phone's screen width and sends it as images; the phone scrolls locally and sends
taps and text back. For setup, see [Phorepoc phone](phorepoc-phone.md). For technical details, see
[How Cloud Companion works](architecture.md).

- Each phone has its own cookies, separate from other phones and from Browser in the web app.
- If a site's certificate cannot be verified, the phone asks whether to continue.
- Downloaded files are saved to **Files → Downloads**.

If Browser is not turned on, the rest of Cloud Companion works normally and the phone's browser reports that it is not set
up.

## Where your data is stored

The Firefox container itself stores nothing.

| Data | Location |
|---|---|
| Sign-ins, cookies, settings, bookmarks, history | `phecloud-browser` volume |
| Downloads | `phecloud-downloads` volume (the only part of your files Firefox can access) |

On a Cloud Companion board, both volumes are included in the nightly backup.
