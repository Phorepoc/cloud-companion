# Android in the browser (optional)

This add-on runs Android on your server and shows it in a page of the web app. You use it with touch, mouse and keyboard,
with sound and a shared clipboard. Apps keep running when you close the page.

Android runs in a container ([Redroid](https://github.com/remote-android/redroid-doc)). A small bridge program,
`pheandroid`, streams its screen to your browser and sends your taps and keys back.

## What you need

None of this comes with Cloud Companion:

- **An x86_64 server** with the `binder_linux` kernel module loaded (every Redroid setup needs it).
- **A Redroid image.** Pull the Redroid image yourself and build ours on top of it:

  ```
  docker build -t phe-redroid-native:13 -f deploy/android/Dockerfile.redroid-native deploy/android
  ```

  This removes the layer that runs ARM apps, so only apps built for x86_64 install. Checking the licence of what's inside
  the Redroid image is up to you.
- **The scrcpy server file**, `scrcpy-server-v<version>`, from <https://github.com/Genymobile/scrcpy/releases>. Its version
  must match `PHE_SCRCPY_VERSION` (default `5.0.1`).

## Turning it on

```
export PHECLOUD_ANDROID_SECRET=$(openssl rand -hex 32)     # keep it in your env file
export PHE_SCRCPY_JAR=/path/to/scrcpy-server-v5.0.1
F="-f docker-compose.yml -f docker-compose.hub.yml -f docker-compose.android.yml --profile hub --profile tls --profile android"
docker compose $F pull && docker compose $F up -d
```

Then open **Android** in the web app. Only owner devices can use it.

## Using it

- **Touch and keys:** tap or click the screen; what you type goes to the selected field. The **Back**, **Home** and
  **Recent** buttons sit beside the screen.
- **Scroll wheel:** scrolls what's under the pointer.
- **Right-click menu:** **Copy** and **Cut** when text is selected, **Paste** and **Select all** in a text field, and
  always **Back**, **Home** and **Recent apps**. On a touch screen, a long press works as on a phone.
- **Rotation:** turn Android from its own quick settings; the page follows.
- **Sound:** off until you press **Sound** (browsers only play sound after a click). Needs Android 11 or newer.
- **Clipboard:** **Paste to phone** (or Ctrl+V) sends your text to Android and pastes it. **Copy from phone** (or Ctrl+C,
  Ctrl+X) brings Android's selected text to your computer.
- **Installing apps:** **Install apps** takes an APK file (up to 512 MB), or an F-Droid package name such as
  `org.fossify.notes`, which the server downloads from f-droid.org. Apps that only come for ARM won't install.
- **Reconnect** starts the stream again. Only one person can watch at a time: a new viewer takes over, and the old page
  says so.

### Screen size

Android's screen takes the shape of your window. On a phone you get a tall phone screen. On a tablet or computer you get a
large landscape screen, so apps use their tablet layouts. Resize the window and Android follows after a moment.

A bigger screen costs more processor time. On a small server, lower `PHE_ANDROID_MAX_DISPLAY`.

### Page options

Add these to the page's address, for example `#/android?size=720&fps=30`:

| option | default | what |
|---|---|---|
| `size` | 720 (1280 on a large screen) | the video's longest edge, in pixels |
| `fps` | 30 | frames per second |
| `kbps` | 2000 | video bit rate |
| `codec` | `h264` | or `vp8`, `vp9` |
| `audio` | on | `0` turns sound off |
| `kind` | from your screen | `phone` or `large` |

## Saving memory when nobody is looking

When nobody has watched for 15 minutes, the bridge stops the Android container. It starts again when you next open the
page, which shows **Starting Android…** meanwhile. Installed apps and their data stay, but nothing runs while it's
stopped: no music, no downloads.

| setting | default | what |
|---|---|---|
| `PHE_ANDROID_PARK_AFTER` | `15m` | how long to wait; `0` keeps Android running all the time |
| `PHE_ANDROID_PARK` | `stop` | `pause` freezes Android instead: it comes back at once, but keeps using its memory |
| `PHE_ANDROID_MAX_DISPLAY` | `1600` | the longest edge of a large screen, in pixels |

The bridge never gets full Docker access. It goes through a proxy that can only start, stop, pause and look at containers.

## Security

- The Android container runs `privileged`, because Redroid needs it. It stays on the internal Docker network; nothing
  opens its debug (adb) port to the outside.
- Only an owner device can open a stream. The bridge refuses any stream without a valid, short-lived ticket.
- Android on your server holds whatever you sign in to on it. Treat its `redroid-data` volume like the data on a phone.
