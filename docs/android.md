# Android

Android is an optional add-on that runs Android on your Cloud Companion server and displays it in the web app. You can
use it with touch, mouse and keyboard, with sound and a shared clipboard. Apps keep running after you close the page.

Android runs in a [Redroid](https://github.com/remote-android/redroid-doc) container. A bridge program, `pheandroid`,
streams the screen to your browser and sends your input back to Android.

## Before you begin

Cloud Companion does not include the following components.

- A server whose Linux kernel has binder and uses 4 KB memory pages. Redroid requires both.
  - **x86_64 server:** load the `binder_linux` kernel module.
  - **Raspberry Pi 4 or 5 with 4 GB or more:** the Raspberry Pi OS kernel includes binder. A Pi 5 must start the 4 KB-page
    kernel: the Cloud Companion board image sets `kernel=kernel8.img` in `/boot/firmware/config.txt`. On another Pi 5
    system, add that line under `[pi5]` and restart. A 4 GB board runs Android, but slowly; 8 GB is better.
- A Redroid image. Pull the Redroid image, then build the Cloud Companion image on top of it:

  ```
  docker build -t phe-redroid-native:13 -f deploy/android/Dockerfile.redroid-native deploy/android
  ```

  On x86_64, this build removes the layer that runs ARM apps, so only apps built for x86_64 can be installed. On a
  Raspberry Pi, the image runs ARM apps. You are responsible for
  checking the licences of the software in the Redroid image.
- The scrcpy server file, `scrcpy-server-v<version>`, from <https://github.com/Genymobile/scrcpy/releases>. Its version
  must match `PHE_SCRCPY_VERSION`. Default: `5.0.1`.

## Turn on Android

1. Generate a secret and store it in your environment file:

   ```
   export PHECLOUD_ANDROID_SECRET=$(openssl rand -hex 32)
   ```

2. Set the path to the scrcpy server file:

   ```
   export PHE_SCRCPY_JAR=/path/to/scrcpy-server-v5.0.1
   ```

3. Start the containers:

   ```
   F="-f docker-compose.yml -f docker-compose.hub.yml -f docker-compose.android.yml --profile hub --profile tls --profile android"
   docker compose $F pull && docker compose $F up -d
   ```

4. In the web app, open **Android**. Only owner devices can use it.

## Use Android

- **Touch and keyboard.** Tap or click the screen. Text you type goes to the selected field. The **Back**, **Home** and
  **Recent** buttons are beside the screen.
- **Scroll wheel.** Scrolls the content under the pointer.
- **Context menu.** Right-click to show **Copy** and **Cut** when text is selected, **Paste** and **Select all** in a text
  field, and **Back**, **Home** and **Recent apps** at all times. On a touch screen, touch and hold as you would on a phone.
- **Rotation.** Rotate the screen from Android's quick settings. The page follows the rotation.
- **Sound.** Select **Sound** to turn on sound; browsers play sound only after a click. Sound requires Android 11 or later.
- **Clipboard.** **Paste to phone** (or Ctrl+V) sends your text to Android and pastes it. **Copy from phone** (or Ctrl+C,
  Ctrl+X) copies the selected text in Android to your computer.
- **Install apps.** **Install an APK file** accepts an APK file of up to 512 MB. **Install from F-Droid** asks for a package
  name such as `org.fossify.notes`, which the server downloads from f-droid.org. On an x86_64 server, apps available only for ARM cannot be installed.
- **Reconnect.** Restarts the stream. Only one viewer can be connected at a time. A new viewer takes over the stream, and
  the previous page shows a message.

### Screen size

The Android screen matches the shape of your window. On a phone, it is a portrait phone screen. On a tablet or computer, it
is a large landscape screen, and apps use their tablet layouts. When you resize the window, Android adjusts after a moment.

A larger screen uses more processor time. On a small server, lower `PHE_ANDROID_MAX_DISPLAY`.

### Page options

Add options to the page address, for example `#/android?size=720&fps=30`.

| Option | Description |
|---|---|
| `size` | Longest edge of the video, in pixels. Default: `720` (`1280` on a large screen). |
| `fps` | Frames per second. Default: `30`. |
| `kbps` | Video bit rate. Default: `2000`. |
| `codec` | Video codec: `h264`, `vp8` or `vp9`. Default: `h264`. |
| `audio` | Set to `0` to turn sound off. Default: on. |
| `kind` | Screen type: `phone` or `large`. Default: based on your screen. |

## Save memory when Android is not in use

When no one has viewed Android for 15 minutes, the bridge stops the Android container. The container starts again when you
next open the page, which shows **Starting Android…** in the meantime. Installed apps and their data are kept, but nothing
runs while the container is stopped, including music and downloads.

| Variable | Description |
|---|---|
| `PHE_ANDROID_PARK_AFTER` | Idle time before Android is stopped. `0` keeps Android running. Default: `15m`. |
| `PHE_ANDROID_PARK` | Set to `pause` to freeze Android instead of stopping it. Android then resumes immediately but keeps using its memory. Default: `stop`. |
| `PHE_ANDROID_MAX_DISPLAY` | Longest edge of a large screen, in pixels. Default: `1600`. |

The bridge has no full Docker access. It uses a proxy that can only start, stop, pause and inspect containers.

## Security

- The Android container runs in privileged mode, which Redroid requires. It is connected only to the internal Docker
  network, and its adb port is not exposed outside it.
- Only owner devices can open a stream. The bridge rejects any stream without a valid, short-lived ticket.
- Android on your server holds the data of every account you sign in to on it. Protect its `redroid-data` volume as you
  would the data on a phone.
