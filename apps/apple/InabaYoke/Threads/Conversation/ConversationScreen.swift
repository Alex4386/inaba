import InabaAPI
import InabaUI
import SwiftUI

/// What shows beside the conversation: an inspector column on iPad and the Mac, a sheet on iPhone.
enum Panel: Hashable {
    /// The changes of the folder: uncommitted with both empty, or one turn's.
    case changes(from: String, to: String)
    case git
    case files
    /// Files, opened at a file a link in the conversation names.
    case file(FileLink)
    case info
    /// The thread's browser on the host.
    case browser
    /// The thread's desktop on the host: the host's screen, or the headless one the thread shares.
    case desktop
    /// The host's simulators and emulators.
    case devices
    /// A side chat: a fork made by /side, followed beside the thread it came from. Its title says which.
    case side(Inaba_V1_Thread)
}

/// Opens a panel beside the conversation, from anywhere in it.
struct OpenPanel: Equatable {
    var go: (Panel) -> Void = { _ in }
    func callAsFunction(_ panel: Panel) { go(panel) }

    // Made anew at each drawing of the screen, it opens the same screen's panel: as unchanged, so what reads it, the
    // More menu, is not drawn again for it, which closed the submenu open in it.
    static func == (_: Self, _: Self) -> Bool { true }
}

extension EnvironmentValues {
    @Entry var openPanel = OpenPanel()
    /// Someone else drives the open thread: what would change it is off, as the host would refuse it.
    @Entry var watching = false
    /// Counts a file's text showing in the panel, 1 as it shows and -1 as it goes.
    @Entry var codeShown: (Int) -> Void = { _ in }
}

extension View {
    /// What went wrong with something done in the thread. Each sheet over the screen carries it too, as an alert
    /// cannot show from under a sheet.
    func problemAlert(_ conversation: Conversation) -> some View {
        alert("Something Went Wrong", isPresented: Binding(get: { conversation.problem != nil }, set: { if !$0 { conversation.problem = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(verbatim: conversation.problem ?? "")
        }
    }
}

/// Where a thread screen's inspector column goes: on the NavigationStack that holds the screen, not inside it, where
/// the column hung under the stack's bar and its title ("Info") and bottom toolbar (the browser's) took the screen's.
@Observable final class InspectorSlot {
    var shown = false
    var view = AnyView(EmptyView())
}

extension View {
    /// Gives the thread screen in this NavigationStack its inspector column here, outside the stack.
    func threadInspector() -> some View { modifier(InspectorHost()) }
}

private struct InspectorHost: ViewModifier {
    @State private var slot = InspectorSlot()
    func body(content: Content) -> some View {
        content
            .inspector(isPresented: Binding(get: { slot.shown }, set: { slot.shown = $0 })) { slot.view }
            .environment(slot)
    }
}

/// The open thread's screen: its header, the conversation and the composer, and what opens from them.
struct ConversationScreen: View {
    @Bindable var conversation: Conversation
    /// The panel of the screen this one is shown in, as a side chat: its panels, and a /side typed in it, open
    /// there in place of the side chat, as on the web, not in an inspector inside the inspector.
    var parent: OpenPanel? = nil
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.colorScheme) private var colorScheme
    @Environment(Session.self) private var session
    @Environment(\.supportsMultipleWindows) private var supportsMultipleWindows
    @Environment(InspectorSlot.self) private var slot: InspectorSlot?
    @State private var panel: Panel?
    @State private var renaming: Inaba_V1_Thread?
    @State private var ending: Inaba_V1_Thread?
    @State private var settings = false
    @State private var taking = false
    /// The thread's project's settings, opened from its More menu.
    @State private var projectSettings: Inaba_V1_Project?
    @State private var finding = false
    /// Files' texts showing in the panel; a count, as a link pushes one file over another.
    @State private var codeShown = 0
    @State private var page: WebPage?
    /// Whether a side chat drives its fork, by its own heartbeat; nil until presence says.
    @State private var sideDrives: Bool?
    /// The browser opened by itself this visit, as the agent began to use it: once, so one closed on purpose stays closed.
    @State private var browserShown = false

    /// The seat of this thread, once presence has said; a side chat's fork is not the window's thread, and has none.
    private var seat: HostWorkspace.Seat? { conversation.workspace.seat.flatMap { $0.thread == conversation.id ? $0 : nil } }
    /// Whether this screen drives its thread: by the window's seat, or a side chat by its own; nil until presence says.
    private var drives: Bool? { parent == nil ? seat?.mine : sideDrives }
    private var watching: Bool { drives == false }

    var body: some View {
        content
            .topBanner {
                if let seat, !seat.mine { watchingBanner(seat) }
                // The list's copy is shown, but the host keeps failing to say more.
                if !conversation.fresh, conversation.failures > 1, let error = conversation.loadError {
                    HStack {
                        Label { Text(verbatim: error) } icon: { Image(systemName: "exclamationmark.triangle.fill") }
                            .font(.footnote)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        // Bordered, not glass: it sits on the banner's own glass.
                        Button("Try Again") { conversation.retry() }.buttonStyle(.bordered).buttonBorderShape(.capsule).controlSize(.small)
                    }
                    .padding(.horizontal, 14)
                    .padding(.vertical, 8)
                    .glass(in: .rect(cornerRadius: 12))
                    .padding(.horizontal)
                    .padding(.top, 4)
                }
            }
            .navigationTitle(Text(verbatim: conversation.name))
            // What the thread is doing changes at each event: read by a view of its own, so the screen is not drawn again.
            .background { LiveSubtitle(conversation: conversation) }
            // Light on the terminal's dark screen, which the bar floats over, as the host's terminals have it.
            .toolbarColorScheme(conversation.steady.mode == .terminal ? .dark : nil, for: .navigationBar)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { toolbar }
            .background { moreMenu }
            // Not in a terminal, which is not the transcript; switching modes builds the screen again anyway.
            .modifier(FindField(conversation: conversation, finding: $finding, enabled: conversation.steady.mode != .terminal))
            // A column beside the conversation where there is room; on iPhone a sheet of its own, as the inspector's
            // sheet there hangs its toolbar on the screen behind it, leaving the panel with no bar and no Done.
            // Shown too by the system's View › Show Inspector (⌥⌘I), which opens the thread's info.
            // Empty on iPhone: there the inspector, never shown, still builds its content into the screen, and a second
            // panel with its own search (Files) took the screen's search, leaving Find drawn under the bar once it closed.
            // Here only where no stack outside holds it (hosted): a side chat's opens in its parent's anyway.
            .inspector(isPresented: Binding(get: { !hosted && panel != nil && sizeClass != .compact }, set: { panel = $0 ? panel ?? .info : nil })) {
                if sizeClass != .compact, !hosted { panelStack.inspectorColumnWidth(min: 320, ideal: 440, max: 960) }
            }
            .sheet(isPresented: Binding(get: { panel != nil && sizeClass == .compact }, set: { if !$0 { panel = nil } })) {
                panelStack
            }
            .confirmationDialog("Open this thread in the terminal?", isPresented: $conversation.confirmingTerminal, titleVisibility: .visible) {
                Button("Open in Terminal") { Task { await conversation.setMode(.terminal) } }
                Button("Stay in Chat", role: .cancel) {}
            } message: {
                Text("The agent restarts on the same conversation. Anything only its current process holds, such as MCP servers started during this session, is lost. Chat controls stay off until you switch back.")
            }
            .sheet(isPresented: $settings) { ThreadSettingsView().environment(conversation) }
            .sheet(isPresented: Binding(get: { projectSettings != nil }, set: { if !$0 { projectSettings = nil } })) {
                if let p = projectSettings {
                    SheetStack { ProjectSettingsView(host: conversation.host, workspace: conversation.workspace, project: p) }.environment(session)
                }
            }
            // Here rather than on the options button, which is not drawn when there is nothing to pick, so /model always opens it.
            .sheet(isPresented: $conversation.showingOptions) { OptionsSheet().environment(conversation) }
            .modifier(ShellSheet.Presenting(conversation: conversation, watching: watching))
            .sheet(item: $page) { SafariView(url: $0.url).ignoresSafeArea() }
            .problemAlert(conversation)
            .modifier(ThreadDialogs(renaming: $renaming, ending: $ending,
                                    rename: { _, title in Task { await conversation.rename(title) } },
                                    end: { _ in Task { await conversation.end() } }))
            .environment(\.openPanel, parent ?? OpenPanel { panel = $0 })
            .environment(\.watching, watching)
            .onAppear {
                conversation.side = { [parent] fork in if let parent { parent(.side(fork)) } else { panel = .side(fork) } }
                conversation.openFile = { [parent] f in
                    (parent ?? OpenPanel { panel = $0 })(.file(FileLink(path: f.path, line: f.line > 0 ? Int(f.line) : nil, folder: f.folder)))
                }
            }
            .environment(\.findQuery, finding ? conversation.findQuery : "")
            .environment(\.fileLinks, conversation)
            .environment(\.openURL, OpenURLAction { url in
                #if targetEnvironment(macCatalyst)
                return .systemAction
                #else
                guard FormSchema.webURL(url.absoluteString) != nil else { return .systemAction }
                page = WebPage(url: url)
                return .handled
                #endif
            })
            // The Find menu follows the main conversation: a side chat does not set them at all, as which of two
            // scene values wins is not defined. While a file's text shows in the panel, they step aside: the system's
            // Find items, which take the same keys, act on the text that has the focus.
            .environment(\.codeShown) { codeShown += $0 }
            .background {
                // The Thread menu follows the main conversation too, as its More menu.
                if parent == nil {
                    Color.clear
                        .windowCommand(\.threadMenu) { AnyView(menuBarThreadMenu) }
                        .windowCommand(\.threadOptions, conversation.steady.mode != .terminal ? { conversation.showingOptions = true } : nil)
                }
                if parent == nil, conversation.steady.mode != .terminal, codeShown == 0 {
                    Color.clear
                        .windowCommand(\.findInConversation) { finding = true }
                        .windowCommand(\.findStep, finding && conversation.findHits.contains { $0.count > 0 } ? { conversation.findStep($0) } : nil)
                }
            }
            .onChange(of: scenePhase, initial: true) { was, phase in
                conversation.active = phase == .active
                // Leaving for the Home Screen while the agent works: it goes on in the Dynamic Island. Asked as yoke goes
                // inactive, while it may still start one; in the background it may not. Only on the way out: coming back
                // it passes inactive too, with the thread as read before it left, working though its turn has ended.
                if was == .active, phase == .inactive, parent == nil {
                    LiveActivities.carry(host: conversation.host, thread: conversation.thread, title: conversation.name)
                }
            }
            .onChange(of: panel, initial: true) { _, panel in
                if case .side? = panel { conversation.covered = true } else { conversation.covered = false }
            }
            .onChange(of: InspectorState(panel: panel, wide: sizeClass != .compact, watching: watching), initial: true) { _, now in
                guard hosted, let slot else { return }
                slot.view = AnyView(hostedPanel)
                slot.shown = now.panel != nil && now.wide
            }
            // Closed by the system (dragged shut, the window narrowed): no panel.
            .onChange(of: slot?.shown) { _, shown in if hosted, shown == false { panel = nil } }
            .onDisappear { if hosted { slot?.shown = false } }
            .task(id: parent == nil ? "" : conversation.id) { if parent != nil { await holdSideSeat() } }
            .task(id: conversation.busy || !conversation.steady.backgroundTasks.isEmpty) { await conversation.followAgentGroups(working: conversation.busy || !conversation.steady.backgroundTasks.isEmpty) }
            .onChange(of: finding) { _, now in if !now { conversation.findQuery = "" } }
            // The agent's browser is seen once it uses it, by the driver, as on the web (Thread.tsx showBrowser); and
            // when this screen becomes the driver after the host said so, as presence can answer after the browser does.
            .onChange(of: conversation.agentBrowsed) { showAgentBrowser() }
            .onChange(of: drives) { if conversation.agentBrowsed > 0 { showAgentBrowser() } }
    }

    private func showAgentBrowser() {
        guard parent == nil, drives == true, !browserShown, panel != .browser else { return }
        browserShown = true
        panel = .browser
    }

    @ViewBuilder private var content: some View {
        if conversation.steady.mode == .terminal {
            if conversation.switching {
                // Its end, as the host closes it for the switch, is no exit to report.
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                // Until presence says who drives, the terminal watches, so it does not size one someone else drives,
                // as the web's attaches with no size until then.
                TerminalPane(io: .thread(conversation.terminals, conversation.id), watching: drives != true) { conversation.terminalExited = true }
                    .id(conversation.terminalRun)
                    // A watcher takes a clean end as the exit without asking the host, as asking sizes the terminal;
                    // taking over, it attaches again, which asks, rather than offer to restart a process that may run.
                    .onChange(of: drives) { _, now in
                        if now == true, conversation.terminalExited { conversation.attachTerminal() }
                    }
            }
        } else {
            Transcript()
                .overlay(alignment: .bottomTrailing) { JumpToLatest(inLine: false, status: parent == nil && !finding) }
                // Not while finding: the search field takes the bottom, and the composer would sit over it.
                .bottomBar {
                    if !finding {
                        VStack(spacing: 0) {
                            // Not disabled for a watcher, who sees the running agents panel too. None in a side chat,
                            // whose panels open the parent thread's, which lists the parent's tasks.
                            if parent == nil { BackgroundTasksChip() }
                            Composer().disabled(watching)
                        }
                    }
                }
        }
    }

    @ToolbarContentBuilder private var toolbar: some ToolbarContent {
        // From iOS 26 the system's title and subtitle say it (Subtitle); before, a header of two lines, light on the
        // terminal's dark screen, which the bar floats over.
        if #unavailable(iOS 26) {
            ToolbarItem(placement: .principal) { header.environment(\.colorScheme, conversation.steady.mode == .terminal ? .dark : colorScheme) }
        }
        // Groups of their own, each in its own glass, as the system groups related items: finding, the terminal's
        // restart, the changes, and the screen's own buttons.
        if finding {
            ToolbarItemGroup(placement: .primaryAction) {
                let total = conversation.findHits.reduce(0) { $0 + $1.count }
                let at = total == 0 ? 0 : min(conversation.findIndex, total - 1) + 1
                Text(verbatim: "\(at)/\(total)")
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
                    .accessibilityLabel(Text("Match \(at) of \(total)"))
                Button("Previous Match", systemImage: "chevron.up") { conversation.findStep(-1) }
                    .disabled(total == 0)
                Button("Next Match", systemImage: "chevron.down") { conversation.findStep(1) }
                    .disabled(total == 0)
            }
            toolbarGap(.primaryAction)
        }
        if conversation.steady.mode == .terminal, conversation.terminalExited, !conversation.switching {
            ToolbarItem(placement: .primaryAction) {
                Button("Restart", systemImage: "arrow.clockwise") { Task { await conversation.setMode(.terminal) } }
                    .disabled(watching)
            }
            toolbarGap(.primaryAction)
        }
        // A side chat shares its thread's folder, whose badge is already in the main toolbar. The badge is not
        // drawn outside a repository, so it leaves no gap there.
        if parent == nil, conversation.git?.repository == true {
            ToolbarItem(placement: .primaryAction) {
                GitStatusBadge(host: conversation.host, threadID: conversation.id, status: conversation.git, reload: conversation.gitReads) {
                    panel = panel == .changes(from: "", to: "") ? nil : .changes(from: "", to: "")
                }
            }
            toolbarGap(.primaryAction)
        }
        // Not on the Mac, where the search field sits in the toolbar by itself, and this button, turned into a toolbar
        // item without a title, makes AppKit throw as the thread opens. Asked at run time: left out by #if, the Mac's
        // archive fails to link (ToolbarContentBuilder.buildLimitedAvailability's opaque type).
        if #available(iOS 26, *), conversation.steady.mode != .terminal, !ProcessInfo.processInfo.isMacCatalystApp {
            DefaultToolbarItem(kind: .search, placement: .topBarTrailing)
            toolbarGap(.primaryAction)
        }
        ToolbarItemGroup(placement: .primaryAction) {
            // Before iOS 26 the search waits in a drawer under the bar, and this opens it; from iOS 26 the system's
            // own search button (below) is the way in. Nothing to find in a terminal, which is not the transcript.
            if #unavailable(iOS 26), conversation.steady.mode != .terminal {
                Button("Find in Conversation", systemImage: "magnifyingglass") { finding = true }
            }
            if sizeClass != .compact, parent == nil {
                Button(panel == nil ? "Show Inspector" : "Hide Inspector", systemImage: "sidebar.trailing") { panel = panel == nil ? .info : nil }
            }
        }
    }

    /// The More menu, in a toolbar of its own on a view drawn again only when what the menu shows changes: in the
    /// screen's toolbar, which a running turn's every event draws again, it closed the submenu open in it.
    private var moreMenu: some View {
        // The thread read here, not in the menu.
        let thread = conversation.steady
        return MoreMenu(shown: .init(thread)) {
            ThreadMenu(workspace: conversation.workspace, thread: thread,
                       rename: { renaming = thread }, end: { ending = thread },
                       onOpen: conversation.open, conversation: conversation, settings: { settings = true },
                       onProjectSettings: conversation.host.may(.manageProjects) ? { projectSettings = $0 } : nil)
        }
        .equatable()
    }

    /// The thread's menu in the menu bar's Thread menu, given what it reads from this screen's environment, which the
    /// menu bar does not have.
    private var menuBarThreadMenu: some View {
        ThreadMenu(workspace: conversation.workspace, thread: conversation.steady,
                   rename: { renaming = conversation.thread }, end: { ending = conversation.thread },
                   onOpen: conversation.open, conversation: conversation, settings: { settings = true },
                   onProjectSettings: conversation.host.may(.manageProjects) ? { projectSettings = $0 } : nil)
            .environment(\.openPanel, OpenPanel { panel = $0 })
            .environment(\.watching, watching)
            .environment(session)
    }

    /// A side chat holds its fork's seat under a client id of its own, as the web's side pane does, and lets it go
    /// once closed, so someone alone on the fork takes it without waiting for presence to forget the pane.
    private func holdSideSeat() async {
        let (workspace, fork) = (conversation.workspace, conversation.id)
        sideDrives = nil
        repeat {
            let now = await workspace.sideSeat(fork: fork)
            if let now, !Task.isCancelled { sideDrives = now }
            try? await Task.sleep(for: .seconds(10))
        } while !Task.isCancelled
        Task { await workspace.sideSeat(fork: fork, release: true) }
    }

    /// Who drives the thread instead, and the way in when there is one: a free seat, or one's own other tab or app;
    /// another user's, only for an administrator (or the owner, where the host's settings let them).
    private func watchingBanner(_ seat: HostWorkspace.Seat) -> some View {
        HStack {
            // Not a Label: it puts the icon on the first line, not beside a wrapped message's middle.
            HStack {
                Image(systemName: "eye")
                Text(!seat.taken ? "No one is in control. You're watching." : seat.byAnotherUser ? "In use by another user." : "In use in another tab or app.")
            }
            .font(.footnote)
            .frame(maxWidth: .infinity, alignment: .leading)
            // Or admin: a server older than takes_seats leaves it false, yet still lets administrators.
            if seat.mayTake(takesSeats: conversation.host.takesSeats || session.user?.admin == true) {
                // Filled, not glass: it sits on the banner's own glass, where a bordered one's edge was lost.
                Button {
                    taking = true
                    Task {
                        if await !conversation.workspace.askSeat(.take) { conversation.problem = String(localized: "Couldn't take control; someone else has it.") }
                        taking = false
                    }
                } label: {
                    HStack(spacing: 6) {
                        if taking { ProgressView().controlSize(.mini) }
                        Text(seat.taken ? "Take Over" : "Take Control")
                    }
                }
                .buttonStyle(.borderedProminent).buttonBorderShape(.capsule).controlSize(.small)
                // Held while the seat is asked for, so a second tap does not ask again.
                .disabled(taking)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .glass(in: .rect(cornerRadius: 12))
        .padding(.horizontal)
        .padding(.top, 4)
    }

    private var header: some View {
        VStack(spacing: 0) {
            HStack(spacing: 5) {
                if conversation.working {
                    ProgressView().controlSize(.mini)
                } else if conversation.failed {
                    Image(systemName: "exclamationmark.circle.fill").foregroundStyle(.red).imageScale(.small)
                }
                // The thread open is the one whose long title scrolls (its row beside it too); other rows and the Live Activity cut theirs.
                MarqueeText(text: conversation.name, font: .headline)
            }
            Text(verbatim: subtitle)
                .font(.caption)
                .foregroundStyle(conversation.failed ? .red : .secondary)
                .lineLimit(1)
        }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }

    /// The project, and what the thread is doing now or how it was left.
    private var subtitle: String { Self.subtitle(conversation) }

    static func subtitle(_ conversation: Conversation) -> String {
        [conversation.project?.name, state(conversation)].compactMap { $0 }.joined(separator: " · ")
    }

    /// One line on what the thread is doing now, or how it was left.
    private static func state(_ conversation: Conversation) -> String {
        switch conversation.thread.state {
        case .asks: String(localized: "Waiting for your answer")
        case .working(let what): what.isEmpty ? String(localized: "Working…") : what
        case .waiting(let what, let more): more > 0 ? String(localized: "Waiting: \(what) and \(more) more…") : String(localized: "Waiting: \(what)…")
        case .background(let n): String(localized: "\(n) background tasks running…")
        case .failed: String(localized: "Failed")
        case .inTerminal: String(localized: "In the terminal")
        case .done: String(localized: "Done")
        case .notStarted: String(localized: "Not started")
        }
    }

    /// The stack outside gives this screen its inspector (threadInspector), not a side chat, whose panels go to its parent.
    private var hosted: Bool { slot != nil && parent == nil }

    /// What the hosted inspector shows: the panel, with what it read from this screen's environment, as it is drawn
    /// outside it.
    private var hostedPanel: some View {
        panelStack.inspectorColumnWidth(min: 320, ideal: 440, max: 960)
            .environment(\.openPanel, OpenPanel { panel = $0 })
            .environment(\.watching, watching)
            .environment(session)
    }

    private struct InspectorState: Equatable {
        let panel: Panel?
        let wide: Bool
        let watching: Bool
    }

    private var panelStack: some View {
        NavigationStack {
            panelContent
                .toolbar {
                    // The panel in a window of its own, beside this one, where windows can be had (iPad, the Mac).
                    if supportsMultipleWindows, let link = PaneLink(host: conversation.host.id, thread: conversation.id, panel: panel) {
                        ToolbarItem(placement: .primaryAction) {
                            OpenWindowButton(id: "pane", value: link)
                        }
                    }
                    if case .side(let fork) = panel {
                        ToolbarItem(placement: .cancellationAction) {
                            Button("Open as Thread", systemImage: "arrow.up.forward.square") { conversation.open(fork.id) }
                        }
                    }
                    // Only in the sheet; as a column it closes by the toolbar's inspector button.
                    if sizeClass == .compact {
                        ToolbarItem(placement: .close) { CloseButton { panel = nil } }
                    }
                }
        }
        .problemAlert(conversation)
        // Given, not inherited, as with the sheets above: on the Mac the inspector column is hosted apart from the
        // screen, and a redraw there must not depend on the environment reaching it.
        .environment(conversation)
    }

    @ViewBuilder private var panelContent: some View {
        let host = conversation.host
        switch panel {
        case .changes(let from, let to):
            ChangesView(host: host, threadID: conversation.id, from: from, to: to, turns: conversation.log.turnChanges, readOnly: watching, reload: conversation.gitReads)
        case .git: GitView(host: host, threadID: conversation.id, readOnly: watching, reload: conversation.gitReads)
        case .files: FilesView(host: host, folder: .thread(conversation.id), readOnly: watching)
        case .file(let link): FilesView(host: host, folder: .thread(conversation.id), readOnly: watching, opening: link)
        case .info: ThreadInfoView()
        // Until presence says who drives, it watches, as the terminal does.
        case .browser:
            BrowserPane(browser: conversation.browser, threadID: conversation.id, driving: drives == true, report: conversation.report,
                        tab: conversation.browserTab, picked: { conversation.browserTab = nil }, pages: { if $0 != conversation.browserPages { conversation.browserPages = $0 } },
                        listed: conversation.browserListed)
                // Whose the thread is, over the page as over the conversation: without it nothing said why taps did nothing.
                .safeAreaInset(edge: .top) { if let seat, !seat.mine { watchingBanner(seat) } }
        // Until presence says who drives, they watch, as the browser does.
        case .desktop:
            DesktopPane(host: conversation.hostAPI, threadID: conversation.id, driving: drives == true, report: conversation.report)
                .safeAreaInset(edge: .top) { if let seat, !seat.mine { watchingBanner(seat) } }
        case .devices:
            DevicesPane(host: conversation.hostAPI, threadID: conversation.id, driving: drives == true, report: conversation.report)
                .safeAreaInset(edge: .top) { if let seat, !seat.mine { watchingBanner(seat) } }
        case .side(let fork):
            ThreadView(host: host, workspace: conversation.workspace, thread: fork, onOpen: conversation.open, onEnded: { panel = nil },
                       parent: OpenPanel { panel = $0 })
        case nil: EmptyView()
        }
    }
}

extension View {
    /// Controls along the bottom, as the composer: over the content, which scrolls under them with the system's edge
    /// effect, where the system has Liquid Glass; on a bar of their own before.
    @ViewBuilder func bottomBar(@ViewBuilder _ composer: () -> some View) -> some View {
        if #available(iOS 26, macCatalyst 26, *) {
            safeAreaBar(edge: .bottom, spacing: 0, content: composer)
        } else {
            safeAreaInset(edge: .bottom, spacing: 0) { composer().background(.bar) }
        }
    }

    /// A banner along the top, over the content with the system's edge effect where it has Liquid Glass.
    @ViewBuilder func topBanner(@ViewBuilder _ banner: () -> some View) -> some View {
        if #available(iOS 26, macCatalyst 26, *) {
            safeAreaBar(edge: .top, spacing: 0, content: banner)
        } else {
            safeAreaInset(edge: .top, spacing: 0, content: banner)
        }
    }
}

/// Find in Conversation's field, always there so the screen keeps its shape. From iOS 26 the system minimizes it to a
/// search button in the toolbar, which opens the field; before, it waits in a drawer under the navigation bar.
private struct FindField: ViewModifier {
    @Bindable var conversation: Conversation
    @Binding var finding: Bool
    let enabled: Bool

    func body(content: Content) -> some View {
        if !enabled {
            content
        } else if #available(iOS 26, *) {
            content
                .searchable(text: $conversation.findQuery, isPresented: $finding, prompt: Text("Find in Conversation"))
                .searchToolbarBehavior(.minimize)
                // The bar stays while finding, as it holds the match count, Previous and Next Match, and More;
                // by default the system hides it for as long as the search is presented.
                .searchPresentationToolbarBehavior(.avoidHidingContent)
                .onSubmit(of: .search) { conversation.findStep(1) }
        } else {
            content
                .searchable(text: $conversation.findQuery, isPresented: $finding, placement: .navigationBarDrawer(displayMode: .automatic),
                            prompt: Text("Find in Conversation"))
                .onSubmit(of: .search) { conversation.findStep(1) }
        }
    }
}

/// The system's subtitle under the title, from iOS 26, where it has one: the project, and what the thread is doing now
/// or how it was left, read here alone of the screen, as it changes at each event.
private struct LiveSubtitle: View {
    let conversation: Conversation

    var body: some View {
        if #available(iOS 26, *) {
            Color.clear.frame(width: 0, height: 0)
                .navigationSubtitle(Text(verbatim: ConversationScreen.subtitle(conversation)))
        }
    }
}

extension ShellSheet {
    /// The terminal the thread's menu picked, up from the bottom, and swiped down when not needed: the shell keeps
    /// running on the host. A modifier of its own, so the screen's long chain stays one the compiler can check in time.
    struct Presenting: ViewModifier {
        let conversation: Conversation
        let watching: Bool

        func body(content: Content) -> some View {
            content.sheet(item: Binding(get: { conversation.shownShell.map(Shown.init) }, set: { conversation.shownShell = $0?.id })) { shown in
                ShellSheet(io: .shell(conversation.shells, thread: conversation.id, shell: shown.id), watching: watching, end: { end(shown.id) },
                           sharing: sharing(shown.id))
            }
        }

        /// Hands the shell to this thread's agent, the only one the host lets have it; what goes wrong is said over the thread.
        private func sharing(_ shell: String) -> ShellSheet.Sharing {
            ShellSheet.Sharing(thread: conversation.id) { [conversation] agent, hold in
                Task {
                    let r = await conversation.shells.shareShell(request: .with { ($0.threadID, $0.shellID, $0.agentThreadID, $0.hold) = (conversation.id, shell, agent, hold) })
                    if let error = r.error { conversation.problem = Problem.describe(error) }
                }
            }
        }

        /// Ended, it leaves the menu, but for the thread's first, which a new one takes the place of.
        private func end(_ shell: String) {
            if !shell.isEmpty { conversation.shellIDs.removeAll { $0 == shell } }
            Task { _ = await conversation.shells.closeShell(request: .with { ($0.threadID, $0.shellID) = (conversation.id, shell) }) }
        }
    }

    /// The shell id of the terminal shown, as a sheet's item.
    struct Shown: Identifiable {
        let id: String
    }
}

/// The More menu, drawn again only when what it shows of the thread changes: drawn again at each event of a running
/// turn, it closed the submenu open in it and opened it again.
private struct MoreMenu<Content: View>: View, Equatable {
    /// What the thread's menu shows of it.
    struct Shown: Equatable {
        let id, title, projectID, nativeSessionID, cwd, provider: String
        let mode: Inaba_V1_ThreadMode
        let pinned, archived, working, idle: Bool

        init(_ t: Inaba_V1_Thread) {
            (id, title, projectID, nativeSessionID, cwd, provider, mode) = (t.id, t.title, t.projectID, t.nativeSessionID, t.cwd, t.provider, t.mode)
            (pinned, archived, working, idle) = (t.isPinned, t.isArchived, t.isWorking, t.status == .idle)
        }
    }

    let shown: Shown
    @ViewBuilder let content: () -> Content

    static func == (a: Self, b: Self) -> Bool { a.shown == b.shown }

    var body: some View {
        Color.clear
            .frame(width: 0, height: 0)
            .toolbar {
                ToolbarItem(placement: .primaryAction) {
                    Menu(content: content) {
                        // The glass is the circle from iOS 26, as in Apple's apps.
                        if #available(iOS 26, macCatalyst 26, *) {
                            Label("More", systemImage: "ellipsis")
                        } else {
                            Label("More", systemImage: "ellipsis.circle")
                        }
                    }
                }
            }
    }
}
