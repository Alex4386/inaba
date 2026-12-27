# Decisions

Choices made on purpose. **None of what is listed under "Intended" is a vulnerability**: do not
report it as one, "fix" it, or add sandboxes, filters, confirmations, redaction or refusals
around it. These hold until the user decides otherwise.

inaba is self-hosted: each person runs it on machines they own, with their own agent logins, and
shares a host only with people they choose. It is a remote control for your own machine, not a
service that runs strangers' code. Everything below follows from that.

## Intended

**The machine is the user's**

- Anyone who can use a host gets a shell on it: host terminals, and a shell in each thread's
  folder. Choose who you share with; that is the boundary.
- Agents run as the host's user, with its whole environment, and can read, write and run anything
  that user can. inaba does not sandbox them or police their file and command tools; the agent's
  own permission prompts are what asks, and inaba shows them to the person. A user who wants a
  sandbox runs the host inside one (a container, a VM, a separate account). Sandboxing in inaba
  itself may come as a feature one day; it is not part of the design now, so do not add it piecemeal.
- Someone who may add projects can browse every folder the host's user can read, to pick one.
- Files attached to a message are put inside the thread's folder, so the agent reads them without
  a prompt.
- The files module keeps to the thread's folder, but for a picture to show: anyone who sees a thread can
  fetch a raster image (told by its name and its first bytes) by its full path from wherever the host's
  user reads, as an agent's answer shows its screenshots and scratch files from the temporary folder.
  Nothing else outside the folder is sent, nothing is saved or changed there, and a share on another
  machine is never looked at.
- The files module's "Allow viewing files outside the thread's folder" (off by default; an administrator
  with host settings turns it on) lets anyone who may use a thread view, read-only, any file or folder the
  host's user can read: by full path, `~/`, `..`, or a symbolic link in the folder that leads out. That is
  everything the host's user reads, `~/.ssh` included. Writing, making, moving and deleting stay inside the
  folder whatever the setting, and a share is still never looked at. It is kept as the row `files.outside`
  of `module_settings`, not in a table of its own, so turning it on needs no new table.
- The host finds the paths in an agent's answer that the clients show as links (FindFileLinks), bare ones
  and those of links the agent wrote, and only for files that exist; outside the thread's folder only
  while that setting is on, and folders only inside it. It sends the answer back with them linked,
  with the path and line number separate. A written `path:line` link and an older raw download URL
  with that suffix give an existing filename with the colon precedence. The host says whether a file
  read is outside the folder. The clients do not look for paths, rewrite the Markdown, or judge inside
  and outside themselves. One parse runs at a time on a host, of texts up to 16 KiB, since some
  Markdown takes time that grows as its length squared.
- The Android app trusts the certificate authorities the person installed on the phone, beside the system's, and
  carries Let's Encrypt's roots for Android 7.0, which lacks them. Self-hosted servers often use a CA of their own; a
  person who installed one meant to trust it. Nothing is pinned.
- The browser module is on by default, and keeps sites' sign-ins between restarts, so the agent
  works in a real, signed-in browser.
- Auto-resume after a usage limit sends "continue" in a thread with nobody there, as the person whose turn met the
  limit (their permissions with it; none after a host restart, as for any message queued then). It is off unless the
  thread, its project or the host turns it on; a thread's level is its seat's to change, a project's needs projects,
  the host's host-settings.
- Once the devices module is on, agents may use the devices until the owner turns that off.
- On Windows, inaba-desktop-helper is a service run as SYSTEM whose agent serves the console's desktop to the host
  (the desktop module's Secure screens and administrator windows). The host stays unprivileged; the helper is a
  binary of its own holding the desktop and nothing else (no network, no settings, no agents' code). Installed means
  in use: there is no separate on/off switch, which would be one more state to get wrong. It is installed, updated
  and removed only with a yes from the person at the machine, to a question the host's tray (internal/tray) puts up
  there explaining what it is, and then Windows' own consent from an administrator: from the tray's Desktop Helper
  submenu, from a request in the desktop settings (RequestDesktopHelper; nothing is done from afar), or, for an
  update, asked once by the tray after inaba updated itself with a newer helper beside it, a No kept for that
  version. `DesktopSettings.desktop_helper` is only derived from the installed state now; a client sending true while
  it is not installed asks to install it, and false is ignored, since clients that do not know the field send false.
  `inaba ezmode uninstall` asks whether to remove it too (`--full` removes it without asking), by the installed copy
  in Program Files, never the user-writable one. Once installed, whoever drives the desktop, people and agents with
  desktop access alike, can answer UAC's prompts, so becomes administrator when the person signed in is one, and can
  use the lock screen and Ctrl+Alt+Del's screen; passwords typed there cross inaba. The questions say so; that is
  what it is for. Updating it asks an administrator again: a SYSTEM service updating itself from the copy beside
  inaba.exe, which the user can write, would hand SYSTEM to any process of theirs. What must hold for it: it serves
  only the user who installed it (their SID is in the service's command line), and only while they are the one at
  the console; only that user (by token, same session) talks to its pipe; the host talks only to a pipe SYSTEM owns;
  the user gets only query, start and stop on the service; its folder (%ProgramFiles%\Inaba\inaba-desktop-helper,
  its own, and the Inaba folder over it) has a protected DACL only administrators and SYSTEM change; and the host
  stopping the module stops the service. One installed for another user is theirs: nothing is offered for it.
- On a Wayland session the desktop is shared the way the compositor lets a program of the user's share it. Sway,
  Hyprland and the rest of the wlroots family offer capture and virtual input to any program of the session, as X11
  does, and the host uses them with no prompt, which is no more than X11 gives; which way is told by the protocols the
  compositor offers, never by its name. The host connects only to a compositor run by its own user (checked on the
  socket), found through its own XDG_RUNTIME_DIR, never a guessed /run/user/<uid>: a host run as root or as another
  user would otherwise see and drive someone else's session. Its virtual keyboard has a keymap of its own, sent again
  only between texts, never in the middle of one, so the person's keyboard is not left with it.
- GNOME, KDE and COSMIC offer a program of the user's their screen only through xdg-desktop-portal's remote desktop,
  which asks the person at the machine. inaba-desktop-helper, a child of the host's run as the user, uses it, and only
  a person's action in inaba (opening or driving the desktop in a client) starts it, so only a person can make the
  system ask: an agent's tool before then fails, saying the desktop has to be shared at the machine first. Refused,
  the dialog closed unanswered, or sharing stopped at the machine, it asks again only when a person opens the desktop
  again, and not within a minute (a viewer left open tries again by itself), which is kept across restarts.
  The portal's restore token (one grant covers screen and input) is kept in the host's data folder, readable by the
  user alone, so the person is asked once; stopped from the machine's sharing indicator, the token is dropped, and
  sharing again asks there again: inaba never takes back by itself a screen the person there stopped sharing. It
  does not ask while logind says the screen is locked (GNOME refuses then, and throws the grant away). The helper
  names itself to the portal (me.alex4386.inaba, with a hidden .desktop file of that name) so the dialog says inaba
  and the grant is inaba's where the portal can tell. The token is not a secret from the user's own programs: an
  agent with a shell could read it and start its own session past inaba's desktop sharing scopes, as it could reach
  the compositor or GNOME's own API anyway. inaba writes no portal permission store (KDE's kde-authorized
  pre-authorises every unsandboxed program, not inaba alone) and suggests none. The helper loads libpipewire with
  purego, apart from the host, so the host stays one static binary.
- GNOME's own remote desktop API (org.gnome.Mutter.RemoteDesktop and ScreenCast) shares the screen with no dialog,
  and any program of the user's may call it. The host uses it only when its owner turns on Share GNOME without asking
  (`gnome_direct`, off by default), whose text says that GNOME then asks no one at the machine; it also gives a GNOME
  session with no monitor (started headless) a virtual one, which the portal cannot. With it on, agents with desktop
  access use the screen as soon as they ask, until the person at the machine stops it from GNOME's sharing indicator:
  then only a person opening the desktop in inaba starts it again.
- An agent may start and read other threads of its own project.
- An agent may reach threads past its own project, on its host or others, where an access list allows it (agent
  tools' reach, below). Whoever saves a list lends their access to everyone who can run a thread at that level, and
  to every agent running there, prompt injection included; the editor says so. That is the grant, not a hole.

**People on one host share it**

- Members and managers of a host get every permission on it: they can use its terminal anyway,
  so holding back any part protects nothing.
- People on a host see each other's threads, and act on one no one is driving: answer an agent's
  question or permission prompt, stop a turn, send to the queue, take its driver seat. A thread
  someone drives is theirs to change until they let it go (or go quiet); others watch. Only an
  administrator takes someone else's seat or changes their thread, and a personal host's owner once
  they allow it in the host's settings (off by default). The host enforces this on every
  call that changes a thread or acts in its folder, the relay's and direct connections' alike, from
  the seats the server tells it of; it checks the account, so one's own tabs and devices pass. Calls
  with no person behind them (webhooks, the agent's own tools, the machine's control socket) pass.
  So do an automation's scheduled and webhook runs, whoever drives the thread then; setting one up
  on a thread, or running it by hand, is held to that thread's seat like a message. Renaming,
  pinning and archiving a thread are not edits to its work and stay open to everyone on the host;
  of UpdateThread only its agent and language are held to the seat. (A host terminal is the one
  account's that opened it; everyone can open their own.)
- Host terminals are never shared with agents, and a thread's shell goes only to its own thread's
  agent, handed over by that thread's driver. A host terminal is the person's own session,
  outside any thread, often holding their credentials and ssh sessions to other machines; handing
  it to an agent gives it far more than its thread was given. A thread's shell is already its
  thread's, in its folder, so its own agent gets nothing new; another thread's agent would.
  `ShareHostTerminal` stays in the proto only to answer older clients with Unimplemented, and
  `ShareShell` to any other thread is InvalidArgument. A person typing takes the shell back from
  the agent, which waits until it is given back (their terminal emulator answering the program,
  as to a cursor or colour query, is not typing).
- Taking control of the browser, a device or the desktop takes it from whoever had it, person or
  agent, mid-turn. One person can get in another's way on a shared host; that is sharing, not a
  breach.
- A host's owner, and the server's administrators, can do anything on any host they reach,
  including other people's personal hosts; the one exception is a thread someone else drives,
  which its owner takes over only once the host's settings allow it (an administrator always may).
  An administrator in stealth is not shown in presence.
- A thread's screen layout (which tabs, where, how big) is the driver's and is the same for everyone
  in it. A tab the driver pops out into a window of their own stays theirs: nobody else's browser
  opens the driver's windows, and no browser opens a window from a saved layout (popped-out tabs are
  folded back into the dock when a layout is laid out, the driver's own after a reload too).
  Everyone else sees that the tab is in the driver's window and may open the same tab in a window of
  their own (`/hosts/:host/threads/:thread/tabs/:tab`): it only watches, never takes the seat and
  never changes the layout, whoever opens it (nor does the Android app's pane window, `PaneActivity`).
  Popouts count only while someone else holds the seat: a driver whose browser closed without saving
  leaves them in the layout, and with the seat free nobody is told the tab is elsewhere.

**Local and machine-to-machine trust**

- The local control socket, and code in the same process, skip permission checks: whoever can
  open the socket is the machine's own user.
- `--listen` gives every permission without sign-in, for local development, on loopback only.
- A host does not sign callers in itself; it enforces what inaba-server says the caller may do.
- Webhooks carry no account and skip the cross-site check; the automation's own secret is what
  admits them.
- The browser's DevTools proxy for the agent takes any origin; the secret token in its path is
  what keeps others out.
- With single sign-on and no access rule, anyone the identity provider accepts gets an account
  (the server warns at start).

## What must hold

The line is around people and accounts, not inside a host:

- One person must not reach a host, account or terminal that is not theirs to reach.
- Nothing outside (another website, another local user, a forged header, a host's answer served
  from the app's origin) may act as a person or claim more than it was given.
- Only this repo's own builds are installed by an update. This repo's GitHub releases are the trust
  root: an update installs what they hold, with no signature or key of inaba's own on top. Whoever
  can change a release can change every host; that is the same as being able to push to the repo.

Do not loosen these to make something work.

Keeping data in, such as other people's threads, sign-ins and settings, is done inside inaba,
best effort: its API, its pages and its relay do not hand out what the caller may not have. Not
past that. Anyone with the host's terminal can open the files on disk (`sqlite3` on the database,
`cat` on a sign-in) as that user; that is not a hole, and scenarios built on it are not findings.
That is why the user is told to be careful when they invite someone (the README's "Choose your
friends wisely, they get a shell"): an invite hands over the machine, and the invite is where that
is decided.

## Asking

- A module that drives the whole machine (desktop) or installs and runs someone else's program
  (devices) is off until the owner turns it on. That is the question; actions after it are not
  asked again.
- Lending something that is the user's own, such as their GitHub sign-in for a nightly update, is
  asked each time.
- An agent's act through its tools' reach (a message, a new thread, a hand-over elsewhere) lends a person's access,
  so it is asked in the thread as a permission prompt, unless auto mode is on for that access list. Reads are not.
- Otherwise a confirmation is only for ending other people's work (a restart ends running turns)
  or losing data. Not "for safety".
- **Stop asks about background work.** With background work running (`Thread.background_tasks`), Stop asks
  whether it stops the turn only or the background work too, which ends the agent's process (the conversation is
  kept): nothing short of that stops every command, subagent and workflow on every agent. The turn-only Stop is
  real: the ACP session asks Claude Code (`perTaskStopAffordance`) to spare its subagents, as it does its
  commands; its workflows still end with the turn, and the question says so. With none running, Stop does not
  ask. Where no question fits (Live Activity, the Android notification, the watch's Stop, keyboard shortcuts, the
  Mac's Stop command), Stop stops the turn only: nothing is lost, and the work stays visible and stoppable from
  the thread.
- **One background task is stopped through the agent, for now.** Claude Code's own stop_task reaches only a
  JetBrains AIR client (`_session/async_task/stop`) or one on the subagents RFD (cancel of a child session), and
  claiming either changes how the adapter talks to inaba elsewhere. So `StopBackground` sends the agent a message
  of inaba's own to stop it with TaskStop, shown in the log as such (a `shortcut:` in `acp/background.go`). A
  workflow stops whole, as its task does. An agent with no such path (Codex) offers only stopping all background
  work, behind a confirmation. A stop is asked once (`BackgroundTask.stop_asked` until its turn is over), and one
  still queued when its work ended, or all background work was stopped, is dropped rather than run.
  Over ACP v2, which is on the subagents RFD, it is stopped at once instead, with no message: `session/cancel` of
  the subagent's child session, `terminal/cancel` of a command, `tool_call/cancel` of any other call, a workflow's
  included; and stopping only the turn leaves workflows running too. There a stop can be asked again, as the agent
  gives no answer to `session/cancel`. Where the adapter's v2 breaks, putting
  `CLAUDE_AGENT_ACP_PROTOCOL=v1` in the provider's `env` takes it back to v1 and the message.

## Agents reaching other threads

The agent tools (`internal/modules/agenttools`, the `inaba` MCP server) reach past their thread's own children and
project only through inaba-server's `AgentLinkService`. Chosen on purpose:

- **The access lists live on the server** (table `agent_reach`, edited through `AgentReachService`), not on the host.
  The server is the one party a calling host cannot forge: anyone with host A's shell can rewrite A's database, so a
  list kept on A would let any member of A reach any host. `owner_takes_seats` is the precedent for a host setting
  kept on the server.
- **What the server cannot check, the calling host says**: which thread acts (so which level's list), its hops, and
  who allowed it (`approved_by`, the host's word in the log). Agents run as the host's user and can read its token,
  so anything with A's shell, an agent included, can use any list kept for A, skip its prompt and its hop count.
  What holds against that is the server's: only hosts and projects some list for A names, as its grantor, within the
  rate limits. A narrower level or a prompt is a guard for agents that follow the tools, not a boundary.
- **Levels resolve** as the thread's, else its project's, else the host's, else nothing. Nothing is the default:
  reach is opt-in, and no host gains any on update. A level with no hosts is an explicit nothing; clearing a level
  lets it follow the one below.
- **An act runs as the account that set the list in force (`set_by`)**, not the latest sender or the thread's owner.
  The latest sender is reported by host A, forgeable by A's members, absent for automations and agents, and changes
  mid-work; a seat holder goes when they go quiet. The grantor is recorded by the server, consented explicitly
  ("agents here act as you on these hosts"), and stays while the agent works. Their places are checked on every call.
- **Relayed calls carry the grantor's account and no permissions.** The target host keeps its seat rule against that
  account, and nothing needing a permission goes through. `AskerMay` is false there for these messages on every host
  version, old ones included, so A's agent text never picks up the grantor's host-settings on B.
- **A grant never exceeds its grantor**: only hosts they can use, at levels they may edit (host-settings for the
  host's, projects for a project's, the seat rule for a thread's).
- **Today's scope stays local and unchanged**: own children, own project, own host, no prompt. Everything wider goes
  through the server, same-host acts included, so they are checked, limited and logged in one place.
- **The tools are extended, not duplicated**: optional `host`, `project`, `places`, and `conversation` (a hand-over:
  the record attached as a person's send does) on `start_thread` and `send_message`. No new tool.
- **Each act is an inaba-raised permission prompt** in the calling thread (`Threads.Ask`), with ACP option kinds
  `allow_once`, `allow_always` (for that target in that thread, kept as the thread's `reach-allowed` label) and
  `reject_once`, answered with the existing `Respond`, held to the seat, and pushing `input.needed` as any prompt.
  `PermissionRequest.reach` lets clients word it; `title` stays the English fallback.
- **Auto mode** is a flag on a list, off by default. It skips the prompt only, never the list or the limits.
- **A prompt nobody answers** is withdrawn when the tool call ends or after 10 minutes (`maxWait`), and the agent is
  told no one answered.
- **Loops**: no thread targets itself; hops rise by one per relayed message, reset on a person's, at most
  `rules.MaxReachHops`. A message an agent passes on to a thread of its own here (local `start_thread`,
  `send_message`) while it works on another agent's keeps that `from`, a hop on (`module.WithAgentFrom`), so local
  threads do not start the count over; at most 10 acts per thread per 10 minutes and 60 per grantor per hour;
  remote reads once every `rules.ReachReadEvery`. The server enforces all of them.
- **Reading** another thread needs the list, not a prompt: it changes nothing, and agents poll.
- **The host calls the server** with its own token (`module.Server.Client`), on a service that takes only host tokens
  and takes the calling host from the token. An old server answers 404, which the tools report as "update it".
- **Provenance**: the server sets `X-Inaba-Agent-From` on its own relayed acts and strips it from everything else;
  hosts drop it from direct connections and the local listener. The target keeps it as `UserMessage.from` and tells
  its agent the message is not from a person. A host older than that would keep it as the grantor's own, so the
  server acts only on hosts whose `SystemInfo.takes_agent_from` says they keep it.
- **Audit** is the notes in both threads and one server log line per act or refusal. A stored audit table is a
  shortcut, for when history is needed.

## Other AI agents (MCP clients)

inaba-server's `/mcp` (`internal/server/mcp.go`) lets an agent elsewhere (Claude Code, Cursor, a connector) act as
the person whose token it holds. Chosen on purpose:

- **Off until an administrator turns it on** (`AdminService.SetMcpEndpoint`, kept in the store's settings). Off,
  `/mcp` and its discovery documents answer 404 and no scoped token is made; turning it off ends the MCP calls under
  way.
- **The token is the grant, not a prompt.** Unlike agent tools' reach, an MCP client's acts are not asked in the
  thread: the person chose the scopes when making the token (or on the consent page), and that is the question.
- **Scopes:** `threads.read` (hosts, projects, threads, reading and waiting) and `threads.act` (start, send, stop
  a turn), which implies read. Act runs agents on the person's hosts, so it runs commands there; the token dialog
  and the consent page say so plainly.
- **A scoped token is a kind of its own (`mcp`)**, not an `api` token with a column, so a server that does not know
  scopes refuses it rather than take it for the whole API. It works only on `/mcp`; `/mcp` takes only it (Bearer,
  never the session cookie), never an unscoped `api` token. So a client reaches no other API: no tokens, no
  admin calls, no `Respond`, no terminals, files or git, no reach editing.
- **What a call carries to the host:** the person's account, and of their permissions there only what the scope
  allows: none for read, `threads-anywhere` alone for act. Never `drive-any`: someone else's seat always holds.
  `placeOf` is checked on every call, and a host named by name is looked for only among the person's own hosts.
- **Messages sent over MCP are the person's own**, as an API token's are: not marked as from an agent.
- **No limits on acts**, as it is the person's own agent; only at most 4 waits open per token (per grant, for an
  OAuth client's access tokens), since each polls a host. Each act and refusal is one server log line (`mcp`, `mcp refused`).
- `/mcp`, `POST /oauth/register` and `POST /oauth/token` skip the cross-origin check: they read no cookie, so
  there is nothing for another site to ride. They answer CORS for any origin, for browser-based clients.

OAuth for MCP clients (`internal/server/oauth.go`), our own small authorization server, on the same switch and
only when the public URL is an https origin with no path (the well-known addresses sit at the origin's root):

- **Anyone may register a client** (`/oauth/register`), as MCP clients need: at most 10 an hour from an address,
  and a client no one gave a grant to is removed after a day. Its name is its own claim, shown as such, cleaned of
  control and bidi characters. No logo or page of the client is fetched.
- **Redirect URIs:** https compared exactly; `http` only to `127.0.0.1`, `[::1]` or `localhost`, where only the
  port may differ (`localhost` is taken because Claude Code and MCP Inspector use it); other app schemes are
  taken, except `javascript:`, `data:`, `file:`, `vbscript:`, `blob:`, `about:` and inaba's own app scheme, so no
  client catches a code meant for Inaba Yoke. No fragments.
- **Errors before a button are the page's own**, never a redirect to the client: a URI anyone may register would
  make the server an open redirector. Only Allow and Deny send the browser back (with `iss`, RFC 9207).
- **The consent page is asked every time** (anyone can register under any name) and is never framed:
  `/ui/oauth/authorize` always sends `frame-ancestors 'none'` and `X-Frame-Options: DENY`, whatever
  `frame_ancestors` allows the rest of the app.
- **PKCE S256 only**, with a verifier of 43 to 128 characters. A code lives 60 s in memory, works once (gone on any try, right or wrong), and is bound to the
  person, client, redirect, challenge, scopes and resource. `resource` (RFC 8707), when sent, must be `/mcp`, at
  the consent page and again at the token endpoint, where a code asked for with one is redeemed only with it. That is the audience: only `/mcp` takes an access token's kind,
  and it is never passed on to a host.
- **Tokens are opaque and hashed**, like the others: a grant (`mcp-grant`, holding the refresh token) and its
  access tokens (`mcp-access`, 1 hour). The refresh token changes at each use, ending the access tokens before it, and the
  grant slides 30 days from it. A replaced refresh token used again revokes the grant, unless within 10 s of its replacement (a client
  refreshing twice at once), which is only refused. Confidential clients sign in with their secret; a public
  client that sends a secret is refused.
- **Grants are signed-in apps:** listed and revoked there (`ListApps`, `RevokeApp`), and by an administrator with
  the tokens. Revoking ends the access tokens and the calls under way. Signing out apps on a password change ends
  them too. No RFC 7009 revocation endpoint and no Client ID Metadata Documents yet.

## Other

- **GeoIP is off until an administrator turns it on** (Administration › GeoIP). Off, nothing is
  downloaded and no address is looked up. On, addresses are looked up on the server, in a database
  file on its disk (`internal/geoip`); no address is sent to any service. DB-IP's free database is
  the default source (downloaded monthly, CC BY 4.0, so its credit is shown wherever its locations
  are); an administrator may bring their own MMDB instead (uploaded, or a path on the server). MaxMind
  is a source only when the server's configuration file (or environment) names an account: its
  licence key is a secret kept out of the database and the API, so it is never set in the UI. A person's sign-ins
  keep the addresses they were used from (the latest 50 each), gone with the sign-in.

- **A rewind, or a fork of a thread, goes on in the agent's own session where it can.** The new session is
  forked off the old one through ACP v2's `session/fork`, at the cursor the agent announced before the message
  rewound or forked at (or at the session's end, for a fork after the last turn, taken as the fork is made), so it keeps the tool calls, the
  older turns and the prompt cache. Cursors are kept as `SessionCursor` events, only those that can fork and lie
  before a user message, their ids as the agent gave them, never built or parsed. The conversation handed over as
  text (up to 64 KB) stays the fallback: for a message with no cursor, a v1 or non-ACP agent, an agent without
  `session.fork`, and a fork refused or failed. Claude's adapter's `_session/rewind` (JetBrains AIR only) is not used.
- **Versions mix.** Hosts and servers update separately. A change keeps working against older
  ones: a new call rather than a new meaning for an old one, and a fallback where an old peer
  cannot answer.
- **Licensing.** Since every user runs inaba themselves with their own accounts, an SDK's terms
  for hosted services are not a blocker. We're NEVER planning to make this a SaaS, unlike someone.
