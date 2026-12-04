# Cloud Companion SMS for Android

This Android app lets Cloud Companion send and receive text messages through your phone's SIM. It uploads your inbox and
sent messages, sends the texts you wrote in the web app, and reports back whether each one was sent, delivered or failed.
See [docs/sms.md](../docs/sms.md) for the server side.

It is written in Kotlin, uses no outside libraries, and is licensed AGPL-3.0-only.

## What it does

- **Pairing.** Enter the server's address and a pairing code from `phecloud paircode`. Tap **Fetch fingerprint** and
  compare the fingerprint it shows, digit by digit, with the one `paircode` printed. Then tap **Pair**. From then on, every
  request is signed with the phone's own key, and the app only talks to a server whose certificate matches that
  fingerprint. A plain `http://` address (debug builds only, for your own network or VPN) needs no fingerprint.
- **Sync.** Every 15 minutes, when a text arrives, when a send report arrives, or when you tap **Sync now**. The first
  sync takes the newest 500 messages from each box. Sending the same message twice does no harm.
- **Works offline.** Messages wait on the phone until the server confirms it has them, so nothing is lost if the network
  drops or the app is closed.
- **Sending.** Texts queued in the web app are sent once each, long ones in parts.
- **Do not sync list.** One number, short code or sender name per line (`BANK`, `22395`, `+49 171 5550100`). Numbers
  match on their last nine digits. Messages from these senders are never uploaded.

## Limits

- Group messages and MMS aren't synced.
- Texts the app sends don't appear in the phone's own messages app; the server keeps them.
- The phone's key is stored encrypted with Android's key store. Restoring the app onto another phone leaves it unpaired.
  To cut off a lost phone, run `phecloud revoke <id>` on the server.
- Android's battery saving (Doze) can delay the 15-minute sync. An incoming text still syncs at once.

## Building

You only need Docker; no Android SDK on your machine.

```
docker build -t phe-android-build android/docker          # Android SDK 34, Gradle 8.7, JDK 17
cd android
docker run --rm -v phe-android-gradle:/opt/gradle-home -v "$PWD":/work phe-android-build gradle --no-daemon test
docker run --rm -v phe-android-gradle:/opt/gradle-home -v "$PWD":/work phe-android-build gradle --no-daemon assembleDebug
```

The debug APK lands in `app/build/outputs/apk/debug/app-debug.apk`; install it with `adb install`. On Windows with Git
Bash, add `MSYS_NO_PATHCONV=1` and use `$(pwd -W)` for `$PWD`.

The sync logic lives in `Core.kt` and is unit-tested in `app/src/test/`. The other files (`Android.kt`, `SyncJob.kt`,
`MainActivity.kt`) only connect it to Android.

### Release build

`assembleRelease` signs the APK with the key described in `android/keystore.properties` (`storeFile`, `storePassword`,
`keyAlias`, `keyPassword`). Without that file you get an unsigned APK. Never commit the key: `keystore.properties`,
`signing/` and `*.jks` are ignored by git. To make a key (inside the build image):

```
keytool -genkeypair -keystore signing/release.jks -storepass <pw> -keypass <pw> -alias phesms -keyalg RSA -keysize 2048 -validity 3650 -dname "CN=Cloud Companion SMS"
printf 'storeFile=signing/release.jks\nstorePassword=<pw>\nkeyAlias=phesms\nkeyPassword=<pw>\n' > keystore.properties
gradle --no-daemon assembleRelease
```

Release builds refuse plain `http://` servers.
