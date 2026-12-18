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
- **Credential**: one token per device, sent as `Authorization: Bearer <secret>`, kept in the
  platform's safe (iOS: the Keychain). Never the password. It is an app's sign-in (`store.KindApp`):
  it works as an API token does but expires as a browser's sign-in, and is listed apart from both
  (`ListApps`, Signed-In Apps in the web UI's profile and in yoke's settings), with where and when it
  was made and last used, the device it is on, and the addresses it was used from (`ListSignInAddresses`).
- **User-Agent**: every call, sign-in's too, says what the app is on, as `InabaYoke/<version> (<model id>; <system>)`
  on Apple's systems (`Inaba.userAgent`, `InabaKit/Sources/InabaAPI/UserAgent.swift`) and
  `InabaYoke/<version> (<maker>; <model>; Android <n>; API <level>)` on Android (`userAgent` in `Inaba.kt`). The
  server alone turns it into what the lists show (`internal/server/device.go`, Apple's model names in one table). It's named like `Inaba Yoke on iPhone, Dec 1, 2026` (`Session.device`), so
  it can be found and signed out there. If the server stops knowing it (`unauthenticated`), the app signs out. On iOS, signing out by itself (that, or a token
  left from before the app was installed again) is said on the sign-in with when, kept on the device until the next
  sign-in; and started before the first unlock since a restart (a push, or prewarming), the app reads its sign-in only once
  unlocked, at the unlock or, if it was suspended then, when it next becomes active. Such a process can read its defaults empty
  for its whole life, so it never clears the Keychain as a first launch (told by the defaults and a `launched` file in
  Application Support together), takes the server from the Keychain when the defaults have none, and hands the watch
  no sign-out.
- **Signing in**: always on the server's own sign-in page, the native app way (RFC 8252, with PKCE),
  so it offers whatever the server does (password and two-step, passkey, single sign-on) and the app
  draws no sign-in form of its own. Open `/ui/?app=<base64url SHA-256 of a verifier>` in the system's
  sign-in browser (ASWebAuthenticationSession on iOS, Custom Tabs on Android). Once signed in, the page
  asks before handing over (any app could open it), and `CreateAppCode` sends it back to
  `me.alex4386.inaba://auth-callback?code=` (good once, for two minutes). The code and the verifier go
  to `ExchangeAppCode` for a token. A caught code is worthless without the verifier.
- **Server address**: whatever is typed or pasted. No scheme means `https://`, and anything from
  `/ui` on is cut, so a whole page address works. Plain http only on the local network.
- **Layout**: hosts, then a host's threads, then a thread. A stack on a phone, and in an iPad window too
  narrow for a sidebar (`RootView.stacked`: Split View, Slide Over), which gets the iPhone's tabs whole. Otherwise, on
  iPad and the Mac, one `TabView` in `.sidebarAdaptable` style (`RootView.wideTabs`), not a split view: the hosts are a
  menu at the sidebar's head (`HostPicker` in `Hosts/HostsList.swift`), then the Recent, Projects (the
  host's whole `ThreadsList`: terminals, sorting, settings, archived projects) and Search tabs, then each
  project of the picked host as a `TabSection` of its threads, every thread a tab (its `+` and All Threads
  as section actions; threads of no project under Other Threads). A thread picked in any list is its tab
  picked (`threadID` is the selection); one the sidebar does not list (archived, still being read) is
  pushed over the tab it was picked in, as UIKit refuses to select a hidden tab; the open thread stays in the
  sidebar once archived, until another is picked. The tabs not in front are kept alive, so only the screen in
  front puts up the rename and end dialogs (`dialogs`/`inFront`), and while `ThreadsList` is not in front
  `RootView` gives the menu bar New Thread, Search and the Host menu, which bring the Projects tab up and
  hand it the command (`HostCommand`). Only Recent and Search are in the tab bar the sidebar folds into
  (Projects and the project sections are `defaultVisibility(.hidden, for: .tabBar)`); threads can be dragged
  there, and the arrangement is kept in `sidebarTabs`. Android keeps three columns on wide screens. Each platform dresses it its own way
  (Apple's HIG, Material 3).
- **A thread's own window** (iPad, Mac): Open in New Window in a thread's menu (`ThreadMenu`, so its rows,
  its sidebar tab, its More menu and the Mac's Thread menu) opens `WindowGroup(id: "thread", for: ThreadLink)`
  (`App/ThreadWindow.swift`): the whole thread, no sidebar, titled with it. Unlike a panel's window
  (`PaneWindow`, which only watches) it drives: it has its own presence client id (`@SceneStorage("client")`),
  its own `HostWorkspace` and heartbeat, as each main window has, so two windows on two threads each drive,
  and the same thread in two windows has one driver and one watcher, as two web tabs. ⌥⌘O opens the thread in
  front so. Its title is set on the `UIWindowScene` (SwiftUI does not make the navigation title the scene's);
  it re-reads its host every few seconds and closes once the host is not the account's; links opened in the
  app skip it (`handlesExternalEvents(preferring: [], allowing: [])`) for the main window.
- **Recent**: every online host's threads in one list, as the watch's first page, in place of a host's
  threads. The grouping and order are `RecentThreads` in InabaKit's `Workspace.swift`, used by the watch
  and the iPhone, and its Kotlin twin in Android's `thread/ThreadMeta.kt`, tested in both
  (`WorkspaceTests`, `WorkspaceTest`). On iPhone, Projects and Recent are the two tabs of a `TabView` at the
  foot (`App/RootView.swift`): Projects holds the hosts' split view, Recent a two-column one of its own, and
  each keeps its own host and thread (`parked`), swapped into the window's one as the tab changes; a
  notification or link opens in the tab shown, a host or project link in Projects. On iPad and the Mac it
  is the sidebar's first tab (see Layout). The list is `Threads/RecentList.swift`; its rows use each host's `HostWorkspace`,
  which `RootView` makes once a window and shares with the open thread. On Android it is the first screen's
  bottom bar, Projects and Recent (`ui/RecentScreen.kt` HomeBar). Which one was last picked is kept on the
  device (`recentThreads`).
- **Threads and Terminals**: a host's screen switches between Projects and Terminals (the host's own
  terminals, with a running count), each with its own empty state and add button, the last picked kept
  on the device (`hostTerminalsShown`); no switch while the host's terminal module is off. iOS: a segmented
  `Picker` in `Threads/ThreadsList.swift`, at the top on iPhone, at the list's foot elsewhere (not a tab bar:
  the app's own is at the foot on iPhone). The thread and terminal screens pushed over it on iPhone hide the
  tab bar, as Messages has none under a chat; only at a compact width, as a large iPhone on its side shows
  the columns side by side. A thread picked there pushes the detail itself (`front`), as the split view does
  not see a selection through the tab bar, and going back clears `threadID` (`onChange(of: front)`). Android: `ui/WorkspaceScreen.kt` KindBar, a
  ShortNavigationBar, which the host's screen has in place of the first screen's.
- **Notifications**: when the server forwards them (`push.relay.enable`), through the push relay the
  build names (`YokePushRelay` in Info.plist, `internal/pushrelay`). The relay sees a sealed handle
  and a sealed notification only; the notification extension opens it on the device.
  - The device's key: on an iPhone or iPad, a P-256 key made in its Secure Enclave (`PushKey.enclaveOrMake`),
    registered in place of the X25519 key, which a server from before it refuses (yoke then registers the X25519 one);
    elsewhere (the Mac, the simulator, the watch, Android) X25519. `internal/pushseal` seals to either by its length,
    version 1 or 2. The enclave's key never leaves it: the Keychain holds its handle (`dataRepresentation`), which works
    on that device alone; a restored backup brings the handle without the key, so yoke makes a new one and the server
    forgets the device before it (by the device id it kept). The X25519 key stays, to open what was sealed to it.
- **Live Activities** (iPhone and iPad):
  - A turn sent from yoke starts one, with the thread's title and host set on the device.
  - Its push token is registered at the relay like the device's, then given to the server (`StartLiveActivity`).
  - The server pushes the turn's state (its phase, background agents' counts, what the agent is doing, and the
    thread's title and host's name as they are now, so a rename shows), sealed to the device's key: the relay and
    Apple see none of it.
  - The widget (`InabaYokeActivity`) opens it with CryptoKit and the Secure Enclave's key. The process that draws an
    activity is refused the Keychain (errSecNotAvailable), so the app keeps a copy of the key's handle in the App
    Group's folder (`PushKey.forActivity`); a state sealed to the X25519 key cannot be opened there and shows "-:--". It
    shows the activity's own title and host for an
    older server's state. A long title is cut at its end on one line; in the app, the open thread's scrolls
    (`MarqueeText`: its navigation bar, and its row in a list beside it), unless Reduce Motion is on; other rows cut
    theirs on one line.
  - The server keeps them in memory. yoke gives every running one again when it registers for
    notifications (each time it comes to the front), and when a list read succeeds after one failed.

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

On iPad and the Mac a thread's Browser, Files, Changes or Git panel opens in a window of its own
(Open in New Window in the panel's toolbar, `PaneWindow.swift`, a `WindowGroup(for: PaneLink.self)`).
That window watches: it takes no seat and changes nothing, as the web's tab window
(`/hosts/:host/threads/:thread/tabs/:tab`) does. The thread's menu says which tabs the web's driver
has in a window of their own, read from the thread's layout through libinaba (`PoppedOut`).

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
A tap on a notification opens the thread from its `url`.

It gets its own notifications too, so they arrive with the iPhone off or away (`InabaYokeWatch/Push.swift`):

- Once signed in, and only when the server forwards notifications, it asks for permission and registers
  for remote notifications.
- Handles expire after 30 days. Each launch registers again, and so does a background refresh it
  schedules about weekly (`WatchPusher.renew`), with the last APNs token.
- Notifications turned off in the watch's settings delete its device on the server at the next launch.
  Removing it in the iPhone's Devices lasts until the watch app next opens, as for the iPhone's own row.
- It has its own X25519 key (`PushKey`, in its own Keychain), and registers its APNs token at the relay
  with `"app": "watch"`, so the relay sends to the watch app's topic (`….yoke.watch`).
  The handle remembers the app; a watch handle takes no Live Activity.
- It gives the server the handle and its key with `RegisterDevice`, as one more device of the account.
- The server sends to the iPhone and the watch both; the system shows each notification once, where the
  person is. Nothing of ours dedupes.
- Its notification extension (`InabaYokeWatchNotifications`, `….yoke.watch.notifications`) opens what
  arrives with CryptoKit (`Sealed.open` in `InabaActivity`), as the Live Activity's widget does.
- Signing out removes the key, stops remote notifications, and deletes the device while the token works.
- No Reply action and no Live Activity on the watch.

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
     `me.alex4386.inaba.yoke.activity`, `me.alex4386.inaba.yoke.watch` and
     `me.alex4386.inaba.yoke.watch.notifications` registered, and an App Store Connect record for the app.
     The watch app has Push Notifications and the app group too; its extension has the app group.
   - an **Apple Distribution** certificate, exported as a .p12, in `IOS_CERT_P12` (base64) and
     `IOS_CERT_PASSWORD`
   - **App Store** provisioning profiles, base64, each in its secret. They expire after a year.
     - The app: `IOS_PROFILE`
     - Its notification extension: `IOS_NOTIFICATIONS_PROFILE`
     - Its Live Activity: `IOS_ACTIVITY_PROFILE`
     - The watch app: `IOS_WATCH_PROFILE`
     - The watch app's notification extension: `IOS_WATCH_NOTIFICATIONS_PROFILE`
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

In `apps/android` (see its README and `conventions.android.md`): Kotlin compiled from `proto/inaba` at
build time, Connect-Kotlin for the calls, the token sealed by the Android Keystore, Custom Tabs for
sign-in, and FCM through the push relay (play) or its own connection (fdroid) for notifications. A
thread opens natively, drawing the log the host folds (`internal/threadlog`) and streams over `SubscribeLog`.
