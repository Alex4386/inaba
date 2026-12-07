# yoke: notes for whoever works on it

How yoke behaves and what shipping it takes, as it was when this was written. **It may be out of
date: the source comes first** (`apps/apple/InabaYoke`, `apps/apple/InabaKit`, and the server's
`proto/inaba`). If you find it wrong, or your change makes it wrong, fix it here. The page for
people is [docs/YOKE.md](../YOKE.md).

Its name is **Inaba Yoke** wherever a person sees it (Home Screen, App Store, its own text, docs
for people); `yoke` is the short name in code, targets and these notes.

Swift doesn't run on Android, so an Android yoke can't share the Swift code. What every yoke shares
is the rules below, so they behave the same and nobody reverse-engineers the other one.

## The rules

The server is the boss. A yoke keeps nothing on it that the web UI wouldn't.

- **API**: everything comes from `proto/inaba`. Each platform generates its code with `make gen`
  (Swift lands in `apps/apple/InabaKit`). Calls are Connect in the binary format, as the web UI's:
  the server's own services at its address, a host's at `/hosts/{host_id}`.
- **Credential**: one API token per device, sent as `Authorization: Bearer <secret>`, kept in the
  platform's safe (iOS: the Keychain). Never the password. It's named like
  `Inaba Yoke on iPhone, Dec 1, 2026` (`Session.device`), so it can be found and revoked under API tokens
  in the web UI. If the server stops knowing it (`unauthenticated`), the app signs out.
- **Signing in**: always on the server's own sign-in page, the native app way (RFC 8252, with PKCE),
  so it offers whatever the server does (password and two-step, passkey, single sign-on) and the app
  draws no sign-in form of its own. Open `/ui/?app=<base64url SHA-256 of a verifier>` in the system's
  sign-in browser (ASWebAuthenticationSession on iOS, Custom Tabs on Android). Once signed in, the page
  asks before handing over (any app could open it), and `CreateAppCode` sends it back to
  `me.alex4386.inaba://auth-callback?code=` (good once, for two minutes). The code and the verifier go
  to `ExchangeAppCode` for a token. A caught code is worthless without the verifier.
- **Server address**: whatever is typed or pasted. No scheme means `https://`, and anything from
  `/ui` on is cut, so a whole page address works. Plain http only on the local network.
- **Layout**: hosts, then a host's threads, then a thread. Three columns when the screen is wide
  (iPad, Mac, tablets, foldables), a stack when it isn't. Each platform dresses it its own way
  (Apple's HIG, Material 3).
- **Notifications**: when the server forwards them (`push.relay.enable`), through the push relay the
  build names (`YokePushRelay` in Info.plist, `internal/pushrelay`). The relay sees a sealed handle
  and a sealed notification only; the notification extension opens it on the device.

## iOS and the Mac

One target, InabaYoke, for iPhone, iPad and the Mac (Mac Catalyst, sandboxed for the Mac App
Store). The code is split by feature, as an Android app splits its packages: `App`, `SignIn`,
`Hosts`, `Threads`, `Workspace`, `Files`, `Git`, `HostSettings`, `Settings`, `Account`, `Admin`.
Business logic shared with the Go side should go through libinaba's yoke subset
(`cmd/libinaba/libinaba.yoke.h`, called through `InabaAPI/Libinaba.swift`), not a Swift copy. The
copies left to move there: `validBranchName`, the diff parsing in `Diff.swift`, and the driver
seat's rules in `HostWorkspace.swift` (who may take a seat, when a window takes a free one, and
whether its holder is another user), copied from `web/src/Thread.tsx` and
`web/src/components/presence.tsx`.

## Direct connections

As the web UI does, yoke reaches a host straight over WebRTC when it can, and through the server's
relay otherwise. It is libinaba's (`internal/peerlink`): `Inaba.host(_:)` sends every call to a proxy
on the loopback address, which carries it over a data channel to the host once the connection is up,
and through the relay until then, and again when it drops (made again 30 seconds on). A call that cannot
open its channel goes through the relay instead. The connection is made with the call's own token,
and only calls with that token use it, so another program on the same machine reaching the port gets
nothing it could not get from the server. Going to the background drops them, as iOS may end them
without a word; Host › About says which way calls go. The notification extension's libinaba is built
without it (`LibinabaYokeExtension.xcframework`), so it carries no WebRTC; the watch has no libinaba.

## Apple Watch

`InabaYokeWatch` (`me.alex4386.inaba.yoke.watch`) is embedded in InabaYoke and installed with it,
for iOS only (`platformFilter = ios` keeps it out of Mac Catalyst). It runs on its own: the iPhone hands
it the server and token over WatchConnectivity (`App/WatchLink.swift`), which it keeps in its own
Keychain and calls the server with directly, the iPhone near or not. Signing out on the iPhone signs it
out. It lists every online host's threads, those asking first, and on one it shows the last turns,
replies, answers permission requests and single-choice forms, stops a turn and takes the driver seat.
Notifications are the iPhone's, shown on the watch by the system; a tap opens the thread from the
notification's `url`. Turned on in its Settings (`WatchPush.swift`), the watch also gets its own: it
registers its APNs token with the relay as `apns-watch` (topic `<Topic>.watch`) and gives the server its
own key, which its extension `InabaYokeWatchNotifications` opens with CryptoKit (`SealedPush`, the same
layout as `internal/pushseal`). The server gives each alert one APNs id for all of an account's devices;
a watch "quiet while iPhone is connected" carries it as the iPhone does, and watchOS shows the two as one
(it waits for the iPhone's copy), while one registered `apart` gets an id of its own and rings anyway.

libinaba cannot be in it, as Go does not build for watchOS: `InabaAPI` leaves out what calls libinaba
there (`#if canImport(LibinabaYoke)`), and the watch app needs none of it. Its seat rules are a copy of
`HostWorkspace.swift`'s, so they join the copies listed above.

## Shipping it to the App Store

Already in the app:

- A privacy manifest that says nothing is tracked or collected, and that it uses UserDefaults
  (the last server, its token id, and settings).
- "No fancy crypto" for export compliance: HTTPS and the system's own crypto.
- The [privacy policy](../YOKE-PRIVACY.md) and support links, in Settings and below the sign-in.
- English, Korean, Japanese and Chinese (both scripts).
- Dynamic Type, VoiceOver, and the iPad and Mac things: every orientation, windows, and the
  system's shortcuts (⌘N a new window, ⌘, Settings, ⌘R Refresh, ⇧⌘N a new thread, ⌥⌘I the inspector),
  and Host and Thread menus with every toolbar and More menu command (⌘. Stop, ⌘Return Send Now).

What's left, mostly not code:

1. **Signing and TestFlight.** Every `v*` tag uploads Inaba Yoke to TestFlight (the `testflight` job in
   [release.yml](../../.github/workflows/release.yml)). `v1.2.3-rc.1` becomes 1.2.3, and the build
   number is the run number, so it always goes up. Sending it to review is by hand, from a
   TestFlight build. It wants, once:
   - `me.alex4386.inaba.yoke`, `me.alex4386.inaba.yoke.notifications`,
     `me.alex4386.inaba.yoke.watch` (Push Notifications, and the App Group `group.me.alex4386.inaba.yoke.watch`)
     and `me.alex4386.inaba.yoke.watch.notifications` (the same App Group) registered, and an App
     Store Connect record for the app
   - an **Apple Distribution** certificate, exported as a .p12, in `IOS_CERT_P12` (base64) and
     `IOS_CERT_PASSWORD`
   - **App Store** provisioning profiles for the app, its notification extension, its watch app and the
     watch's notification extension, in `IOS_PROFILE`, `IOS_NOTIFICATIONS_PROFILE`, `IOS_WATCH_PROFILE` and
     `IOS_WATCH_NOTIFICATIONS_PROFILE` (base64). They expire after a year
   - the App Store Connect key (`NOTARY_*`) does the upload; the Developer role is enough

   Without the certificate the job skips the upload, so forks don't try.
2. **A demo server for the reviewer.** Public HTTPS, up for the whole review, a password account
   without two-step sign-in, a host that stays online, and a few threads to look at.
3. **App Store Connect.** Privacy policy URL (that doc on GitHub), support URL (the issues),
   screenshots for iPhone 6.9" and iPad 13" taken signed in to the demo server, and the Store name,
   Inaba Yoke, as the Home Screen says.
4. **App Privacy: "Data Not Collected".** [docs/YOKE.md](../YOKE.md) says why. It stops being true
   the day the developer runs an inaba server people sign in to: a hosted one, or anything yoke
   talks to by default, crash reporting and analytics included. Then the labels have to say what
   that server keeps (at least name and email from single sign-on, user ID, and user content like
   prompts, code and files), and the privacy manifest has to list the same. The review's demo
   server doesn't count. The push relay the build names (`YOKE_PUSH_RELAY`,
   inaba-relay.alex4386.me) is the developer's: check that the labels and the policy account for
   it, even though it only forwards sealed data. The policy does not mention it yet.
5. **Review notes**, something like:

   > Inaba Yoke is a client for inaba, a self-hosted server that runs coding agents on the user's own
   > computers (think Home Assistant or Nextcloud apps). Accounts belong to that server; the app
   > creates none. A server's admin may set up single sign-on with their own identity provider,
   > and that's what "Sign In with …" opens. It's not a social login the app offers.
   > Demo: server `https://…`, username `…`, password `…`. Pick the host, then a thread.

## Android

Not yet. When it happens, it follows the rules above: Kotlin generated from `proto/inaba` with its
own `buf.gen` template, Connect-Kotlin for the calls, the token in the Android Keystore, Custom Tabs
for single sign-on, and FCM through the push relay (or fetching from its own server) for notifications.
