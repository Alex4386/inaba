# Conventions: the Android app

A draft, written with the first Android app. The rules from the Apple conventions carry over where they are not about Apple.

- **Follow the current Material 3 Expressive, checked, not recalled.**
  - Look at the current Android 16 system apps (Settings, Messages, Phone) and the Material 3 docs before placing a control.
  - Your memory of Material Design is older than Expressive.
- **System components first.**
  - Use Compose Material 3: `MaterialExpressiveTheme`, `LargeFlexibleTopAppBar`, `ListItem`, and `SegmentedListItem` for settings.
  - Don't draw your own when Material 3 has one.
- **The wallpaper's colors.** Use dynamic color, as the system apps do. There is no brand palette in the app; the icon carries it.
- **Platform first, our behavior second.**
  - Don't rewire Android's behavior (back, notifications, battery) to match another platform.
  - If they clash, it needs a redesign: tell the user about the clash.
- **Feature, realigned for the platform.** Where the web UI has a pattern Android does not, use the closest thing Android does.
- **Try to match up feature-parity with iOS yoke**
- **Free dependencies only in `fdroid`.**
  - Anything from Google Play services or Firebase goes in `play` alone (`playImplementation`, `src/play`).
  - Nothing in `main` may need it.
- **No generated code checked in.** The protos are compiled at build time, as F-Droid builds from source.
- **Business routines are not duplicated.**
  - They come from libinaba's yoke subset over JNI (`cmd/libinaba/jni.go`, `Libinaba.kt`).
  - Gradle builds it with Go for each ABI.
  - A routine the app needs gets a JNI function there, calling the same `internal/` code as the C one.
