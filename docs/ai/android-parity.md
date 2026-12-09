# Yoke for Android: what the iPhone app does that it does not

An audit of 2026-12-10, of `apps/apple/InabaYoke` against `apps/android`: each line is something the iPhone app does
that the Android app lacks (missing), does in part (partial) or does another way (different), with a rough size
(S, M, L). A second reader checked each list; what it said was wrong or missed is under each area. The code is the
truth: check a line against both apps before working on it, and strike it here when it is done.

Done since the audit: the hosts list (icons, pictures, status line, online first) and a host's list (project sections, The open thread's More menu is the lists' own thread menu (`ui/ThreadActions.kt` ThreadMenu, given the conversation) with Info, Thread Settings (`ui/ThreadSheets.kt`), Hand Back Control and Give Control To; its Git entry opens the Git screen (`ui/GitScreen.kt`); its Files entry opens the Files panel (`ui/FilesScreen.kt`, `thread/ThreadFiles.kt`, `thread/FileText.kt`: browse, Recent, search, viewer, editor); its Terminal entry lists the shells beside the thread, each over the conversation (`ui/TerminalPane.kt` ShellScreen), and Open in Terminal / Back to Chat are in it; its Browser entry lists the thread browser's tabs and New Browser, and opens the browser over the conversation (`ui/BrowserScreen.kt`, `thread/Browser.kt`: the page's picture, touches and typing, the address, tabs, the page's dialogs, who has it), which also opens by itself the first time the agent uses a browser tool. In the browser, not done: a file chooser (the host has none to show), and it was never tried on a device, above all typing through a phone keyboard. Terminals are in (`ui/TerminalPane.kt`, `thread/TerminalSession.kt`, `thread/TerminalIO.kt`, `thread/Terminal.kt`): a native terminal, ConnectBot's termlib over libvterm, for a terminal-mode thread in place of its transcript (with Restart), the shells beside a thread, and the host's own (`ui/HostTerminals.kt`, `thread/HostTerminals.kt`: the Terminals section, New Terminal, rename and close), with Settings' Terminal Theme. The composer (`ui/Composer.kt`, `thread/Composer.kt`) has the model and options button with its menu and sheet, the usage meter and its sheet, the suggestion chips and hint, each queued message's menu and edit sheet, Stop turning to Force Stop, and a hardware keyboard's Return, Shift-Return and Ctrl-Return. Attachments are in (`ui/Attachments.kt`): the + menu (Camera, Choose Photo, Choose Files, Paste) in the composer and New Thread, Add Photos / Add Files on a queued message, the host's caps checked on the device (`thread/ComposerInput.kt`, a copy of `internal/rules/attachments.go` until libinaba's JNI hands them over), 'Sending 2.3 MB…', and images opening in a zoomable viewer with Share and Save. Typing / lists inaba's commands (/clear, /model, /compact) and the agent's; typing @ searches the folder's files. The transcript (`ui/ConversationRows.kt`, `ui/Markdown.kt`, `thread/ThreadText.kt`, `thread/Highlight.kt`): an answer's long-press menu (Copy, Select Text with Quote in its selection menu, Quote, Share, Fork from Here), your own message's (Copy, Rewind to Here with its confirmation), the side chat (/side) in a sheet with Open as Thread, Find in Conversation in the top bar, code coloured by language, tool rows that unfold and can be selected, workflow agents with a line each and their own transcript, the plan's and notices' colours, the question sheet and answered form as the iPhone's, and TalkBack told of Waiting for your answer, Done and a message too long. Find does not mark what it finds inside a table's cells; the colouring knows the common languages only (the list is in `thread/Highlight.kt`).
Other Threads, thread glyphs and marks, state text, sort) in `ui/WorkspaceScreen.kt`. Since then also every project's menu, the host's More menu, All Projects and a project's All Threads (`ui/ProjectsScreen.kt`); New Thread is built (`ui/NewThreadScreen.kt`, `thread/NewThread.kt`), with the host screen's New Thread button; Add Project and Project Settings with its pages are built (`ui/ProjectScreens.kt`); Host Settings, which they and the lists lead to, is built as its frame, About and Software Update (`ui/HostSettingsScreen.kt`, `thread/Amount.kt`); its Usage (`ui/HostUsageScreen.kt`, `thread/Usage.kt`) and Sharing (`ui/HostSharingScreen.kt`) are built; its Providers are built (`ui/HostProvidersScreen.kt`, `thread/Providers.kt`: the list, a provider's page, its models, and adding one from the ACP registry or by hand, as pages on one route); its Modules with the Browser, Desktop and Devices pages and the host's Instructions are built (`ui/HostModulesScreen.kt`), and its MCP Servers (`ui/HostMcpScreen.kt`, `thread/Mcp.kt`: the list, the editor, sign-in in a Custom Tab, import); its Automations are built (`ui/HostAutomationsScreen.kt`, `thread/Automations.kt`: the list, an automation's runs, the editor and the webhook's secret sheet). Administration is built for administrators, a row at the foot of Settings (`ui/AdminScreens.kt`, `ui/AdminHostsScreen.kt`, `thread/Admin.kt`: Overview, Accounts with an account's page and its hosts, every host with a host's page and Add Member, Housekeeping).

## Sign-in, hosts, app settings


Said wrong by the second reader:

- "Web UI addresses opened in the app go where they point" -- on iOS this is only RootView.onOpenURL handling whatever URL the system hands the app; apps/apple/InabaYoke/Info.plist declares no host/thread URL type I could find beyond the sign-in callback, so how a web UI address reaches the app on iOS is unverified. Android handles me.alex4386.inaba://hosts/{host}/threads/{thread} internally (from notifications) but the manifest exports only the auth-callback filter, so no link of any kind (host, project, thread, device code, invite) can be opened in the Android app from outside.

Missed by the first reader:

- Tapping a host opens only a flat list of that host's threads on Android (ThreadsScreen); the Hosts list on iOS leads to the host's workspace, and a host removed from its settings drops the window off it and re-reads the list (RootView hostRemoved). Android has no way to remove or change a host at all, so the list never reacts to one.
- Signing in and the account (`SignIn.kt`, `YokeApp.kt`, `ui/AccountScreens.kt`, `thread/Account.kt`) are in. Where they differ from the iPhone on purpose:
  - There is no sign-in with a pasted token, so the profile's "The API token you signed in with stays" footer has no case here.
  - A token's secret is copied marked sensitive. A session or token row opens its menu on a tap as well as when held.
- The rest of app Settings (`ui/YokeUI.kt` SettingsScreen, `ui/NotificationScreens.kt`, `thread/Account.kt`) is in: Devices, Channels, Muted, Language, About. Where it differs from the iPhone on purpose, or falls short:
  - Devices has the iPhone's switch at its top (on picks FCM where the build and the server have it, else the app's own connection: `Push.best`); which of Android's three ways it is stays Settings' to choose. The FCM way is disabled with the server's reason when the server does not send to the apps.
  - A phone on "From the server" is no device of the server's, so Devices has no row for it and says so, and it cannot be sent a test: that needs a server call that sends one down WatchNotifications.
  - Plain http is let through by the network security config, which cannot tell networks apart, and refused by the app's own clients for a server outside the local network (`thread/LocalNetwork.kt`, `Inaba.localOnly`): a rule of the app's own, as iOS has it from the system (NSAllowsLocalNetworking). It takes 100.64/10 for local too.
  - Notifications allowed at the system's prompt turn on by themselves once (`Push.allowed`), before Android 13 at the first thread started or message sent, as there is no prompt there.
  - This device removed in Devices stays on FCM in Settings and registers again when the app is next brought to the front; the iPhone's switch goes off.
  - The events a channel can hear (`thread/Account.kt` ChannelEvents) are a copy of `internal/rules/events.go`, held to it by `AccountTest`, until libinaba's JNI has `inaba_channel_events` (`cmd/libinaba/jni.go`, `Libinaba.kt`).
  - The app's own language row shows from Android 13, where the system has a page for it (`res/xml/locales_config.xml`); below, the app follows the phone's.
  - Third-Party Notices opens the repository's THIRD_PARTY_NOTICES.txt as the iPhone does. That file does not list the Android app's own libraries (Compose, connect-kotlin, OkHttp, protobuf-javalite, Firebase in play): they need adding to it, or a notices page in the app.
- Direction reversed, for the record: Android has things iOS does not in this area (Sign In on Another Device with a code, the Off / From the server / FCM choice, battery and live-update permission rows). They are not gaps but must survive any rewrite toward parity.

## A host's workspace

- [L, missing] The host's screen groups threads under collapsible project sections (project icon, name, pin mark, mute mark, presence avatars, working spinner), each opening by itself while one of its threads works, asks or is open, with 'No threads yet' in an empty one. Needs: ProjectService.ListProjects read alongside ListThreads; a shared workspace holder (HostWorkspace counterpart) for threads+projects+marks+snoozes+providers; collapsible section headers in LazyColumn (stickyHeader + remembered toggled map).
- [S, missing] Threads whose project is gone are listed under an 'Other Threads' section after the projects. Needs: Follows from project sections.
- [S, different] Archived threads and archived projects are left out of the host's threads list (found again under All Projects). Needs: Filter on isArchived / project.archived.
- [S, missing] Pinned threads come first inside their project, pinned projects come first, and a 'Sort Projects' picker (Most Recent / Name / Date Added) in the More menu orders the rest, remembered on the device. Needs: Port newest/pinnedFirst/sortProjects (locale-aware name compare via Collator); a Store pref for projectSort.
- [S, missing] Each thread row shows a leading glyph for what it is: spinner while working, blue question mark when it asks, red exclamation when failed, terminal icon for terminal threads, chat bubble otherwise. Needs: Material icons + a small LoadingIndicator in ListItem leadingContent; isWorking/hasFailed already in thread/ThreadMeta.kt:19-23.
- [S, partial] Each thread row's second line says its state in words (Needs you in blue, the agent's activity or Working…, 'Waiting: X and N more…', 'N background agents', Failed in red, In the terminal, Done, Not started) followed by '· agent name' (or the project name in mixed lists), with the relative time on the title line. Needs: Use Host.Thread.state; ListProviders for agent display names.
- [S, missing] Project icons everywhere a project is named: its picture (a data: URL) or its initial in white on a colour derived from its id, in a rounded square. Needs: Decode base64 data URL to a Bitmap (cached); the same stable id→colour function as iOS/web (Color.stable) so colours match across clients.
- [S, missing] The model picker is its own searchable page with descriptions, a checkmark on the chosen one, starring favourites (swipe or long-press), and a Favorites Only filter with a 'No Favorites' empty state; favourites are kept on the device. Needs: A Store pref for favourite models; a list screen with search.
- [S, partial] Project Settings ▸ Instructions, and the host's: an instruction is written in a plain text field; the iPhone writes it in its files' editor, which colours Markdown. Needs: the files' code editor on Android (another area).
- [S, missing] After ending the thread you were on from the list, the selection clears; after forking, the fork opens; after adding a project, New Thread opens in it — the list actions chain into the next screen. Needs: Navigation callbacks once the actions exist.

Said wrong by the second reader:

- CAVEAT for every 'Android already has it' entry below: it is true only of the UNCOMMITTED working tree (apps/android/.../ui/WorkspaceScreen.kt is untracked, with ThreadMeta.kt, Store.kt, YokeUI.kt, strings.xml modified by another session while I was reading; snapshot about 00:23 KST). In the last commit the host screen is still the flat ThreadsScreen, so against HEAD these entries are real gaps.
- Entry 1 (collapsible project sections) is done on Android but for one thing a single-pane phone has no use for: auto-open for the thread that is open.
- Entry 2 ('Other Threads' section) - Android now has it (Workspace.other, R.string.other_threads).
- Entry 3 (archived threads and archived projects left out of the host list) - Android now does this (Workspace.of in thread/ThreadMeta.kt), and they are found again under All Projects.
- Entry 4 (pinned threads first, pinned projects first, Sort Projects Most Recent / Name / Date Added, remembered on device) - Android now has it (sortProjects, pinnedFirst, HostMenu, Store.projectSort).
- Entry 5 (leading glyph: spinner / blue question mark / red exclamation / terminal / chat bubble) - Android now has it (ThreadGlyph in WorkspaceScreen.kt).
- Entry 6 (second line: state in words, coloured Needs you / Failed, '· agent name', relative time) - Android has it (ThreadRow + stateText), with the project's name in place of the agent's in search results. The time sits in the trailing slot rather than on the title line.
- Entry 15 (project icons: picture from data: URL or white initial on id-derived colour in a rounded square) - Android now has it (ProjectIcon + stableHue + picture()), on the section header and in All Projects.
- 'Muted by Project': iOS leaves the item out of a row's long-press menu (inContextMenu) and dims it in the open thread's More menu; Android's row menu dims it. The row's muted bell is only for the thread's own snooze (snoozes.thread), not its project's, on both.
- Entry 14 is imprecise about iOS: the project header's long-press menu does not appear on iPhone (the code comment says a collapsible section header gives none there), which is why the More (…) button exists. Android has both the button and the long-press.
- Entry 19 detail: on iPhone the agent options do not include 'Start in Its Terminal' (hidden when userInterfaceIdiom == .phone), so a phone port needs only the terminal-only-agent case in entry 23.

Missed by the first reader:

- Long-press menu leaves out what cannot be done now: Fork Thread hidden while the thread works or another fork is under way; 'Bring In from Agent's Session' only for chat threads that have an agent session id; 'Agent's Session ID' copy only when there is one; the Project submenu only when the thread's project still exists.
- End confirmation names the thread by its agent when it has no title, with buttons 'End Thread' / 'Keep It'; the rename dialog is pre-filled with the current title.
- Thread row accessibility: at accessibility text sizes the date and avatars drop under the title on iOS; not on Android.
- New Thread: Command-Return on a hardware keyboard starts the thread on the iPhone and iPad; Android has no such shortcut.
- Model picker: search matches the model's name or its id; picking one returns to the form; the row shows a yellow star for favourites; the model row in the form shows the chosen model's name.
- The first load shows a spinner until BOTH threads and projects are in; Android's empty state is a single 'No threads' line with no icon, no explanation and no Add Project button, and its load failure is one red line with no host name, no offline/unreachable distinction and no Try Again button.
- Update alert details: shown only while the host is online and the app is in front; asked again right after host settings close; a host too old to check tells nothing.
- The host list refresh also feeds the Live Activities (LiveActivities.update per read, resume after a failed read) and starting a thread starts one at once - on Android check that the Live Update is started from New Thread and kept in step from the list, not only from WatchService.
- Host Settings opened from this screen can open a thread (onOpenThread) and returns to the list with it selected.

## The conversation


Said wrong by the second reader:


Missed by the first reader:

- Text in a fenced code block inside an agent's answer is selected by a long press on iOS; on Android a long press there is the answer's menu, whose Select Text gives the whole answer to select from. Code in plans, work logs and tool rows, and the raw-event row, are selectable in place.
- Not checked: BrowserPane.swift and TerminalPane.swift were only searched for their controls, not read line by line; the Git, Files and Changes views behind the panels are outside the files named and were not read. No devices or desktop pane exists in the iOS conversation (Panel has changes, git, files, info, browser, side only).

## Files, Git, terminals

- [S, partial] Non-text files: a picture opens in the page with zoom (`ui/FilesScreen.kt`, whole through the raw route when over 1 MiB); PDFs, video, audio and office documents show their name and size with Open, which hands them to another app (FileProvider, ACTION_VIEW; the share sheet when none takes it), where the iPhone previews them inside the page with Quick Look. Needs: PdfRenderer for PDFs in the page, if that matters.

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
- Image thumbnails: while loading, a spinner in a 140pt rounded square; on failure iOS shows the name in red with an error icon inline (Android has this); iOS scales the thumbnail side with the text size setting, Android's is fixed at 140dp. Android thumbnails are not tappable at all (already in the list) and have no click affordance.
- File viewer accessibility: Android's read-only code view is read line by line ('Line N: …') and its editor is the system's text field. Unlike the iPhone's, the editor has no colouring and no Find, and Find works only while reading; the viewer colours the languages `thread/Highlight.kt` knows, up to 200,000 characters. (Diff lines read 'Added, line N: …' when wrapped or side by side; unwrapped, where a hunk is one text scrolling sideways, TalkBack reads it whole.)

## Host settings and admin

- [S, partial] About's Connection row says Offline or "Going through the server" only: the Android app has no connection straight to a host (iOS Inaba.isDirect), so "Connected straight to the host" is never said. Needs: the direct transport, a feature of its own.
- [S, partial] Settings lists show load failures with a retry, pull to refresh, and action failures in an alert, everywhere in host settings and admin. Needs: A shared loader for the new screens (YokeUI.kt's Loaded() went when the hosts list got its own; Unavailable and ProblemBanner are there to build it from); a snackbar or dialog for action errors.

Said wrong by the second reader:


Missed by the first reader:

- Web UI addresses reach the app only in its own scheme (`me.alex4386.inaba://hosts/…`, `…://ui/device?code=…`, `…://ui/invite/<token>`; `thread/Links.kt`), not as the server's https addresses: verified App Links need an assetlinks.json at a domain the manifest names, and each server is at its owner's own. iOS takes no https addresses either (no associated domains).
- Permission gating of what is offered: iOS shows Host Settings only with hostSettings, Sharing only to owner/manager, the Everyone choice when approving a machine only with manageHosts, rename/icon/update/restart/remove only when host.removable, Administration only to admins. Android shows Administration to administrators alone; check the others against the code.
- Accounts list details: each row also shows @username on its own line; Set Password is offered only for password (non single-sign-on) accounts and Remove never on yourself; search matches username and display name.
- Account detail details: confirmations for Turn Off Two-Step Sign-In and Sign Out Everywhere with their explanations, the notice "Every browser of this account is signed out.", permission switches disabled while a save is under way, and pull to refresh.
- An account's Hosts screen: each row's second line says Shared / "Shared, members only" / Personal; the no-access choice reads "Everyone" on an open shared host.
- Usage's chart is drawn on a Canvas (`ui/HostUsageScreen.kt` DayChart): it names its first and last day and its agents' colours, but has no value axis or grid lines as Swift Charts draws; never tried on a device.
- Providers: an environment variable's row is taken out by its own delete button, where the iPhone swipes it away; a provider's page and the new provider's form lose what was typed when the phone is turned; the registry's SVG icons are drawn by AndroidSVG in the text's colour; a provider id is checked by a copy of `internal/rules/provider.go`'s rule until libinaba's JNI has `provider_id_check`; never tried on a device.
- Modules, MCP Servers and Instructions: Paste the Address, for a local sign-in, is a dialog over the server's editor, where the iPhone pushes a screen; the import's ticks are lost when the phone is turned; never tried on a device, above all coming back from the sign-in's Custom Tab.
- Admin's Go to Workspace does leave Settings for the host; for someone else's host `HostWorkspace.refreshHost` finds it among every host.
- Automations: the editor and an automation's runs are pages on the list's route, where the iPhone has a sheet and a pushed screen; "Every n min" is stepped by − and + buttons (their labels, "Fewer minutes" / "More minutes", are this app's own words, as iOS's Stepper has the system's); weekdays are named by the phone's locale, joined with commas; Once is picked on Material's date picker, then its time picker; an agent's option with many choices (models) is a menu, not New Thread's page; never tried on a device.
- Administration (`ui/AdminScreens.kt`, `ui/AdminHostsScreen.kt`, `thread/Admin.kt`): Add Account is a page on Accounts' route, where the iPhone has a sheet; a member's or an account's place on a host is picked from the menu its row opens when tapped, which also has Remove Access and Go to Workspace; Remove Access on a host's member asks first, where the iPhone takes it away at the swipe; Overview's Hosts Online also opens Hosts; a host's page finds its host by listing them all every 5 s (the server has no call for one); the CPU chart is a Canvas with no axis; the password's least length is a copy of `internal/rules/password.go`'s until libinaba's JNI has `password_check`; never tried on a device.
