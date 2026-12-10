# The Android app

Inaba Yoke for Android (`me.alex4386.inaba.yoke`), in Kotlin and Jetpack Compose. For now it signs in (through the server’s own page in the browser, or on another device with a code, as `inaba login` does, where the phone’s WebView is older than the web UI needs), lists hosts and their threads, opens a thread natively (the conversation, sending, stopping, answering the agent’s questions, and the driver seat), and gets notifications.

## Builds

There are two flavors. They differ only in how notifications arrive.

| Flavor | Notifications | For |
| --- | --- | --- |
| `fdroid` | Over the app's own connection to the server (`WatchNotifications`), kept by a foreground service | F-Droid: free dependencies only |
| `play` | The same, or through FCM and the push relay, sealed to the device | A build with its own Firebase project |

Both run on Android 7.0 (API 24) and later, as far down as AndroidX goes:

- Before Android 12 there are no wallpaper colors, so the app uses Material's own.
- Before Android 7.1.1 the system doesn't trust Let's Encrypt, so the app carries its roots (`res/raw`).

The app trusts the certificate authorities you installed on the phone yourself, as well as the system's, so a server with a certificate from your own CA works once its CA is installed (Settings › Security › Encryption & credentials › Install a certificate). This is not certificate pinning: any server those authorities vouch for is trusted.

The `play` flavor offers FCM only when it is built with a Firebase project. Pass it as Gradle properties, for example in `~/.gradle/gradle.properties`:

```
yoke.firebase.project=…
yoke.firebase.app=…
yoke.firebase.apiKey=…
yoke.firebase.sender=…
yoke.pushRelay=https://inaba-relay.example.com
```

The relay then needs the same project's service account as `push.relay.serve.fcm.credentials` (`--push-fcm-credentials`).

## Building

You need:

- JDK 21.
- The Android SDK (platform 37.2) and NDK (the `ndkVersion` in `app/build.gradle.kts`). Put the SDK's path in `local.properties` as `sdk.dir`.
- Go, at the version `go.mod` asks for, on `PATH` (or give it as the Gradle property `yoke.go`).

Gradle builds libinaba's yoke subset (`cmd/libinaba`) with Go for each ABI, as `libinaba.so`. The app reaches it over JNI (`cmd/libinaba/jni.go`, `Libinaba.kt`). It carries the app's calls to hosts too: straight to a host over WebRTC when it can, through the server otherwise, as the iPhone app does.

The terminals are drawn by ConnectBot's [termlib](https://github.com/connectbot/termlib) (Apache-2.0, with libvterm, MIT), a dependency from Maven Central.

```
./gradlew assembleFdroidRelease
./gradlew connectedFdroidDebugAndroidTest   # on a device or emulator: libinaba over JNI
```

The API comes from the repository's own protos at build time. `app/src/main/proto/inaba` links to `../../proto/inaba`, and Gradle gets protoc and the Connect plugin from Maven Central. Nothing generated is checked in.

## Releases

- **Where it ships:** each `v*` tag's release gets `inaba-yoke-<tag>.apk` attached: the `fdroid` flavour, signed with the app's key (`YOKE_ANDROID_KEYSTORE`, `.github/workflows/release.yml`).
- **The F-Droid repository:** [Alex4386/fdroid-repo](https://github.com/Alex4386/fdroid-repo) publishes the newest ones at <https://fdroid.alex4386.me> within the hour.
- **The version comes from the tag:** `versionName` is the tag without its `v` (`-Pyoke.versionName`), and `versionCode` is reckoned from it so that it always rises (see `versionCodeOf` in `app/build.gradle.kts`). A local build is `0.0.0-dev.1`.
- **The key is for good:** an APK signed with another one cannot update the installed app. A Play build, later, is signed by Google's key instead, so Play cannot replace the F-Droid one.

## F-Droid

- The store listing is in `fastlane/metadata/android`.
- F-Droid builds the `fdroid` flavor from source, in the `apps/android/app` subdirectory.
- Its recipe needs the NDK (`ndk:`) and Go, at `go.mod`'s version.
