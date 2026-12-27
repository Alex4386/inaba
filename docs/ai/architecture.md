# Architecture

The parts, in one screen, as they were when this was written. **It may be out of date: the code
is the truth.** If you find it wrong, or your change makes it wrong, fix it here.

- `inaba` (`cmd/inaba`) is the **host**: it runs on a machine you code on, starts agents (ACP
  over stdio, `internal/provider/acp`) and terminals, and keeps threads in SQLite.
  When a provider listing has no cached options for an enabled ACP agent, the host reads its initial
  options in a scratch session. A thread's own session can later report newer options.
  `internal/host` is the core; `internal/hostrun` starts it; on Windows, `internal/tray` is its
  notification-area icon (fyne.io/systray) when ezmode's task runs it; `libinaba` (`cmd/libinaba`) is the
  same host as a C library for the Mac app (`apps/apple/InabaClient`, Swift). Built with `-tags yoke`
  it is only the business routines yoke shares with the host (`libinaba.yoke.h`, no host), for yoke
  and its notification extension (`make libinaba-yoke`). yoke's own build adds `-tags webrtc`: its
  direct connections to hosts (`internal/peerlink`, a loopback proxy that takes WebRTC to the host
  when it can and the server's relay otherwise), which the extension's build leaves out. The rules
  every side applies alike, which that subset exports, are in `internal/rules`, free of the network,
  the store and the host. `internal/datachan` is a data channel as a `net.Conn`, for both ends.
  A thread's conversation as the clients show it is folded from its events once, on the host
  (`internal/threadlog`), and streamed to them as what changed by `ThreadService.SubscribeLog`.
  ACP is spoken in v2 to an agent that has it (Claude's adapter does) and in v1 to the rest: the provider sends v2's
  `initialize` itself, and an agent that answers in v1, refuses v2 (a version or request-shape error), cannot read
  it, exits or says nothing for two minutes is started again in v1, and kept in v1 for the host run once that works;
  any other error fails that start (`acp.go`'s `connect`). The v2 side is `v2.go` and its hand-written types `v2types.go` (acp-go-sdk is v1 only);
  updates with v1's shape still go through v1's `onUpdate`. A v2 agent's fork points before each message
  (`cursor_update`) are logged as `SessionCursor` events, once `session/prompt`'s answer names the same message;
  Rewind and ForkThread set `Thread.fork_from` from them (ForkThread opens the forked session at once, Rewind at
  the next turn), and the host's `openSession` passes it as `provider.Config.ForkSessionID/ForkCursorID`, which `start2` sends as
  `session/fork` (`provider.Forker` says whether it took; `Event.forked` marks it in the log). In v2 a turn ends at the session's `idle`, not when
  `session/prompt` answers; a turn the agent starts itself is emitted by the session as TurnStarted/TurnEnded, which
  the host runs the queue after (`agentEmit`) and the thread log shows as the agent's own (a TurnStarted with no
  message before it). `agentEmit` keeps it in order with the host's turn: one started before the host's TurnEnded
  is out starts right after it, and one open as a message goes in is ended there. A permission answered with no
  turn open (a background subagent's) leaves the thread idle. Subagents are child sessions, shown as `think` tool calls by the child's session id.
  The agent's background work (Claude Code's background commands and subagents: in v1 `internal/provider/acp/background.go`,
  in v2 the `background` list of each state; and its workflows' agents, `workflow.go`) is listed one by one on the host
  too, as `Thread.background_tasks` (`internal/host/background.go`), with how each stops: Interrupt with `background`
  ends it all by ending the agent's process, and `StopBackground` stops one through the agent itself in v2
  (`provider.TaskStopper`: `session/cancel` of a child, `terminal/cancel`, `tool_call/cancel`), or in v1 by asking the
  agent to (a `UserMessage.stop_task` turn).
  Auto-resume after a usage limit (`internal/host/autoresume.go`): a turn that ends in the agent's usage limit (in ACP
  v1 the error's JSON, `data.errorKind` `rate_limit`, a `rejected` `data.rateLimit.resetsAt`; else Claude Code's text
  "· resets 3:30pm (Asia/Seoul)" in v1's message or v2's error) sets `Thread.resume_at` to the reset plus a minute,
  where the setting resolves on (rows of `host_settings`: `auto_resume`, `auto_resume:p:<project>`,
  `auto_resume:t:<thread>`; `GetAutoResume`/`SetAutoResume`), and pauses the queue. A timer then queues "continue"
  at its head and lets the queue go, as its sender would have (`resumeAfterLimit`); a thread not idle then is tried
  again a minute later. Any message, turn start, interrupt, rewind, `CancelResume`, the setting turned off or the
  thread deleted clears it; one due in an archived thread, or where the setting no longer holds, is dropped, and
  auto-archiving leaves a thread with one. It is kept in the thread's meta, and `ResumeTurns` arms it again after a restart.
  Auto-continue (`internal/host/autocontinue.go`) is built the same way: a turn that ends well with the agent's prompt
  suggestions (in either order) sets `Thread.continue_at`/`continue_text` to the first suggestion after the wait, where
  the setting resolves on (`auto_continue[:p:<project>|:t:<thread>]` rows, value `<0|1>:<minutes>`, the wait from the
  narrowest level that sets one, else 10 minutes; `GetAutoContinue`/`SetAutoContinue`). Nothing is planned with a
  message queued or a resume planned. The timer queues the text at the head (`continueAfterWait`), or drops the plan if
  the thread is no longer idle; `SendContinueNow` fires it at once, `CancelContinue` drops it, and the same events as
  auto-resume clear it. Both plans ride on `thread.state` alerts (`Alert.planned`/`until`), and the server then pushes a
  Live Activity a countdown (`TurnState.planned`/`until`) in place of its end.
  Background agents (a workflow's agents, a subagent) are read on request, never from `_meta`: one Go interface,
  `provider.AgentReader` (`AgentGroups`, `AgentSteps`) on an open Session, and `provider.AgentRecords` on a Provider
  for a closed one, behind the host's `ListAgentGroups`/`WatchAgentGroups` and `GetWorkflowAgent`/`WatchWorkflowAgent`
  (`internal/host/files.go`, which matches each group to a row of the thread's by its call, or for a subagent by its
  agent's id, and drops the rest). Sources: (A) in ACP v2 a child session's words and tool calls are kept as its steps
  (`acp/child2.go`, in `v2.children`); its tool calls also show in the parent thread, as v1's did (its words do not),
  with its row, task and report, and what it asks (permissions, forms) is asked of the thread as before. (B) Claude Code's files (`internal/workflow/claude.go`):
  the session's transcript, found by its id under the config folder (`CLAUDE_CONFIG_DIR` of host, then provider,
  then thread env, last wins, case-insensitive on Windows; else `~/.claude`; listed, not globbed), is read for the
  session's whole life from its start (`workflow.Index`, `acp/background.go`): each tool result's launch (a
  workflow's `runId`, a command's `backgroundTaskId`, an async subagent's `agentId`) and each task-notification (a `queue-operation`'s, or a `queued_command` attachment's, as
  a task the app stopped is recorded). The
  session takes up only launches of its own calls: a task id to stop by, a workflow to watch (`ToolCall.agents`,
  pushed as before), in v1 a task to wait on. A workflow's folder is `<session>/subagents/workflows/<runId>`; a call that resumes a run (`resumeFromRunId`)
  gets the same `runId` and writes on in that folder, so each earlier call has only the agents started before the next
  call's launch, its unfinished ones stopped, and its watch ends (`Index.Resumed`, `AgentsUntil`). A
  subagent's `<session>/subagents/agent-<id>.jsonl` with its `.meta.json` (`toolUseId`, `finished`), built from ids
  checked against `^[A-Za-z0-9_-]{1,64}$` (`wf_` for a run); a group whose files are gone is dropped. A transcript
  that continues another session (a compaction or a resume, its `derived-from` entry naming that session) may be
  written by a process that keeps that session's folder: a run not in its own is looked for there, at each read
  (it shows up just after its launch), and that folder's subagents started since the transcript's first timed entry
  are its own.
  Files are opened, read and closed per poll. Known limits: after `/clear` Claude Code writes under a session id the
  adapter never says, so the index also reads the project folder's other transcripts written since the session began
  (what it finds there of another session's is dropped by the host, matching no row); an agent run through WSL or on
  another machine has its files elsewhere and shows nothing; Codex in v1 shows no subagents (inaba does not send
  `clientCapabilities.subagents`); Claude in v2 replays no child history on resume, so after a host restart its
  subagents come from (B). Not built, for later behind the same interface: OpenCode (`opencode/session/child_update`,
  its SQLite), Qwen (`qwen/status/session/agents|agent_trace`), Kilo (SQLite), Grok (`updates.jsonl`), Gemini
  (`chats/<parentSid>/<agentId>.jsonl`), Copilot (unknown).
- `inaba-server` (`cmd/inaba-server`, `internal/server`, `internal/store`) is the **server**:
  accounts, hosts, notifications, and the web UI. Hosts dial out to it over a tunnel
  (`internal/tunnel`); the server relays API calls to them as `/v1/hosts/{id}/...`, and, with no
  account, automations' webhooks (`/hooks/{id}/…`) and the callbacks of MCP servers' sign-ins
  (`/oauth/mcp/{id}/callback`), which the host checks itself. Settings administrators change while it
  runs are in its database (`store.Setting`), apart from its configuration file: so far GeoIP's, which
  names where sign-ins were used from (`internal/geoip`, `internal/server/geoip.go`; its databases in
  `geoip/` beside the server's database). What device a sign-in is on is read from its User-Agent
  there too (`internal/server/device.go`).
- **The desktop** (`internal/desktop`, the module in `internal/modules/desktop`) is the machine's own screen: macOS
  through the app the host is linked into, Windows through GDI, Linux over the X protocol (an X11 session, or the
  host's own headless one: with the Headless setting on a Linux host it runs Xvfb and a desktop session in it,
  `headless_linux.go`, and points DISPLAY at it for what it starts after). A Wayland session is seen and driven over
  the compositor's own protocols where it offers them, as the wlroots family does (Sway, Hyprland, river, labwc,
  niri): `wayland.go` and `waylandcapture.go`, over a hand-written Wayland wire client (`internal/desktop/wl`), with
  ext-image-copy-capture (the pointer sent apart) or wlr-screencopy, wlr-virtual-pointer and virtual-keyboard (a
  keymap of inaba's own, `xkb.go`); `linux.go` picks it over X11 when the session has a Wayland socket, and only
  connects to a compositor run by the host's own user. GNOME, KDE and COSMIC offer a program their screen only
  through xdg-desktop-portal, which asks the person at the machine: there, `inaba-desktop-helper serve` (Linux,
  `cmd/inaba-desktop-helper/main_linux.go`) serves it, a child of the host's run as the user, which
  `internal/modules/desktop/helper_linux.go` starts whenever `desk.Portal()` says the session needs it and no host-wide
  headless desktop stands in. It is `internal/desktop/portal` (RemoteDesktop with ScreenCast over godbus, input by the
  portal's Notify* calls, or with `DesktopSettings.gnome_direct` GNOME's own org.gnome.Mutter.RemoteDesktop and
  ScreenCast, which also make a GNOME session with no monitor a virtual one), its frames from PipeWire through
  `internal/desktophelper/pipewire` (libpipewire-0.3 loaded at run time with purego, the pointer from SPA_META_Cursor;
  the SPA PODs in `internal/desktop/spa`); only it loads a C library, so inaba stays one static binary. The wire is
  pipe.go's over a socketpair on fd 3, frames' pixels crossing in sealed memfds; the helper ends when the wire does.
  Displays are the session's outputs (`desk.Outputs`, read over Wayland, which asks no one); the portal's session
  starts only when a person opens or drives the desktop in a client (the module calls `desk.Sharer.Share`, op
  `OpShare`), never for an agent; the portal's restore token, or that the person refused, is kept in
  `desktop-portal-grant` in the host's data folder. X11, Wayland and the portal share input's order of steps and the
  keysyms (`keysym.go`, `Drive` for the portal). How to run the tests that need a real compositor:
  [testing-desktop.md](testing-desktop.md).
  The headless desktop is shared host-wide by default, or per project or per thread (`DesktopSettings.headless_sharing`):
  then each project or thread gets its own Xvfb and session, started on first use and stopped once unused for a
  while (no viewer, no turn, no X client but its session's) or when its thread is deleted
  (`internal/modules/desktop/headless.go`). Its display number stays held for it, so processes given its DISPLAY
  never find another's desktop there; the host's DISPLAY is left alone; the thread's processes get theirs through `module.Contribution.Env`, which the host adds to its agent
  sessions and CLI, and the shell module to its shells (`module.Threads.Env`). Each has its own state, control and
  captures; the desktop calls and the agent tools name the thread whose desktop they mean (`thread_id`).
  On Windows, the host's GDI desktop cannot reach secure desktops (lock screen, UAC, Ctrl+Alt+Del) nor windows run as
  administrator. Once installed (from the tray's Desktop Helper submenu, `internal/tray`, which also puts up the
  question for `RequestDesktopHelper`; `desktophelper.Query` says its state, version and the staged one's),
  `inaba-desktop-helper` (`cmd/inaba-desktop-helper`, `internal/desktophelper`, shipped beside inaba.exe and installed
  to Program Files with UAC consent) runs as a
  LocalSystem service that keeps an agent, SYSTEM in the console's session, serving `internal/desktop`'s own GDI desktop
  (which follows the input desktop) over `\\.\pipe\inaba-desktop-helper` (`internal/desktop/pipe.go`, the same
  ops as libinaba's `Remote`). The module (`internal/modules/desktop/helper*.go`) registers that Remote as the host's
  desktop while it reaches it, and the GDI one otherwise; a helper that dies soon after it is reached is tried again
  later and later, at most a minute apart.
  The pointer goes apart from the picture when a viewer asks (`DesktopCaptureStart.cursor_apart`), as VNC's cursor
  pseudo-encoding does: providers send a `DesktopCursor` (PNG image once a serial, hot spot, CSS keyword when it is a
  system cursor, position) with frames, and the Mac app through `inaba_desktop_cursor`; the module's cast keeps the
  image and sends it to each viewer once a serial (`internal/modules/desktop/cast.go`), and draws it into a picture of
  their own for viewers that did not ask, when they share a capture that sends it apart. The browser's screencast has no
  pointer: `internal/modules/browser/shape.go` looks up the CSS cursor where the mouse last went, as a keyword in
  `PageFrame.cursor`. Clients show it with `web/src/lib/cursor.ts`, `PointerShape.swift` and `DesktopRules.pointerType`.
  Nor has it sound: for a viewer that asks (`WatchPageRequest.audio`), `internal/modules/browser/audio.go` has the page
  capture its own tab (`getDisplayMedia`, preferCurrentTab, accepted by the launch flag `--auto-accept-this-tab-capture`)
  in an isolated world, again after each navigation, and hand 48 kHz 16-bit PCM over a binding only that world has, sent
  as `PageFrame.audio` (nothing while silent). Only a secure context can (https, localhost): plain http stays silent.
  On a touch screen the picture can be used as a trackpad (a per-device switch): the pointer math and how taps, drags and
  two fingers are read are `internal/rules.Trackpad`, reached through libinaba (`inaba_trackpad_*`) by iOS and Android;
  the web's copy, `web/src/lib/trackpad.ts`, is tested against the Go tests' `internal/rules/testdata/trackpad.json`.
  The same file says, in `BrowserInputResponse.editing` after a click or a key's release, whether a text field has
  focus (after Enter, a form's one-line field does not: Enter sent it), which the phones' keyboards follow, never put
  away while a hardware keyboard is attached, as the catcher is what takes its keys.
- **The browser's page list** is told, not polled: `WatchBrowser` sends a thread's browser's pages and who has it
  whenever a page opens, closes, navigates or is retitled (the module's `follow` hears Chrome's target events and rings
  a bell, `browser.go`), without starting a browser. Pages belong to a browser key, which a project's threads share, so
  `BrowserState.agent_thread` says whose agent has it. Web (`Thread.tsx`), iOS (`Conversation.followBrowser`) and
  Android (`Conversation.followBrowser`) list the pages from it, and open the browser for the driver when the thread's
  own agent takes it, or once presence makes them the driver after it did; the agent's tool titles remain the fallback for older hosts and the MCP sign-in.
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
  A thread's shell (the shell module) handed to its own thread's agent gives that thread `shell_*`
  tools (list, read, type, wait) while it is shared: `internal/termshare` holds who has it, renders
  the screen from `ptyterm`'s replay through vt10x, and adds the share to the shell's attach stream
  (`TerminalOutput.share`); a new share reloads the agent's tools. Host terminals (the terminal
  module) are never shared with agents (decisions.md).
- **Agents reaching other threads**: the `inaba` tools reach past their thread's children and project through
  inaba-server's `AgentLinkService` (`internal/server/agentreach.go`), which the host calls over HTTPS with its own
  token (`module.Server.Client`, `hostrun.asHost`). The server checks the access list (`agent_reach`, edited through
  `AgentReachService` at the host, project and thread levels), then calls the target host over its tunnel as the
  list's grantor with no permissions and `X-Inaba-Agent-From`. Asking the person is `Threads.Ask`, a permission
  request of the host's own that `Respond` answers.
- **MCP clients** (other AI agents) use inaba-server's `/mcp` (`internal/server/mcp.go`, go-sdk's Streamable HTTP,
  stateless, one `mcp.Server` per request with the tools its token's scopes allow). It takes only tokens of kind
  `mcp` (`store.KindMCP`, with `tokens.scopes`) and OAuth access tokens, which `authenticate` does not know, so they work nowhere else; it
  is outside the cross-origin check. Its tools call hosts over the tunnel as the person (`callHost`, shared with
  the reach), with permissions cut down to the scope. The folding of a thread's events into turns is shared with
  the agent tools (`internal/turns`). An administrator's switch (`AdminService.SetMcpEndpoint`) turns it on.
  Connectors sign in with OAuth (`internal/server/oauth.go`): `/.well-known/oauth-authorization-server`,
  `/oauth/register` (table `oauth_clients`), the web consent page `/ui/oauth/authorize` with
  `AuthService.GetAuthorization`/`Authorize`, and `/oauth/token`, which makes a grant (`store.KindMCPGrant`, in the
  signed-in apps) and its access tokens (`store.KindMCPAccess`, also taken by `/mcp`; `tokens.client_id`,
  `grant_id`, `prev_hash`). Codes share `appCodes` with the apps' sign-in. Not to be confused with
  `/oauth/mcp/{id}/callback`, where a host signs in to someone else's MCP server.
- **The API** is protobuf in `proto/inaba/v1`, served with connect-rpc. Everything generated
  (`gen/`, `web/src/gen`, `apps/apple/InabaKit/Sources/*/Generated`, OpenAPI) comes from `make gen`.
- **The Apple apps** are one Xcode project, `apps/apple/Inaba.xcodeproj`: the Mac app,
  Inaba.app (`InabaClient`; it can also run the inaba-server inside it, `LocalServer.swift`), Inaba Yoke (yoke) for iPhone, iPad and Mac (`InabaYoke`, with its notification extension and its Apple Watch app, `InabaYokeWatch`), and
  what they share (`InabaKit`). yoke's notifications go through a push relay
  (`internal/pushrelay`), sealed to each device (`internal/pushseal`, opened on the device through libinaba's yoke subset).
  - The relay also rings other apps of the APNs key's team for calls (`push.relay.serve.apns.voip_apps`): a handle
    registered with `app` `voip:<bundle id>`, for listed apps only, gets PushKit VoIP pushes (topic `<id>.voip`,
    priority 10, now or never, payload `{"s": sealed}`, no alert). Such a handle takes no withdrawal (204, nothing sent)
    and no Live Activity; one whose app is no longer listed answers 410.
- **Withdrawn notifications** (`internal/server/withdraw.go`): the server remembers in memory what it pushed to
  whom, a day at most. A question answered anywhere (the thread's phase leaves needsYou) is taken back from everyone
  it went to; a thread read (`MarkThreadSeen`) takes back that thread's notifications up to the read seq from the
  reader's devices.
  - Pushed as `push.Message.withdraw` (tags, and the server's time they were withdrawn): at most 16 tags and one push
    every 10 seconds an account. The relay's `/v1/withdraw` sends a background push (APNs) or a normal-priority "w"
    data message (FCM), and nothing to the watch; web push goes only to Chromium's push services, and only for
    questions (`input.needed` tags), as Chrome counts a push that leaves nothing shown against the site.
  - `WatchNotifications` gets them too, and the account's recent ones when it opens. Apps and pages that open ask
    `ListWithdrawals` for what a push missed.
  - A device removes a shown one whose tag is listed and that was sent (`at`) no later: `rules.Withdrawn`, through
    libinaba for iOS and Android; `web/public/sw.js` keeps a copy tested against `internal/rules/testdata/withdraw.json`.
- **The Android app** is `apps/android` (Kotlin, Compose), built in two flavors:
  - `fdroid` gets notifications over its own connection to the server, `WatchNotifications` (`internal/server/watchnotify.go`), kept by a foreground service.
  - `play` can also get them through FCM and the push relay, sealed to the device's key.
  - Its business routines are libinaba's yoke subset over JNI (`cmd/libinaba/jni.go`), built by Gradle with Go and the NDK as `libinaba.so` for each ABI.
  - It is built with `-tags yoke,webrtc`, as yoke's is, so its calls to a host go to `internal/peerlink`'s loopback proxy (`Inaba.kt`, `Libinaba.peerBase`): straight to the host when it can, the server's relay otherwise. Without libinaba (unit tests) they go to the server. The proxy trusts for the server what the app does, handed over at launch (`Inaba.trustAsTheDevice`, `Libinaba.peerRoots`): Go reads Android's own roots but not those the person installed nor those the app brings.
    - The device hub's video and input (`thread/Devices.kt`, `Inaba.hostCall`/`hostSocket`) go to the server's relay alone: the direct connection carries no WebSocket. Its H.264 is decoded with MediaCodec; `DeviceRules` ports the web's `stream.ts`, tested with its cases.
  - Its terminals are native: ConnectBot's termlib (`org.connectbot:termlib`, a Compose component over libvterm through JNI), a dependency from Maven Central.
    - `thread/TerminalSession.kt` holds the emulator and the stream to the host; `ui/TerminalPane.kt` draws it and has the row of keys.
    - A screen's ViewModel keeps its sessions (`TerminalSessions`), so a terminal outlives a rotation and a visit to another screen.
- **Live Activities** (yoke, iPhone and iPad; Live Updates on Android), `internal/server/liveactivity.go`:
  - yoke starts one when someone sends a turn from it, and gives the server its push token, with when it started it
    (`since`), so the end of the turn before is not taken for this one's.
  - The server keeps them in memory only; yoke gives them again each time it comes to the front.
  - After a start, the server wakes every account's app devices once (`WakeApps`, `internal/server/wake.go`), 10
    seconds after the first host is back (2 minutes at most with none): a push that shows nothing, sent as a
    withdrawal is (the relay's `/v1/withdraw`, APNs background push / FCM data `"w"`), whose sealed
    `push.Message` has `"restarted": true` and no `withdraw`. It asks the relay `"once"`: delivered now or dropped
    (APNs an expiration already past, FCM a ttl of 0), as APNs keeps one push an app for an offline device and a
    wake kept there would take the place of a notification. yoke (`Pusher.restarted`) and the Android app in FCM
    mode (`LiveUpdates.restarted`) give their running ones again and read their hosts' threads, ending finished
    turns at once; an older app finds no withdrawal in it and does nothing. Android over its own connection
    (WatchService) needs none: it gives them again when its stream reopens. An app the person closed is not woken.
  - The host tells the server each thread's phase, its background agents' counts (running, in all), what
    the agent is doing (its tool call in progress while working, what it waits on first while waiting) and its
    title, as `thread.state` alerts the server asks for, whenever any of them changes (a rename too, the agent's or
    someone's). A new alert stream first gets the state of each thread at work, changed in the last 15 minutes,
    or named by the server as one it holds activities for, so a turn that ended while the stream was down still ends. A `thread.state` is never dropped for a slow server:
    past the backlog the latest of each thread waits.
  - The server pushes only those, with the host's name, sealed to the device, through the same relay. A change of
    phase goes at once at high priority; counts, words and titles within a phase at most every 10 seconds (the
    latest), at normal priority: the relay takes 60 pushes a minute a device, its notifications' with them. Words
    and titles go on one line, cut to 120 bytes. A host renamed is pushed to its activities.
  - Each state has a stamp (`sent`, milliseconds; APNs's timestamp is its second, moved on to keep each of an activity's
    pushes in a second of its own, as APNs orders by seconds): pushes to an activity go one at a time,
    never one older than what went. Android drops a pushed end from before the turn it shows began. A push that fails is tried again by itself, 2 seconds on and doubling, so an end
    is not lost to the relay's budget.
  - It keeps each thread's last phase for a minute, so an activity that arrives after its turn ended is ended at once,
    and one that arrives while it works is told when its phase began. One that arrives with no phase of the last
    minute (given again after a server restart, or long after its turn) is told the thread's state by asking the
    host (`GetThread`'s `phase`, `askPhase`), unless an alert moves it first; an older host, with no phase, leaves it
    to its alerts. One ask a thread at a time (those given meanwhile take its answer), 8 at once, on the server's
    lifetime (`Server.Close` waits for them, as for hosts' links).
  - yoke registers an activity's token under a background task, as the phone is often locked right after sending;
    the task is given back when done or when iOS says time is up.
  - The host alone decides a thread's phase and when it began (`Thread.phase`, `phase_since`, set in
    `internal/host/alerts.go` `setPhase`): a turn from its start, background work from the oldest still running, a
    question from when it was asked. The server and the apps pass that time on as it is and never use their own clock;
    with none, the timer shows `-:--` (the compact island shows the glyph).
  - What a widget cannot do: a long title is cut at its end on one line (it cannot scroll); in the app the open
    thread's title scrolls instead (its top bar, and its selected row beside it on iPad), and list rows cut theirs on one line.
  - The Android app's Live Update (a promoted ongoing notification, `notify/LiveUpdates.kt`) follows a turn the same way:
    in FCM mode by the device's own registration (the relay sends it as a data message with `"a"` the event, the host and
    thread sealed inside), in direct
    mode with no device, the state sent plain on the account's `WatchNotifications` calls as `Notification.live` (held,
    the latest of each thread, for a call that fell behind). It drops a pushed state older than the one it shows, and
    a push never brings back an ended one.
- **The web UI** (`web/`) is React + TypeScript (Vite, Tailwind, shadcn components in
  `web/src/components/ui`). It is embedded in the binaries (`internal/webui`).
  - The page beside the sidebar is always a pane group (`web/src/PaneGroup.tsx`, its state in
    `web/src/lib/pane-group.tsx`): one [dockview](https://dockview.dev) dock of tabs and splits. Everything on a host
    is a tab of it, and nothing is a page of its own (the admin's page is no host's). Each tab is drawn once, into a
    node the dock only shows, so nothing is drawn again when it moves; a tab can pop out into a window of its own
    (dockview's popout group, `web/public/popout.html`).
  - What is shown is opened by its address, `/hosts/{id}/{address}` (`web/src/HostPanes.tsx`). A thread's conversation is the
    tab `thread-{id}` and its surfaces are `{surface}-{n}@{id}`; any other tab's id is its address (`projects/{id}`,
    `terminals/{id}`, …) (`web/src/lib/tabs.ts`). A project's new thread page has surfaces too, `{surface}-{n}@projects/{id}`
    (`ProjectPanes`): all but the browser, which is a thread's; its files by the requests' `project_id`, its terminal one of the host's. "Show only the opened thread's tabs" (`inaba.ownTabs`) is read
    only in `HostPanes`: on, each address has a pane group of its own, switched whole; off, one group holds everything.
  - `ThreadView` (`web/src/Thread.tsx`) draws one thread's tabs into whichever group it is in, with a driver seat of its own,
    and saves its own tabs alone to `Thread.layout`, whatever else the group has. The whole group is kept in the browser
    tab's sessionStorage for a reload.
  - Each tab bar has a + after its tabs (a search of the host's threads, and a new thread), and at its end the front
    tab's own buttons, This Thread's Tabs (the front tab's thread's, the hidden ones too; with none, the same button opens a
    new one) and a "…" of its actions.
  - The layout is `Thread.layout`, shared through the host (`SetLayout`, `LayoutChanged`): JSON with `dock`
    (dockview's `toJSON`), `pages` (each browser or devices tab's page or device), `popouts` (each popped-out
    tab's window size, derived from `dock`), `hidden` (tabs out of the dock, kept) and `driver`. `web/src/lib/dock.ts` reads it, migrates the
    `{right, bottom}` docks of before, and folds popped-out tabs back before laying it out. Go and the apps read
    only `popouts` and `pages`, through `internal/rules.PoppedOut` (libinaba's `inaba_layout_popouts`).
