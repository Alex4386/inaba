# Yoke for Android: what the iPhone app does that it does not

An audit of 2026-12-10, of `apps/apple/InabaYoke` against `apps/android`: each line is something the iPhone app does
that the Android app lacks (missing), does in part (partial) or does another way (different), with a rough size
(S, M, L). A second reader checked each list; what it said was wrong or missed is under each area. The code is the
truth: check a line against both apps before working on it, and strike it here when it is done.

Done since the audit: the hosts list (icons, pictures, status line, online first) and a host's list (project sections, The open thread's More menu is the lists' own thread menu (`ui/ThreadActions.kt` ThreadMenu, given the conversation) with Info, Thread Settings (`ui/ThreadSheets.kt`), Hand Back Control and Give Control To; its Git entry opens the Git screen (`ui/GitScreen.kt`); its Files entry opens the Files panel (`ui/FilesScreen.kt`, `thread/ThreadFiles.kt`, `thread/FileText.kt`: browse, Recent, search, viewer, editor); its Terminal entry lists the shells beside the thread, each over the conversation (`ui/TerminalPane.kt` ShellScreen), and Open in Terminal / Back to Chat are in it; its Browser entry lists the thread browser's tabs and New Browser, and opens the browser over the conversation (`ui/BrowserScreen.kt`, `thread/Browser.kt`: the page's picture, touches and typing, the address, tabs, the page's dialogs, who has it), which also opens by itself when the host says the thread's agent took the browser (or, from an older host, when it uses a browser tool); the keyboard comes up only for a tap that focuses a text field on the page, and the page lifts so the field shows over it. In the browser, not done: a file chooser (the host has none to show), and it was never tried on a device, above all typing through a phone keyboard. Terminals are in (`ui/TerminalPane.kt`, `thread/TerminalSession.kt`, `thread/TerminalIO.kt`, `thread/Terminal.kt`): a native terminal, ConnectBot's termlib over libvterm, for a terminal-mode thread in place of its transcript (with Restart), the shells beside a thread, and the host's own (`ui/HostTerminals.kt`, `thread/HostTerminals.kt`: the Terminals side of a host's Projects / Terminals switch at the top of its list, sorted from the sort button (Oldest First, Newest First, Name), New Terminal, rename and close), with Settings' Terminal Theme. The composer (`ui/Composer.kt`, `thread/Composer.kt`) has the model and options button with its menu and sheet, the usage meter and its sheet, the suggestion chips and hint, each queued message's menu and edit sheet, Stop turning to Force Stop, and a hardware keyboard's Return, Shift-Return and Ctrl-Return. Attachments are in (`ui/Attachments.kt`): the + menu (Camera, Choose Photo, Choose Files, Paste) in the composer and New Thread, Add Photos / Add Files on a queued message, the host's caps checked on the device (`thread/ComposerInput.kt`, a copy of `internal/rules/attachments.go` until libinaba's JNI hands them over), 'Sending 2.3 MB…', and images opening in a zoomable viewer with Share and Save. Typing / lists inaba's commands (/clear, /model, /compact) and the agent's; typing @ searches the folder's files. The transcript (`ui/ConversationRows.kt`, `ui/Markdown.kt`, `thread/ThreadText.kt`, `thread/Highlight.kt`): an answer's long-press menu (Copy, Select Text with Quote in its selection menu, Quote, Share, Fork from Here), your own message's (Copy, Rewind to Here with its confirmation), the side chat (/side) as a whole thread's screen in a sheet (Find, the More menu, Open as Thread; its panels, changes and a /side typed in it open in the screen under it), Find in Conversation in the top bar, code coloured by language, tool rows that unfold and can be selected, workflow agents with a line each and their own transcript, the plan's and notices' colours, the question sheet and answered form as the iPhone's, and TalkBack told of Waiting for your answer, Done and a message too long. Find does not mark what it finds inside a table's cells; the colouring knows the common languages only (the list is in `thread/Highlight.kt`).
Other Threads, thread glyphs and marks, state text, sort) in `ui/WorkspaceScreen.kt`. Since then also every project's menu, the host's More menu, All Projects and a project's All Threads (`ui/ProjectsScreen.kt`); New Thread is built (`ui/NewThreadScreen.kt`, `thread/NewThread.kt`), with the host screen's New Thread button; Add Project and Project Settings with its pages are built (`ui/ProjectScreens.kt`); Host Settings, which they and the lists lead to, is built as its frame, About and Software Update (`ui/HostSettingsScreen.kt`, `thread/Amount.kt`); its Usage (`ui/HostUsageScreen.kt`, `thread/Usage.kt`) and Sharing (`ui/HostSharingScreen.kt`) are built; its Providers are built (`ui/HostProvidersScreen.kt`, `thread/Providers.kt`: the list, a provider's page, its models, and adding one from the ACP registry or by hand, as pages on one route); its Modules with the Browser, Desktop and Devices pages and the host's Instructions are built (`ui/HostModulesScreen.kt`), and its MCP Servers (`ui/HostMcpScreen.kt`, `thread/Mcp.kt`: the list, the editor, sign-in in a Custom Tab, import); its Automations are built (`ui/HostAutomationsScreen.kt`, `thread/Automations.kt`: the list, an automation's runs, the editor and the webhook's secret sheet), and its Housekeeping (`HostHousekeepingScreen` in `ui/AdminScreens.kt`), for whoever holds the host's housekeeping grant. Administration is built for administrators, a row at the foot of Settings (`ui/AdminScreens.kt`, `ui/AdminHostsScreen.kt`, `thread/Admin.kt`: Overview, Accounts with an account's page and its hosts, every host with a host's page and Add Member, and the server's own Housekeeping).

## Sign-in, hosts, app settings


Said wrong by the second reader:

- "Web UI addresses opened in the app go where they point" -- on iOS this is only RootView.onOpenURL handling whatever URL the system hands the app; apps/apple/InabaYoke/Info.plist declares no host/thread URL type I could find beyond the sign-in callback, so how a web UI address reaches the app on iOS is unverified. Android handles me.alex4386.inaba://hosts/{host}/threads/{thread} internally (from notifications) but the manifest exports only the auth-callback filter, so no link of any kind (host, project, thread, device code, invite) can be opened in the Android app from outside.

Missed by the first reader:

- Tapping a host opens only a flat list of that host's threads on Android (ThreadsScreen); the Hosts list on iOS leads to the host's workspace, and a host removed from its settings drops the window off it and re-reads the list (RootView hostRemoved). Android has no way to remove or change a host at all, so the list never reacts to one.
- Signing in and the account (`SignIn.kt`, `YokeApp.kt`, `ui/AccountScreens.kt`, `thread/Account.kt`) are in. Where they differ from the iPhone on purpose:
  - There is no sign-in with a pasted token, so the profile's "The API token you signed in with stays" footer has no case here.
  - A token's secret is copied marked sensitive. A session or token row opens its menu on a tap as well as when held.
- The rest of app Settings (`ui/YokeUI.kt` SettingsScreen, `ui/NotificationScreens.kt`, `thread/Account.kt`) is in: Devices, Channels, Muted, Language, Haptic Feedback (both apps: off by default, per device; when it fires is `thread/Feel.kt` Rhythm and InabaKit's `Rhythm.swift`, kept alike, played by `ui/Haptics.kt` and `Threads/Conversation/Haptics.swift`), About. Where it differs from the iPhone on purpose, or falls short:
  - Devices has the iPhone's switch at its top (on picks FCM where the build and the server have it, else the app's own connection: `Push.best`); which of Android's three ways it is stays Settings' to choose. The FCM way is disabled with the server's reason when the server does not send to the apps.
  - A phone on "From the server" is no device of the server's, so Devices has no row for it and says so, and it cannot be sent a test: that needs a server call that sends one down WatchNotifications.
  - Plain http is let through by the network security config, which cannot tell networks apart, and refused by the app's own clients for a server outside the local network (`thread/LocalNetwork.kt`, `Inaba.localOnly`): a rule of the app's own, as iOS has it from the system (NSAllowsLocalNetworking). It takes 100.64/10 for local too.
  - Notifications allowed at the system's prompt turn on by themselves once (`Push.allowed`), before Android 13 at the first thread started or message sent, as there is no prompt there.
  - This device removed in Devices stays on FCM in Settings and registers again when the app is next brought to the front; the iPhone's switch goes off.
  - The events a channel can hear (`thread/Account.kt` ChannelEvents) are a copy of `internal/rules/events.go`, held to it by `AccountTest`, until libinaba's JNI has `inaba_channel_events` (`cmd/libinaba/jni.go`, `Libinaba.kt`).
  - The app's own language row shows from Android 13, where the system has a page for it (`res/xml/locales_config.xml`); below, the app follows the phone's.
- Direction reversed, for the record: Android has things iOS does not in this area (Sign In on Another Device with a code, the Off / From the server / FCM choice, battery and live-update permission rows). They are not gaps but must survive any rewrite toward parity.

## A host's workspace

- The host's lists (`ui/WorkspaceScreen.kt`, `ui/ThreadActions.kt`, `ui/ProjectsScreen.kt`, `thread/ThreadMeta.kt`), where they differ from the iPhone on purpose, or fall short:
  - A row swiped most of the way across does the action at its edge (`SwipeActions`): every swiped row of the app, as every one on iOS.
  - A keyboard's shortcuts on a host's list are Ctrl-Shift-N (New Thread), Ctrl-K (Search, which opens the app's Search on that host) and Ctrl-R (Refresh), and Ctrl-Return in New Thread. The iPhone's Host menu (Add Project, All Projects, New Terminal, Host Settings) has no keys: it is the menu bar's, which Android has none of. A host's screen sorts from a button of its own before its More menu (Sort Projects or Sort Terminals, as shown), and the More menu holds what is about the list shown: Add Project, All Projects and Host Settings under Projects, Host Settings alone under Terminals (New Terminal is the main button there).
  - Ctrl-R on the list of hosts and Ctrl-, for Settings, which the iPhone has for the whole window, are not built.
  - Recent (`ui/RecentScreen.kt`) is a tab of the first screen's bottom bar (a ShortNavigationBar, Recent, Projects and Search, as the Phone app has Recents), as the iPhone's tab bar is; a row opens its thread as a notification does, over the first screen, as Android has no split view yet, and shows its project's picture by its name. Its rows show no one else on the thread: it sends no heartbeat for every host. Search is Recent searching every host's threads (title, project, host, agent), their messages and projects; Material has no place apart at the bar's end, so it is the last item. A host's screen has no search field of its own and keeps the bar at its foot, on Projects: Search from there (route `search?host=`, over the host's screen, so Projects goes back to it) looks through that host first, with a switch to All Hosts under the field; Recent and Projects from a screen over the first one go back to it on that tab. Never run on a device: the back stack this makes is unchecked.
  - Names are ordered by `compareNames` and searched by `says`: Kotlin for Swift's localizedStandardCompare and localizedStandardContains, on `java.text` so they are tested off a device.
  - New Thread with no project to start in is dimmed, not gone; a FloatingActionButton has no disabled look of its own.
  - With every project put away the list says No Threads with a button to All Projects, where the iPhone's is empty.
  - The update alert tapped away, neither Ignore nor Update, is asked again the next time the list comes to the front.
  - A thread reads as read once it was on screen a second (`ConversationScreen`, `HostWorkspace.noteSeen`), not at the tap.
  - An instruction is written in a text field that colours Markdown as `thread/Highlight.kt` reads it (headings, quotes, list marks, code, bold, a link's address), not the files' editor.
  - Never tried on a device: the full swipe, the shortcuts and the rows at large text sizes compile and are unchecked.

Said wrong by the second reader:

- Entry 14 is imprecise about iOS: the project header's long-press menu does not appear on iPhone (the code comment says a collapsible section header gives none there), which is why the More (…) button exists. Android has both the button and the long-press.
- Entry 19 detail: on iPhone the agent options do not include 'Start in Its Terminal' (hidden when userInterfaceIdiom == .phone), so a phone port needs only the terminal-only-agent case in entry 23.

Missed by the first reader:

- Long-press menu leaves out what cannot be done now: Fork Thread hidden while the thread works or another fork is under way; 'Bring In from Agent's Session' only for chat threads that have an agent session id; 'Agent's Session ID' copy only when there is one; the Project submenu only when the thread's project still exists.
- End confirmation names the thread by its agent when it has no title, with buttons 'End Thread' / 'Keep It'; the rename dialog is pre-filled with the current title.
- Model picker: search matches the model's name or its id; picking one returns to the form; the row shows a yellow star for favourites; the model row in the form shows the chosen model's name.
- Host Settings opened from this screen can open a thread (onOpenThread) and returns to the list with it selected.

## The conversation

- Where it differs from the iPhone on purpose, or falls short:
  - The model list is a page of its own over the Model and Options sheet (`ui/NewThreadScreen.kt` ModelList: search, Favorites, swipe or hold to favourite), where the iPhone lists the first four in the sheet with Show More and one search over the whole sheet.
  - Find's keys (Ctrl-F, Ctrl-G, Ctrl-Shift-G) are the open thread's alone, as on iOS, and not in a terminal, whose program has those keys. Stop's Ctrl-. works only while the message box has the keys.
  - The git changes badge toggles the Changes screen, but that screen covers the bar, so it is closed with Back.
  - Never tried on a device: the side chat's screen in its sheet (bars and insets), the keys, the thumbnails grown with the text size.

Said wrong by the second reader:


Missed by the first reader:

- Text in a fenced code block inside an agent's answer is selected by a long press on iOS; on Android a long press there is the answer's menu, whose Select Text gives the whole answer to select from. Code in plans, work logs and tool rows, and the raw-event row, are selectable in place.
- Not checked: BrowserPane.swift and TerminalPane.swift were only searched for their controls, not read line by line; the Git, Files and Changes views behind the panels are outside the files named and were not read. No devices or desktop pane exists in the iOS conversation (Panel has changes, git, files, info, browser, side only).

## Files, Git, terminals

- Non-text files, where they differ from the iPhone's Quick Look on purpose, or fall short (`ui/FilePreviews.kt`):
  - Pictures, PDFs, video and sound show in the page by the platform's own decoders and player: a still picture with the part on screen decoded again at full detail when zoomed (not for a photo stored turned by EXIF), a GIF or WebP playing (Android 9 and later), a PDF's pages by PdfRenderer (drawn at 1.5 times the width, so the finest print blurs past that zoom), video and sound by VideoView with the system's MediaController.
  - Over 1 MiB they come whole through the raw route, up to 32 MiB; a larger one, and office documents and archives, which Android has no previewer for, show their name and size with Open (another app, or the share sheet when none takes it).

Said wrong by the second reader:

- 'Syntax highlighting for ~25 languages' in the file viewer is 22 language grammars in the code (FilePreviews.swift treeSitterLanguage: bash, c, cpp, c#, css, go, html, java, js, jsx, json, markdown, php, python, ruby, rust, sql, swift, toml, ts, tsx, yaml); the diff's colouring is separate (highlight.js, any language it knows, skipped above 200,000 bytes).
- 'Info panel Branch picker' is a read-only label not only while watching but also whenever the branch list has not loaded or is empty; a detached HEAD shows as 'detached'; the picker shows a small spinner and is disabled while the switch runs.

Missed by the first reader:

- Terminals, what Android's differ in:
  - They are drawn by ConnectBot's termlib, where the iPhone has SwiftTerm: text held down is selected, with the library's own Copy and menu (Select All, Share, Paste), and two fingers magnify it while they are down (the size itself stays 13sp: termlib 0.4.0 lets go of the zoom with the fingers, and there is no setting for it).
  - Watched, it is drawn at the driver's rows and columns: shrunk to fit as far as 9sp, and past that larger than the screen, moved about by a drag across or down (no fling), as the web's scrolls. termlib draws a green line around a screen at a forced size, which cannot be turned off.
  - Ctrl of the key row with a key libvterm sends as CSI u (`[`, i, j, m, a capital, Tab, Esc) is turned into the control character it means (ctrlKey).
  - The top bar takes the terminal's colors, as it does not float over it; the Watching banner between them keeps the app's.
  - A terminal is kept by its screen's ViewModel: a rotation leaves it attached, and one left for another screen keeps what it drew. Its stream stops 3 seconds after its screen goes or the app leaves the front; on return it attaches again, and the replay of the recent output takes the place of what was drawn (scrollback older than the host's replay is lost then).
  - A program's query answered during that replay is answered again, as on the web and the iPhone.
  - Never run on a device or an emulator: it compiles and its unit tests pass, but the keyboard (composing input above all), selection, the watcher's forced size and its drag, the status bar's icons over a dark terminal in a light app are unchecked.
  - Handing a thread's shell to its own agent (`ui/TerminalShare.kt`, `thread/TerminalShare.kt`): the shell's top bar has Hand to Agent, Take Back, Give Back and Stop Sharing, and a banner over the terminal says who has it. Host terminals are never shared. Unrun, as the rest.
- The file screen, what Android's differs in:
  - Find has Match Case and Match Whole Word (`FileText.finds`), not the rest of the iPhone system find bar's options.
  - Edit opens the editor at the viewer's first line, its cursor on the search's line when that is on screen; Cancel brings the viewer to where the editor was. The search's mark is not drawn while editing, as on the iPhone.
  - An answer's link to a file of the host opens Files at it, at its line (`LocalOpenFile`). The host finds the paths in an answer that name files, bare or in links the agent wrote, and sends the answer back with them linked as `inaba-file:<n>` (`FindFileLinks`, through `Conversation.linkFiles`); the app only renders it. A file the host says is outside the thread's folder (`ReadFileResponse.outside`) is read-only, under a banner. The Files Markdown preview's paths are left as written. Unrun on a device.
  - Keys: Ctrl-S saves, Ctrl-F, Ctrl-G and Ctrl-Shift-G find, Ctrl-Shift-F searches from the top folder, and the Commit sheet's message takes Ctrl-Return (Commit) and Ctrl-Shift-Return (Commit & Push).
- File viewer accessibility: Android's read-only code view is read line by line ('Line N: …') and its editor is the system's text field, coloured, with the cursor's line marked and Find with Replace and Replace All over it. Both colour the languages `thread/Highlight.kt` knows, up to 200,000 characters, as the diff does; the editor's colours catch up a moment after typing stops. (Diff lines read 'Added, line N: …' when wrapped or side by side; unwrapped, where a hunk is one text scrolling sideways, TalkBack reads it whole.)

## Host settings and admin

- [S, partial] Settings lists show load failures with a retry, pull to refresh, and action failures in an alert, everywhere in host settings and admin. Needs: A shared loader for the new screens (YokeUI.kt's Loaded() went when the hosts list got its own; Unavailable and ProblemBanner are there to build it from); a snackbar or dialog for action errors.

Said wrong by the second reader:


Missed by the first reader:

- Web UI addresses reach the app only in its own scheme (`me.alex4386.inaba://hosts/…`, `…://ui/device?code=…`, `…://ui/invite/<token>`; `thread/Links.kt`), not as the server's https addresses: verified App Links need an assetlinks.json at a domain the manifest names, and each server is at its owner's own. iOS takes no https addresses either (no associated domains).
- Permission gating of what is offered: iOS shows Host Settings only with hostSettings, Sharing only to owner/manager, the Everyone choice when approving a machine only with manageHosts, rename/icon/update/restart/remove only when host.removable, Administration only to admins. Android shows Administration to administrators alone; check the others against the code.
- Accounts list details: each row also shows @username on its own line; Set Password is offered only for password (non single-sign-on) accounts and Remove never on yourself; search matches username and display name.
- Account detail details: confirmations for Turn Off Two-Step Sign-In and Sign Out Everywhere with their explanations, the notice "Every browser of this account is signed out.", permission switches disabled while a save is under way, and pull to refresh.
- An account's Hosts screen: each row's second line says Shared / "Shared, members only" / Personal; the no-access choice reads "Everyone" on an open shared host.
- Usage's chart is drawn on a Canvas (`ui/HostUsageScreen.kt` DayChart): its first and last day, its agents' colours, and a value axis at its trailing edge with a grid line at each round step (`thread/Usage.kt` axisTicks), as Swift Charts picks them; never tried on a device.
- Providers: an environment variable's row is swiped away, as on the iPhone, and has its own delete button too, as a row of fields is not plainly one to swipe; a provider's page and the new provider's form keep what was typed over a rotation by Compose's `retain` (memory, not saved state: lost if the system ends the process); the registry's SVG icons are drawn by AndroidSVG in the text's colour; a provider id is checked by a copy of `internal/rules/provider.go`'s rule until libinaba's JNI has `provider_id_check`; never tried on a device.
- Modules, MCP Servers and Instructions: Paste the Address, for a local sign-in, is a dialog over the server's editor, where the iPhone pushes a screen; the editor's Environment, Headers and Client Secret and the import's finds and ticks are kept over a rotation by `retain`, in memory, as they may hold tokens; never tried on a device, above all coming back from the sign-in's Custom Tab.
- Admin's Go to Workspace does leave Settings for the host; for someone else's host `HostWorkspace.refreshHost` finds it among every host.
- Automations: the editor and an automation's runs are pages on the list's route, where the iPhone has a sheet and a pushed screen; "Every n min" is stepped by − and + buttons (their labels, "Fewer minutes" / "More minutes", are this app's own words, as iOS's Stepper has the system's); weekdays are named in the app's language by DateFormatSymbols, joined with commas; Once is picked on Material's date picker, then its time picker; an agent's option with many choices (models) is a menu, not New Thread's page; never tried on a device.
- Administration (`ui/AdminScreens.kt`, `ui/AdminHostsScreen.kt`, `thread/Admin.kt`): Add Account is a page on Accounts' route, where the iPhone has a sheet; a member's or an account's place on a host is picked from a menu the row opens when tapped (`AccessRow`), standing for the iPhone's inline picker; a host's member is swiped away at once, and an account's host has Go to Workspace and Remove Access when held, as on the iPhone; Overview's Hosts Online also opens Hosts; a host's page finds its host by listing them all every 5 s (the server has no call for one); the CPU chart is a Canvas with a 0, 50, 100 axis; the password's least length is a copy of `internal/rules/password.go`'s until libinaba's JNI has `password_check`; never tried on a device.
- Kept in memory only, never in saved state: a new webhook's secret, a new invite link and a password made for an account are held by Compose's `retain`, so they outlive a rotation but not the process, as the MCP editor's tokens are.
- Software Update goes back to the channel the host runs (read live from GetSystemInfo, the server's copy until it answers) each time the page opens, and forgets a check's result when left, unless an update is under way (`HostUpdate.seed`, `leave`).
- A host's picture given as an http(s) address is fetched and shown, as agents' icons are (`remotePicture` in `ui/HostProvidersScreen.kt`).
- Presentation: the automation editor, Add Account, Add Provider with its form, the MCP server's editor and Import MCP Servers are pages in the list's place, where the iPhone has sheets over the list; each reads its list again when it closes after a change.
- Sharing's members and invites open their menu on a tap as well as when held; on the iPhone a tap does nothing.
