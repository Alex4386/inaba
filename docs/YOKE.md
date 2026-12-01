# yoke

inaba on phones and tablets, in place of the web UI: one product, an app per platform.

- iPhone and iPad: `apps/apple/InabaYoke`, a target of `apps/apple/Inaba.xcodeproj` beside the macOS app,
  on the shared `apps/apple/InabaKit`.
- Android phones and tablets: `apps/android`, not yet.

This file is what every platform does alike.

## What every platform does alike

The server is the one source of truth. A platform implements this contract and keeps nothing of its own
on the server.

- **API**: `proto/inaba` is the source for every message and service. Each platform generates its code
  from it with `make gen` (Swift: `buf.gen.swift.yaml` into `apps/apple/InabaKit`). Calls are Connect over
  HTTP, in the binary format: the server's own services at its address, and a host's at
  `/hosts/{host_id}` on it, as the web UI does.
- **Credential**: an API token per device, sent as `Authorization: Bearer <secret>`, kept in the
  platform's secure store (iOS: the Keychain). Never the password. It is named `yoke on <device name>`,
  so it is told apart, and revoked, under API tokens in the web UI. A token the server no longer knows
  (`unauthenticated`) signs the app out.
- **Signing in**, by what the server's `GetConfig` offers:
  - Name and password: `AuthService.Login`, then `CreateToken`, then `Logout` (the password's session
    ends once the token is made). `failed_precondition` means the account asks for its two-step code
    (`totp_code`).
  - Single sign-on, when `oidc_enabled`: RFC 8252 with PKCE. Open
    `/auth/oidc/login?app=<base64url SHA-256 of a verifier>` in the system's sign-in browser (iOS:
    ASWebAuthenticationSession; Android: Custom Tabs). It comes back to `inaba-yoke://signed-in` with
    `?code=` (good once, for two minutes) or `?error=`; `AuthService.ExchangeAppCode` with the code and
    the verifier answers the token.
  - An API token made in the web UI: for an account that signs in by passkey.
- **Server address**: as typed, with `https://` when no scheme is given and no trailing `/ui`. Plain
  http is for the local network only.
- **Layout**: hosts, a host's threads, a thread. Three columns where the screen is wide (iPad, Android
  tablets and foldables), a stack where it is not. Each platform follows its own guidelines (Apple's
  HIG, Material 3) for how that looks.

## iOS

See `apps/apple/README.md`: open `apps/apple/Inaba.xcodeproj`, pick the InabaYoke scheme and your team, and run.
`InabaYoke` is laid out by feature, as an Android app would be by package: `App` (the app, its session and
Keychain), `SignIn`, `Hosts`, `Threads`, `Account`.

## App Store

yoke ships on the App Store; `apps/apple/InabaYoke` is kept ready for it.

In the app already: a privacy manifest (`PrivacyInfo.xcprivacy`: no tracking, nothing collected, UserDefaults
for CA92.1), `ITSAppUsesNonExemptEncryption` false (HTTPS and the system's crypto only), the privacy
policy (`docs/YOKE-PRIVACY.md`) and support links under Account and on the sign-in, English, Korean,
Japanese and Chinese (both scripts), Dynamic Type, VoiceOver, and the iPad's keyboard (⌘R, ⌘,),
windows and every orientation.

Before submitting, outside the code:

1. **The conversation.** The thread screen must read and answer a thread: a placeholder is rejected as
   incomplete (guideline 2.1, 4.2).
2. **Signing**: the team on the InabaYoke target, the bundle id `me.alex4386.inaba.yoke` registered, and
   its App Store Connect record. Each upload needs a higher build number (CURRENT_PROJECT_VERSION).
3. **A demo server for review**: public HTTPS, up for the whole review, with a password account (no
   two-step code) that has a host always online and a few threads.
4. **App Store Connect**: privacy policy URL (`docs/YOKE-PRIVACY.md` on GitHub), support URL (the
   issues), App Privacy "Data Not Collected" (see below), screenshots for iPhone 6.9" and iPad 13" taken signed in to
   the demo server, a Store name (such as "yoke for inaba"; the home screen says yoke).
   **Why "Data Not Collected" holds, and when it stops holding.** Apple counts data as collected when it
   leaves the device so that the developer (or a partner) can reach it beyond answering the request.
   yoke's data does leave the device, but only for the server the user enters, which the user or their
   organization runs on their own machines; the developer has no server in the path and cannot reach it.
   That stops being true the day the developer runs an inaba server people sign in to (a hosted one, or
   anything yoke sends to by default, crash reporting or analytics included): then the labels must list
   what that server keeps, at least Name and Email Address (from single sign-on), User ID, and User
   Content (prompts, code, files), and the privacy manifest's NSPrivacyCollectedDataTypes with them. The
   demo server for review does not count: it holds only the reviewer's demo account.
5. **Review notes**, along these lines:

   > yoke is a client for inaba, a self-hosted server that runs coding agents on the user's own
   > computers (as Home Assistant or Nextcloud apps are for theirs). Accounts belong to that server; the
   > app creates none. A server's administrator may set up single sign-on with their own identity
   > provider, which is what "Sign In with …" opens; it is not a social login the app offers.
   > Demo: server `https://…`, username `…`, password `…`. Pick the host, then a thread.

## Android (`apps/android`)

Not yet. It follows the contract above: Kotlin generated from `proto/inaba` by a `buf.gen` template of
its own, Connect-Kotlin for the calls, the token in the Android Keystore, and Custom Tabs for single
sign-on.
