# yoke

The web UI is fine on a phone. Fine. yoke is the app for when "fine" stops being enough: inaba on your iPhone and iPad, and later on Android too.

| Platform | Where it lives | State |
| --- | --- | --- |
| iPhone, iPad | [`apps/apple/InabaYoke`](../apps/apple/README.md), next to the Mac app | signs in, shows hosts and threads |
| Android | `apps/android` | not yet. Someday |

Swift doesn't run on Android (yet, don't @ me), so the apps can't share code. What they share is this page: the rules every yoke follows, so they behave the same and nobody has to reverse-engineer the other one.

## The rules

The server is the boss. A yoke keeps nothing on it that the web UI wouldn't.

- **API**: everything comes from `proto/inaba`. Each platform generates its code with `make gen` (Swift lands in `apps/apple/InabaKit`). Calls are Connect in the binary format, same as the web UI: the server's own services at its address, a host's at `/hosts/{host_id}`.
- **Credential**: one API token per device, sent as `Authorization: Bearer <secret>`, kept in the platform's safe (iOS: the Keychain). Never the password. Ever. It's named like `yoke on iPhone, Dec 1, 2026`, so you can find it under API tokens in the web UI and kill it there. If the server stops knowing it (`unauthenticated`), the app signs out.
- **Signing in**, depending on what the server's `GetConfig` says it has:
  - **Name and password**: `Login`, then `CreateToken`, then `Logout`, so the password's session doesn't hang around once the token exists. `failed_precondition` means "this account has 2FA, ask for the code" (`totp_code`).
  - **Single sign-on**, when `oidc_enabled`: the native app way (RFC 8252, with PKCE). Open `/auth/oidc/login?app=<base64url SHA-256 of a verifier>` in the system's sign-in browser (ASWebAuthenticationSession on iOS, Custom Tabs on Android). It comes back to `me.alex4386.inaba://oidc-callback` with `?code=` (good once, for two minutes) or `?error=`. Hand the code and the verifier to `ExchangeAppCode`, get a token back. Someone who catches the code on its way gets nothing without the verifier.
  - **An API token** made in the web UI, for passkey people.
- **Server address**: whatever they type or paste. No scheme means `https://`, and anything from `/ui` on gets cut, so pasting a whole page address works. Plain http only flies on the local network.
- **Layout**: hosts, then a host's threads, then a thread. Three columns when the screen is wide (iPad, tablets, foldables), a stack when it isn't. Each platform dresses it up its own way (Apple's HIG, Material 3), so nobody gets an iOS app wearing an Android costume.

## iOS

Open `apps/apple/Inaba.xcodeproj`, pick the InabaYoke scheme, set your team, run. More in [apps/apple](../apps/apple/README.md).

The code is split by feature (`App`, `SignIn`, `Hosts`, `Threads`, `Account`), the same way an Android app splits its packages, so the two can mirror each other.

## Shipping it to the App Store

Yes, it's going on the App Store, so `InabaYoke` is kept ready for review.

Already in the app:

- A privacy manifest that says, truthfully, nothing is tracked or collected (and that it uses UserDefaults, for the last server and its token id)
- "No fancy crypto" for export compliance: HTTPS and the system's own crypto, that's it
- The [privacy policy](./YOKE-PRIVACY.md) and support links, under Account and below the sign-in
- English, Korean, Japanese and Chinese (both scripts)
- Dynamic Type, VoiceOver, and the iPad things: ⌘R, ⌘, windows, every orientation

What's left, mostly not code:

1. **The conversation.** Right now a thread is just its title. Apple rejects placeholders (guidelines 2.1 and 4.2), and honestly so would I. Reading a thread and answering it has to work first.
2. **Signing and TestFlight.** Every `v*` tag uploads yoke to TestFlight by itself (the `testflight` job in [release.yml](../.github/workflows/release.yml)). `v1.2.3-rc.1` becomes 1.2.3, and the build number is the run number, so it always goes up. Sending it to the App Store is still you, by hand, from a TestFlight build. It wants, once:
   - `me.alex4386.inaba.yoke` registered, and an App Store Connect record for it
   - an **Apple Distribution** certificate, exported as a .p12, in `IOS_CERT_P12` (base64) and `IOS_CERT_PASSWORD`
   - an **App Store** provisioning profile for that bundle id, in `IOS_PROFILE` (base64). It dies after a year, so swap it when Apple emails you
   - the notarization API key (`NOTARY_*`) does the upload, and the Developer role is enough for that

   No certificate, no upload, so forks don't try.
3. **A demo server for the reviewer.** They are not going to install inaba for you. Public HTTPS, up for the whole review, a password account without 2FA, a host that stays online, and a few threads to look at.
4. **App Store Connect stuff.** Privacy policy URL (that doc on GitHub), support URL (the issues), screenshots for iPhone 6.9" and iPad 13" taken signed in to the demo server, and a Store name. "yoke" alone is surely taken, so something like "yoke for inaba". The home screen can still say yoke.
5. **App Privacy: "Data Not Collected".** See below for why that's not a lie.
6. **Review notes**, something like:

   > yoke is a client for inaba, a self-hosted server that runs coding agents on the user's own computers (think Home Assistant or Nextcloud apps). Accounts belong to that server; the app creates none. A server's admin may set up single sign-on with their own identity provider, and that's what "Sign In with …" opens. It's not a social login the app offers.  
   > Demo: server `https://…`, username `…`, password `…`. Pick the host, then a thread.

### "Data Not Collected"? Really?

Really. Your data does leave the phone, sure. But it goes to the server *you* typed in, which you or your company runs on your own machines. Apple only calls it "collected" when it leaves so that the developer (or their partners) can get at it, and I'm not in that path. I can't see your server. I don't want to see your server.

That stops being true the day I run an inaba server that people sign in to: a hosted one, or anything yoke talks to by default, crash reporting and analytics included. Then the labels have to say what that server keeps (at least name and email from single sign-on, user ID, and user content like prompts, code and files), and the privacy manifest has to list the same. The demo server for review doesn't count. All it has is the reviewer's demo account.

## Android

Not yet. When it happens, it follows the rules above: Kotlin generated from `proto/inaba` with its own `buf.gen` template, Connect-Kotlin for the calls, the token in the Android Keystore, and Custom Tabs for single sign-on.
