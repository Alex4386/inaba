# yoke

inaba on phones and tablets, in place of the web UI: one product, an app per platform.

```
apps/inaba-yoke/
  README.md   what every platform does alike (this file)
  ios/        iPhone and iPad: Xcode project, SwiftUI, on ../../InabaKit
  android/    phones and tablets: not yet
```

## What every platform does alike

The server is the one source of truth. A platform implements this contract and keeps nothing of its own
on the server.

- **API**: `proto/inaba` is the source for every message and service. Each platform generates its code
  from it with `make gen` (Swift: `buf.gen.swift.yaml` into `apps/InabaKit`). Calls are Connect over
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

## iOS (`ios/`)

Open `ios/InabaYoke.xcodeproj` in Xcode, pick your team under Signing & Capabilities, and run.

- `ios/InabaYoke` is a synchronized folder: a file added there is in the app with no project edit. It is
  laid out by feature, as an Android app would be by package: `App` (the app, its session and Keychain),
  `SignIn`, `Hosts`, `Threads`, `Account`.
- What it shares with the macOS app comes from `apps/InabaKit`: `InabaProto` (every message),
  `InabaClient` (the Connect clients, `Inaba` for a signed-in server and its hosts, `SingleSignOn`) and
  `InabaUI` (views both apps draw).
- `make yoke` checks that it builds, for the Simulator; `make kit-test` runs InabaKit's tests.

## Android (`android/`)

Not yet. It follows the contract above: Kotlin generated from `proto/inaba` by a `buf.gen` template of
its own, Connect-Kotlin for the calls, the token in the Android Keystore, and Custom Tabs for single
sign-on.
