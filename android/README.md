# Cloud Companion SMS for Android

Cloud Companion SMS lets Cloud Companion send and receive text messages through your phone's SIM card. The app uploads
your received and sent messages, sends the messages you write in the web app, and reports whether each message was sent,
delivered or failed. For the server side, see [SMS](../docs/sms.md).

The app is written in Kotlin, has no third-party dependencies, and is licensed under AGPL-3.0-only.

## Pair the app with a server

1. On the server, run `phecloud paircode`.
2. In the app, enter the server address and the pairing code.
3. Tap **Fetch fingerprint**, and compare the fingerprint shown, digit by digit, with the one printed by `paircode`.
4. Tap **Pair**.

After pairing, the app signs every request with the phone's own key and connects only to a server whose certificate
matches the fingerprint. Plain `http://` addresses require no fingerprint; they are accepted only in debug builds and are
intended for your own network or VPN.

## Behavior

| Function | Description |
|---|---|
| Synchronization | Runs every 15 minutes, when a message arrives, when a delivery report arrives, and when you tap **Sync now**. The first synchronization uploads the newest 500 messages from each folder. Uploading a message twice has no effect. |
| Offline queue | Messages stay on the phone until the server confirms receipt, so none are lost if the network drops or the app closes. |
| Sending | Messages queued in the web app are sent once each. Long messages are sent in parts. |
| Do-not-sync list | One number, short code or sender name per line, for example `BANK`, `22395` or `+49 171 5550100`. Numbers match on their last nine digits. Messages from these senders are never uploaded. |

## Limitations

- Group messages and MMS are not synchronized.
- Messages sent by the app do not appear in the phone's messaging app; the server stores them.
- The phone's key is encrypted with the Android Keystore. If you restore the app on another phone, it is not paired.
  To revoke a lost phone, run `phecloud revoke <id>` on the server.
- Android battery optimization (Doze) can delay the 15-minute synchronization. Incoming messages are still synchronized
  immediately.

## Build the app

The build runs in Docker and does not require a local Android SDK.

1. Build the build image, which contains Android SDK 34, Gradle 8.7 and JDK 17:

   ```
   docker build -t phe-android-build android/docker
   ```

2. Run the unit tests and build the debug APK:

   ```
   cd android
   docker run --rm -v phe-android-gradle:/opt/gradle-home -v "$PWD":/work phe-android-build gradle --no-daemon test
   docker run --rm -v phe-android-gradle:/opt/gradle-home -v "$PWD":/work phe-android-build gradle --no-daemon assembleDebug
   ```

3. Install `app/build/outputs/apk/debug/app-debug.apk` with `adb install`.

On Windows with Git Bash, set `MSYS_NO_PATHCONV=1` and use `$(pwd -W)` instead of `$PWD`.

The synchronization logic is in `Core.kt`, with unit tests in `app/src/test/`. `Android.kt`, `SyncJob.kt` and
`MainActivity.kt` connect this logic to the Android platform.

### Build a release

`assembleRelease` signs the APK with the key described in `android/keystore.properties` (`storeFile`, `storePassword`,
`keyAlias`, `keyPassword`). Without this file, the build produces an unsigned APK. Git ignores `keystore.properties`,
`signing/` and `*.jks`; never commit the key.

To create a key and build a signed release, run these commands inside the build image:

```
keytool -genkeypair -keystore signing/release.jks -storepass <pw> -keypass <pw> -alias phesms -keyalg RSA -keysize 2048 -validity 3650 -dname "CN=Cloud Companion SMS"
printf 'storeFile=signing/release.jks\nstorePassword=<pw>\nkeyAlias=phesms\nkeyPassword=<pw>\n' > keystore.properties
gradle --no-daemon assembleRelease
```

Release builds reject plain `http://` server addresses.
