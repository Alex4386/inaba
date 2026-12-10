# Architecture

The parts, in one screen, as they were when this was written. **It may be out of date: the code
is the truth.** If you find it wrong, or your change makes it wrong, fix it here.

- `inaba` (`cmd/inaba`) is the **host**: it runs on a machine you code on, starts agents (ACP
  over stdio, `internal/provider/acp`) and terminals, and keeps threads in SQLite.
  `internal/host` is the core; `internal/hostrun` starts it; `libinaba` (`cmd/libinaba`) is the
  same host as a C library for the Mac app (`apps/apple/InabaClient`, Swift). Built with `-tags yoke`
  it is only the business routines yoke shares with the host (`libinaba.yoke.h`, no host), for yoke
  and its notification extension (`make libinaba-yoke`). yoke's own build adds `-tags webrtc`: its
  direct connections to hosts (`internal/peerlink`, a loopback proxy that takes WebRTC to the host
  when it can and the server's relay otherwise), which the extension's build leaves out. The rules
  every side applies alike, which that subset exports, are in `internal/rules`, free of the network,
  the store and the host. `internal/datachan` is a data channel as a `net.Conn`, for both ends.
  A thread's conversation as the clients show it is folded from its events once, on the host
  (`internal/threadlog`), and streamed to them as what changed by `ThreadService.SubscribeLog`.
- `inaba-server` (`cmd/inaba-server`, `internal/server`, `internal/store`) is the **server**:
  accounts, hosts, notifications, and the web UI. Hosts dial out to it over a tunnel
  (`internal/tunnel`); the server relays API calls to them as `/v1/hosts/{id}/...`, and, with no
  account, automations' webhooks (`/hooks/{id}/…`) and the callbacks of MCP servers' sign-ins
  (`/oauth/mcp/{id}/callback`), which the host checks itself.
- **The desktop** (`internal/desktop`, the module in `internal/modules/desktop`) is the machine's own screen: macOS
  through the app the host is linked into, Windows through GDI, Linux over the X protocol (an X11 session, or the
  host's own headless one: with the Headless setting on a Linux host it runs Xvfb and a desktop session in it,
  `headless_linux.go`, and points DISPLAY at it for what it starts after). Wayland sessions are not seen or driven.
- **Modules** (`internal/modules/*`, interface in `pkg/module`) are a host's optional parts:
  browser, devices, desktop, files, terminal, automation, mcp, …; each has its web side in
  `web/src/modules/*`. Each runs in an fx app of its own (`internal/modules/modules.go`), so one
  module reaches another only through an interface in `pkg/module` the manager supplies, such as
  `module.Browser` (the browser module's `Contribution.OpenPage`). Agents get a module's tools as
  MCP servers on loopback (`internal/threadmcp`): `agent-tools` is the `inaba` server (threads,
  notifications); the mcp module adds `inaba-mcp` (list, add, sign in to the host's MCP servers)
  while its "Allow Agents to Set Up MCP Servers" setting is on, and acts only for a thread whose
  latest message came from someone holding host-settings (`Threads.AskerMay`). Its sign-in opens in
  the thread's browser. A sign-in comes back to `/oauth/mcp/{host_id}/callback` on the server the
  host signed in to (`module.Server`), which passes it to the host and finishes from any browser.
  A server with Use Local Sign-In (`local_sign_in`) and no client id comes back to the host's own
  loopback instead (`/oauth/mcp/callback` on the mcp module's proxy listener), for servers such as
  Atlassian's that allow only localhost redirects to a client that registers itself; a browser not
  on the host cannot load it, and the person pastes the address it ended at
  (`CompleteMcpServerSignIn`). A session takes up MCP servers when it opens;
  `Threads.ReloadTools` starts it again on its conversation after the running turn.
- **The API** is protobuf in `proto/inaba/v1`, served with connect-rpc. Everything generated
  (`gen/`, `web/src/gen`, `apps/apple/InabaKit/Sources/*/Generated`, OpenAPI) comes from `make gen`.
- **The Apple apps** are one Xcode project, `apps/apple/Inaba.xcodeproj`: the Mac app,
  Inaba.app (`InabaClient`), Inaba Yoke (yoke) for iPhone, iPad and Mac (`InabaYoke`, with its notification extension and its Apple Watch app, `InabaYokeWatch`), and
  what they share (`InabaKit`). yoke's notifications go through a push relay
  (`internal/pushrelay`), sealed to each device (`internal/pushseal`, opened on the device through libinaba's yoke subset).
- **The Android app** is `apps/android` (Kotlin, Compose), built in two flavors:
  - `fdroid` gets notifications over its own connection to the server, `WatchNotifications` (`internal/server/watchnotify.go`), kept by a foreground service.
  - `play` can also get them through FCM and the push relay, sealed to the device's key.
  - Its business routines are libinaba's yoke subset over JNI (`cmd/libinaba/jni.go`), built by Gradle with Go and the NDK as `libinaba.so` for each ABI.
  - It is built with `-tags yoke,webrtc`, as yoke's is, so its calls to a host go to `internal/peerlink`'s loopback proxy (`Inaba.kt`, `Libinaba.peerBase`): straight to the host when it can, the server's relay otherwise. Without libinaba (unit tests) they go to the server. The proxy trusts for the server what the app does, handed over at launch (`Inaba.trustAsTheDevice`, `Libinaba.peerRoots`): Go reads Android's own roots but not those the person installed nor those the app brings.
  - Its terminals are native: ConnectBot's termlib (`org.connectbot:termlib`, a Compose component over libvterm through JNI), a dependency from Maven Central.
    - `thread/TerminalSession.kt` holds the emulator and the stream to the host; `ui/TerminalPane.kt` draws it and has the row of keys.
    - A screen's ViewModel keeps its sessions (`TerminalSessions`), so a terminal outlives a rotation and a visit to another screen.
- **Live Activities** (yoke, iPhone and iPad; Live Updates on Android), `internal/server/liveactivity.go`:
  - yoke starts one when someone sends a turn from it, and gives the server its push token.
  - The server keeps them in memory only; yoke gives them again after a restart.
  - The host tells the server each thread's phase, its background agents' counts (running, in all), and what
    the agent is doing (its tool call in progress while working, what it waits on first while waiting), as
    `thread.state` alerts the server asks for, whenever any of them changes.
  - The server pushes only those, sealed to the device, through the same relay. What the agent is doing goes
    on one line, cut to 120 bytes, and when it alone changes, at most every 10 seconds (the latest): the relay
    takes 60 pushes a minute a device, its notifications' with them.
  - It keeps each thread's last phase for a minute, so an activity that arrives after its turn ended is ended at once.
  - The Android app's Live Update (a promoted ongoing notification, `notify/LiveUpdates.kt`) follows a turn the same way:
    in FCM mode by the device's own registration (the relay sends it as a data message with `"a"` the event, the host and
    thread sealed inside), in direct
    mode with no device, the state sent plain on the account's `WatchNotifications` calls as `Notification.live`.
- **The web UI** (`web/`) is React + TypeScript (Vite, Tailwind, shadcn components in
  `web/src/components/ui`). It is embedded in the binaries (`internal/webui`).
