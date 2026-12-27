import Foundation
import InabaAPI
import SwiftUI

/// One open thread: the thread as the host last said, kept current by its log's stream, the conversation the host
/// folds from its events (ThreadLog), and what the person does to it. As web/src/Thread.tsx's Chat and useThread.
@MainActor @Observable
final class Conversation {
    let host: Inaba_V1_Host
    let inaba: Inaba
    /// The host's threads and what the account keeps about them: pinning, renaming, muting, forking and ending
    /// act through it, as from the list, so both show the change.
    let workspace: HostWorkspace
    private(set) var thread: Inaba_V1_Thread {
        didSet {
            let now = Self.steady(thread)
            if now != steady { steady = now }
        }
    }
    /// The thread without what each event of a running turn moves: where it is in its events, what it is doing this
    /// moment, when it last changed, its usage. Set only when the rest changes, so what reads it, the screen and its
    /// toolbar, is not drawn again at each event, which closed a submenu open in the More menu.
    private(set) var steady: Inaba_V1_Thread
    /// The host has been read, not only the list's copy.
    private(set) var fresh = false
    /// The tabs the thread's driver uses in windows of their own on the web, as its shared layout says: still listed and
    /// opened here, said to be in the driver's window. Only while someone else holds the seat: a driver who closed their
    /// browser leaves the layout as it was, their windows gone with it.
    var poppedOut: [Inaba_V1_PoppedOutTab] {
        guard let seat = workspace.seat, seat.thread == id, seat.taken, !seat.mine else { return [] }
        return PoppedOut.of(layout: steady.layout)
    }
    private(set) var log = ThreadLog()
    /// The thread's background agents as the host reads them from its agent (ListAgentGroups), by the tool call row
    /// each group shows as: a row draws its agents from here, else from the log's Tool.agents, as from an older host.
    private(set) var agentGroups: [String: Inaba_V1_AgentGroup] = [:]
    private(set) var blocks: [(key: String, block: ThreadLog.Block)] = []
    /// The log's first message, the whole of it, is in.
    private(set) var loaded = false
    /// The host's inaba is too old to send the conversation (it has no SubscribeLog), so it is not followed.
    private(set) var outdated = false
    /// Why the stream is not following the thread, while it tries again.
    private(set) var streamError: String?
    /// Why the thread could not be read, and how many reads in a row failed.
    private(set) var loadError: String?
    private(set) var failures = 0
    private(set) var providers: [Inaba_V1_Provider] = []
    private(set) var project: Inaba_V1_Project?
    private(set) var git: Inaba_V1_GitStatus?
    /// Bumped whenever git is read again (a turn starting or ending, files restored), for the git views to follow.
    private(set) var gitReads = 0
    /// The host's files module is on, so @ looks files up.
    private(set) var filesModule = false
    /// The host runs the shell module: a terminal in the thread's folder, beside the conversation.
    private(set) var shellModule = false
    /// The host runs the browser module: a browser of the thread's own, beside the conversation.
    private(set) var browserModule = false
    /// The host runs the desktop module: its screen, or the thread's own headless one, to watch and use.
    private(set) var desktopModule = false
    /// The host runs the devices module: its simulators and emulators, to open, watch and use.
    private(set) var devicesModule = false
    /// Counts the times the agent was just seen using its browser (a browser tool, or an MCP sign-in, which opens there),
    /// for the screen to show it.
    private(set) var agentBrowsed = 0
    /// The model and options sheet is open, as /model opens it.
    var showingOptions = false
    /// The terminals beside the conversation opened from this app, by shell id ("" the thread's first), oldest first: the
    /// host keeps no list of them, so the web's and these are each their own.
    var shellIDs = [""]
    /// The terminal up from the bottom of the screen, by its shell id.
    var shownShell: String?
    /// The thread browser's tabs as the host tells them (followBrowser), or as its panel last read them from an older
    /// host, for the menu and the panel to list.
    var browserPages: [Inaba_V1_BrowserPage] = []
    /// Bumped each time the host tells of a change to the browser's pages or who has it, for the panel to look again.
    private(set) var browserListed = 0
    /// The browser tab the menu picked, or "new" for a new one, for the panel to show once it is up.
    var browserTab: String?
    /// Messages on their way to the host, shown at once rather than when the host has them.
    private(set) var sending: [Sending] = []
    /// What went wrong with something the person did, said once.
    var problem: String?
    /// What the composer holds.
    var text: String { didSet { saveDraftSoon() } }
    var attachments: [Inaba_V1_Attachment] = []
    /// Find in the conversation: the text looked for, and which match is current.
    var findQuery = "" { didSet { findIndex = 0; findAgain() } }
    var findIndex = 0 { didSet { findTarget = target() } }
    /// Each block with how many times the query is found in it, in order, and the block holding the current match.
    private(set) var findHits: [(key: String, count: Int)] = []
    private(set) var findTarget: String?
    /// The scene is in front, so what arrives counts as read, and is felt.
    var active = true {
        didSet {
            markSeenSoon()
            if active, UserDefaults.standard.bool(forKey: Haptics.key) { Haptics.shared.prepare() }
        }
    }
    /// The reader is at the newest, where the answer coming in is felt; the transcript says.
    var following = true
    /// Counts the presses of Jump to Latest, which the transcript scrolls for.
    var jumps = 0
    /// A side chat is shown over it, on iPhone, or beside it: only the side chat is felt.
    @ObservationIgnored var covered = false
    @ObservationIgnored private var rhythm = Rhythm()
    /// Opens another thread, such as a fork; and leaves this one once it is ended.
    var open: (String) -> Void = { _ in }
    /// Shows a side chat (/side) beside the conversation.
    var side: (Inaba_V1_Thread) -> Void = { _ in }
    /// Moving between the chat and the agent's terminal; the terminal shown is started again with each run.
    private(set) var switching = false
    private(set) var terminalRun = 0
    /// The terminal's process has exited, so it may be started again.
    var terminalExited = false
    /// Shows the terminal anew, attached again: one shown has ended, and the new one says whether the process exited.
    func attachTerminal() { (terminalExited, terminalRun) = (false, terminalRun + 1) }
    /// Asking before the thread moves to its terminal, which restarts the agent.
    var confirmingTerminal = false

    struct Sending: Identifiable {
        let id = UUID()
        let text: String
        let attachments: [Inaba_V1_Attachment]
        /// The share of each file going up ahead of the message the host has, by its index in attachments.
        var uploaded: [Int: Double] = [:]
    }

    private var readSeq: UInt64 = 0
    private var reading = 0
    /// The event older turns are being read in before, and its read's waiter: follow opens the log from further back.
    private var older: UInt64?
    private var olderRead: CheckedContinuation<Void, Never>?
    /// Ends the log's stream now following, for follow to open it again.
    private var cancelStream: () -> Void = {}
    private var starting = false
    private var draftTask: Task<Void, Never>?
    private var seenTask: Task<Void, Never>?
    private var attachmentCache: [String: Inaba_V1_Attachment] = [:]

    init(host: Inaba_V1_Host, thread: Inaba_V1_Thread, workspace: HostWorkspace) {
        (self.host, self.thread, self.inaba, self.workspace) = (host, thread, workspace.inaba, workspace)
        (id, steady) = (thread.id, Self.steady(thread))
        text = UserDefaults.standard.string(forKey: Self.draftKey(thread.id)) ?? ""
    }

    static func steady(_ t: Inaba_V1_Thread) -> Inaba_V1_Thread {
        var s = t
        (s.lastSeq, s.activitySeq, s.activity) = (0, 0, "")
        s.clearUpdatedAt()
        s.clearUsage()
        // A workflow agent's step changes its activity; TaskActivity reads it from thread instead.
        for i in s.backgroundTasks.indices { s.backgroundTasks[i].activity = "" }
        return s
    }

    var compacting: Bool { log.items.contains { if case .compaction(let c) = $0 { c.status == "in_progress" } else { false } } }

    /// Whether the line above the composer has something to say (BackgroundTasksChip).
    var hasStatus: Bool { !backgroundTasks.isEmpty || thread.hasResumeAt || thread.hasContinueAt || compacting }

    /// The thread's background work, or, from a host older than Thread.backgroundTasks that only counts its workflow
    /// agents, those running in the log, which such a host cannot stop one by one (stop unspecified).
    var backgroundTasks: [Inaba_V1_BackgroundTask] {
        if !steady.backgroundTasks.isEmpty || steady.backgroundAgents == 0 { return steady.backgroundTasks }
        var out: [Inaba_V1_BackgroundTask] = []
        for case .tool(let t) in log.items {
            for a in t.agents where !a.done && !a.stopped {
                out.append(.with {
                    ($0.toolCallID, $0.agentID, $0.what, $0.activity) = (t.id, a.id, a.label, a.activity)
                    $0.kind = a.command ? .command : .workflowAgent
                    if a.hasStartedAt { $0.startedAt = a.startedAt }
                })
            }
        }
        return out
    }

    var service: Inaba_V1_ThreadServiceClient { inaba.host(host.id).threads }
    let id: String
    var busy: Bool { steady.status != .idle }
    /// At work: in a turn, or with agents of a background workflow still running after it.
    var working: Bool { steady.isWorking }
    var failed: Bool { steady.hasFailed }
    /// Says a failed action over the thread.
    var report: (String) -> Void { { [weak self] in self?.problem = $0 } }
    var provider: Inaba_V1_Provider? { providers.first { $0.id == steady.provider } }
    var name: String { steady.title.isEmpty ? steady.provider : steady.title }
    var moreAbove: Bool { log.firstSeq > 1 }
    /// An agent can move between its chat and its own terminal; a plain terminal cannot.
    var canSwitchMode: Bool { canSwitchMode(steady.provider) }
    /// The same of a provider given, for what must not read the thread itself: the More menu, which reading it was
    /// drawn again at each of a running turn's events.
    func canSwitchMode(_ providerID: String) -> Bool {
        providers.first { $0.id == providerID }.map { $0.structured && $0.terminal } ?? false
    }
    var terminals: Inaba_V1_TerminalServiceClient { inaba.host(host.id).terminals }
    var shells: Inaba_V1_ShellServiceClient { inaba.host(host.id).shells }
    var browser: Inaba_V1_BrowserServiceClient { inaba.host(host.id).browser }
    var hostAPI: InabaHost { inaba.host(host.id) }

    /// Answers as the host's FindFileLinks linked the paths in them that name files, by their text; an older host's
    /// are kept as they are.
    @ObservationIgnored private var fileLinks: [String: Inaba_V1_FindFileLinksResponse.Text] = [:]
    /// Opens a file or folder a link of an answer names in Files, as the screen showing the thread sets it.
    @ObservationIgnored var openFile: (Inaba_V1_FindFileLinksResponse.Link) -> Void = { _ in }

    /// An answer as already linked, or nil until `linkFiles` has it.
    func linkedFiles(_ text: String) -> Inaba_V1_FindFileLinksResponse.Text? { fileLinks[text] }

    /// An answer with the paths the host found in it that name files linked as inaba-file:<n>; nil while it can't say.
    func linkFiles(_ text: String) async -> Inaba_V1_FindFileLinksResponse.Text? {
        guard filesModule else { return nil }
        if let done = fileLinks[text] { return done }
        var req = Inaba_V1_FindFileLinksRequest()
        (req.threadID, req.texts) = (id, [text])
        // A streaming answer leaves a text at each pause: past this many, they are let go, to be asked again if shown.
        if fileLinks.count >= 500 { fileLinks.removeAll() }
        switch await hostAPI.files.findFileLinks(request: req).result {
        case .success(let r):
            let done = r.texts.first ?? .init()
            fileLinks[text] = done
            return done
        case .failure(let e):
            if e.code == .unimplemented { fileLinks[text] = .init() }
            return nil
        }
    }

    func providerName(_ id: String) -> String {
        providers.first { $0.id == id }.map { $0.shownName } ?? id
    }

    /// Everything the thread follows while it is on screen; ends when the view goes.
    func run() async {
        await withTaskGroup(of: Void.self) { group in
            group.addTask { await self.readUntilFresh() }
            group.addTask { await self.follow() }
            group.addTask { await self.loadProviders() }
            group.addTask { await self.loadProject() }
            group.addTask { await self.loadGit() }
            group.addTask { await self.loadModules() }
            group.addTask { await self.followBrowser() }
        }
    }

    /// Follows the thread's browser's pages and who has it, as the host tells them the moment they change: the menu
    /// lists the agent's pages as it opens them, for everyone in the thread, and the screen is told when this thread's
    /// agent takes the browser, as the web's Thread.tsx does. Ends on a host before WatchBrowser, or without the module.
    private func followBrowser() async {
        var wait = 1.0
        var last: Inaba_V1_BrowserState?
        while !Task.isCancelled {
            let stream = browser.watchBrowser()
            var req = Inaba_V1_WatchBrowserRequest()
            req.threadID = id
            var ended = false
            do {
                try stream.send(req)
                for await result in stream.results() {
                    switch result {
                    case .message(let st):
                        wait = 1
                        guard st != last else { continue }
                        let mine = { (s: Inaba_V1_BrowserState?) in s?.control == .agent && s?.agentThread == self.id }
                        if mine(st), !mine(last) { agentBrowsed += 1 }
                        last = st
                        if st.pages != browserPages { browserPages = st.pages }
                        browserListed += 1
                    // A host before WatchBrowser, or one without the module, is not asked again; the panel's own
                    // looking and the agent's tool calls still do.
                    case .complete(let code, _, _): ended = code == .unimplemented
                    case .headers: break
                    }
                }
            } catch {}
            stream.cancel()
            if ended || Task.isCancelled { return }
            try? await Task.sleep(for: .seconds(wait))
            wait = min(wait * 2, 30)
        }
    }

    /// Follows the thread's background agents while it works (WatchAgentGroups), or reads them once when it does not,
    /// for the rows of agents already done. A host before ListAgentGroups leaves the rows to the log's Tool.agents.
    func followAgentGroups(working: Bool) async {
        var req = Inaba_V1_ListAgentGroupsRequest()
        req.threadID = id
        if !working {
            if case .success(let r) = await service.listAgentGroups(request: req).result { takeGroups(r.groups) }
            return
        }
        var wait = 1.0
        while !Task.isCancelled {
            let stream = service.watchAgentGroups()
            var ended = false
            do {
                try stream.send(req)
                for await result in stream.results() {
                    switch result {
                    case .message(let r):
                        wait = 1
                        takeGroups(r.groups)
                    case .complete(let code, _, _): ended = code == .unimplemented
                    case .headers: break
                    }
                }
            } catch {}
            stream.cancel()
            if ended || Task.isCancelled { return }
            try? await Task.sleep(for: .seconds(wait))
            wait = min(wait * 2, 30)
        }
    }

    private func takeGroups(_ groups: [Inaba_V1_AgentGroup]) {
        let now = Dictionary(groups.map { ($0.toolCallID, $0) }, uniquingKeysWith: { a, _ in a })
        if now != agentGroups { agentGroups = now }
    }

    // MARK: The thread

    func refresh() async {
        reading += 1
        defer { reading -= 1 }
        var req = Inaba_V1_GetThreadRequest()
        req.threadID = id
        do {
            take(try await service.getThread(request: req).value())
        } catch {
            loadError = Problem.describe(error)
            failures += 1
        }
    }

    /// Moves the thread to its terminal, or back to the chat; to the terminal again starts an exited one over.
    func setMode(_ mode: Inaba_V1_ThreadMode) async {
        guard !switching else { return }
        switching = true
        defer { switching = false }
        var req = Inaba_V1_SetModeRequest()
        (req.threadID, req.mode) = (id, mode)
        do {
            take(try await service.setMode(request: req).value())
            attachTerminal()
        } catch {
            problem = Problem.describe(error)
        }
        await refresh()
    }

    /// Reads the thread again until it is read, the wait growing, as without it the thread is only the list's copy.
    /// Part of run(), so it stops when the thread is left.
    private func readUntilFresh() async {
        await refresh()
        while !fresh, !Task.isCancelled {
            try? await Task.sleep(for: .seconds(min(1.5 * pow(2, Double(max(failures, 1) - 1)), 30)))
            if !fresh, !Task.isCancelled { await refresh() }
        }
    }

    func retry() {
        (loadError, failures) = (nil, 0)
        Task { await refresh() }
    }

    /// The thread as read, from the host or its log's stream; one read before what is held already is left.
    func take(_ got: Inaba_V1_Thread) {
        guard got.lastSeq >= readSeq else { return }
        readSeq = got.lastSeq
        let status = thread.status
        thread = got
        if log.lastSeq > thread.lastSeq { thread.lastSeq = log.lastSeq }
        // Its Live Activity moves with it while it is open, as the list that moves it otherwise is not read then.
        LiveActivities.update(hostID: host.id, threads: [got])
        (fresh, loadError, failures) = (true, nil, 0)
        if thread.mode != .terminal { terminalExited = false }
        // What changed in the folder is worth another look whenever the thread comes to rest.
        if thread.status != status { Task { await loadGit() } }
        // Said to VoiceOver, which otherwise has to keep looking to notice.
        if thread.status != status, thread.status == .waiting {
            AccessibilityNotification.Announcement(String(localized: "Waiting for your answer")).post()
        } else if status == .running, thread.status == .idle {
            AccessibilityNotification.Announcement(String(localized: "Done")).post()
        }
    }

    // MARK: The stream

    /// The last turns a thread opens at, as events back from its end.
    private static let tail: UInt32 = 300
    /// How many events further back each read of older turns goes.
    private static let olderTail: UInt32 = 1000

    /// Follows the thread's log, opening it again whenever the stream breaks, and from further back when older turns
    /// are asked for. Each subscription's first message is the whole log, which takes the place of the one held.
    private func follow() async {
        var wait = 1.0
        while !Task.isCancelled {
            let stream = service.subscribeLog()
            var req = log.subscription(id, tail: Self.tail)
            if let older { (req.beforeSeq, req.tail) = (older, Self.olderTail) }
            var whole = true
            var swapping = false
            var broke: String?
            cancelStream = { swapping = true; stream.cancel() }
            do {
                try stream.send(req)
                for await result in stream.results() {
                    switch result {
                    case .message(let res):
                        receive(res, whole: whole)
                        whole = false
                        (wait, streamError) = (1, nil)
                    case .complete(let code, let error, _):
                        // Through the server, an older host's refusal comes as .unknown, which the host is asked about.
                        var tooOld = code == .unimplemented
                        if code == .unknown, whole { tooOld = await inaba.host(host.id).lacksSubscribeLog() }
                        if tooOld {
                            // Not a failure to try again: the host has to be updated first.
                            outdated = true
                            readOlder(failed: nil)
                            return
                        }
                        // Cancelled, as the screen was left, is no break to tell.
                        if code != .ok, !swapping, !Task.isCancelled { broke = error.map(Problem.describe) ?? String(localized: "The connection to the host was lost.") }
                    case .headers:
                        break
                    }
                }
            } catch {
                if !Task.isCancelled { broke = Problem.describe(error) }
            }
            stream.cancel()
            cancelStream = {}
            if swapping { continue }
            // Said from the second break in a row: the first is opened again at once, as a stream cut while the network
            // wakes with yoke, or by the direct connections' reset, is not the host being out of reach.
            if let broke, wait > 1 { streamError = broke }
            if older != nil { readOlder(failed: broke ?? String(localized: "The connection to the host was lost.")) }
            // Longer while the host is away, as while it restarts.
            try? await Task.sleep(for: .seconds(wait))
            wait = min(wait * 2, 30)
        }
        readOlder(failed: nil)
    }

    private func receive(_ res: Inaba_V1_SubscribeLogResponse, whole: Bool) {
        let before = log.items
        let added = log.apply(res.log)
        // A stream's first message is the log read whole: history, not felt.
        if !whole { feel(rhythm.read(before, log.items, now: ProcessInfo.processInfo.systemUptime)) }
        // Nothing is new in the first load or the swap to older turns; a log opened again after a break is the same
        // stretch, so what lies past where it ended came meanwhile.
        let anyNew = !(whole && (added == 0 || older != nil))
        if older != nil, whole { readOlder(failed: nil) }
        if res.hasThread { take(res.thread) }
        if log.lastSeq > thread.lastSeq { thread.lastSeq = log.lastSeq }
        blocks = log.blocks
        loaded = true
        if !findQuery.isEmpty { findAgain() }
        markSeenSoon()
        guard anyNew else { return }
        for item in log.items[added...] {
            switch item {
            // The terminal was started again, here or from another client: the one shown has ended. As the web does.
            case .note(.toTerminal): attachTerminal()
            case .tool(let t) where browserModule && Self.isBrowserTool(t.title): agentBrowsed += 1
            default: break
            }
        }
    }

    /// Why older turns could not be read, said at the top of the conversation with Try Again, not over the screen:
    /// scrolling up asked for them, not the reader. Bumping olderTries reads them again.
    private(set) var olderError: String?
    private(set) var olderTries = 0
    func retryOlder() { (olderError, olderTries) = (nil, olderTries + 1) }

    /// Older turns, read in when the reader nears the top: the log is opened again from further back, and the one
    /// held stays until that is in. One read at a time.
    /// None while finding: matches are counted from the top, so what comes in above would move the current one.
    func loadOlder() async {
        guard older == nil, findQuery.isEmpty, loaded, moreAbove else { return }
        older = log.firstSeq
        await withCheckedContinuation { c in
            olderRead = c
            cancelStream()
        }
    }

    /// Ends a read of older turns, once the log from further back is in or it failed.
    private func readOlder(failed: String?) {
        guard older != nil else { return }
        older = nil
        olderError = failed
        olderRead?.resume()
        olderRead = nil
    }

    /// Opening the thread marks it read; newer events mark it as they arrive, a moment after they settle.
    private func markSeenSoon() {
        seenTask?.cancel()
        let seq = log.lastSeq
        guard active, seq > 0 else { return }
        seenTask = Task {
            try? await Task.sleep(for: .seconds(1))
            guard !Task.isCancelled else { return }
            var req = Inaba_V1_MarkThreadSeenRequest()
            (req.hostID, req.threadID, req.seq) = (host.id, id, seq)
            _ = await inaba.presence.markThreadSeen(request: req)
        }
    }

    // MARK: Beside the conversation

    private func loadProviders() async {
        if let r = try? await service.listProviders(request: .init()).value(), r.providers != providers { providers = r.providers }
    }

    private func loadProject() async {
        guard !thread.projectID.isEmpty else { return }
        if let r = try? await inaba.host(host.id).projects.listProjects(request: .init()).value() {
            project = r.projects.first { $0.id == thread.projectID }
        }
    }

    /// Whether a tool call's title names one of the browser's tools, or an MCP sign-in, however a provider titles it, as
    /// the web's isBrowserTool (web/src/lib/tabs.ts).
    static func isBrowserTool(_ title: String) -> Bool {
        title.range(of: #"(^|[^a-z])browser_[a-z]"#, options: [.regularExpression, .caseInsensitive]) != nil
            || title.range(of: #"(^|[^a-z])sign_in_mcp_server($|[^a-z_])"#, options: [.regularExpression, .caseInsensitive]) != nil
    }

    private func loadModules() async {
        if let r = try? await inaba.host(host.id).modules.listModules(request: .init()).value() {
            // Set only when they differ, as the More menu reads them: see HostWorkspace.beat.
            let on = { (name: String) in r.modules.contains { $0.name == name && $0.enabled } }
            if on("files") != filesModule { filesModule = on("files") }
            if on("shell") != shellModule { shellModule = on("shell") }
            if on("browser") != browserModule { browserModule = on("browser") }
            if on("desktop") != desktopModule { desktopModule = on("desktop") }
            if on("devices") != devicesModule { devicesModule = on("devices") }
        }
    }

    func loadGit() async {
        var req = Inaba_V1_GetGitStatusRequest()
        req.threadID = id
        let status = try? await inaba.host(host.id).git.getStatus(request: req).value()
        if status != git { git = status }
        gitReads += 1
    }

    /// A status a git view just read or an action answered with, so the header shows it without reading again.
    func gitRead(_ status: Inaba_V1_GitStatus) {
        if status != git { git = status }
    }

    func rename(_ title: String) async {
        await workspace.rename(thread, to: title, report: report)
        await refresh()
    }

    /// Leaves the thread and ends it, as the list does: should ending fail, the list says so and has it back.
    func end() async {
        ended()
        await workspace.end(thread)
    }

    /// Haptic Feedback, with it on and the scene in front, no side chat over it: no ticks while the reader is away from the newest.
    private func feel(_ feel: Feel?) {
        guard let feel, active, !covered, UserDefaults.standard.bool(forKey: Haptics.key) else { return }
        if case .tick = feel, !following { return }
        Haptics.shared.play(feel)
    }

    var ended: () -> Void = {}

    // MARK: Sending

    /// Sends a message, shown as on its way until the host has it; if it never gets there, it goes back to the composer.
    func send(_ text: String, _ attachments: [Inaba_V1_Attachment], interrupt: Bool) {
        let sent = Sending(text: text, attachments: attachments)
        sending.append(sent)
        feel(.sent)
        let before = thread.activitySeq
        Task {
            var req = Inaba_V1_StartTurnRequest()
            (req.threadID, req.text, req.interrupt) = (id, text, interrupt)
            do {
                req.attachments = try await service.upload(attachments, threadID: id) { i, share in
                    if let k = self.sending.firstIndex(where: { $0.id == sent.id }) { self.sending[k].uploaded[i] = share }
                }
                _ = try await service.startTurn(request: req).value()
                LiveActivities.start(host: host, threadID: id, title: name, seq: before)
                Task { await Pusher.shared.ask() }
                // Kept until the read, so the message does not vanish before the host's copy is drawn.
                await refresh()
                sending.removeAll { $0.id == sent.id }
            } catch {
                sending.removeAll { $0.id == sent.id }
                problem = Problem.describe(error)
                restore(text, attachments.filter { !$0.data.isEmpty })
            }
        }
    }

    /// A message that failed to send comes back ahead of whatever was typed since, which stays.
    func restore(_ text: String, _ images: [Inaba_V1_Attachment]) {
        self.text = self.text.isEmpty ? text : text + "\n\n" + self.text
        attachments = images + attachments
    }

    /// Appends a passage as a markdown blockquote, for the reply to follow.
    func quote(_ passage: String) {
        let gap = text.isEmpty || text.hasSuffix("\n\n") ? "" : text.hasSuffix("\n") ? "\n" : "\n\n"
        text += gap + ThreadText.quote(passage)
    }

    /// Runs a change and reads the thread again, saying what went wrong.
    @discardableResult
    func run(_ call: () async throws -> Void) async -> Bool {
        do {
            try await call()
            await refresh()
            return true
        } catch {
            problem = Problem.describe(error)
            await refresh()
            return false
        }
    }

    func respond(_ requestID: String, _ optionID: String, content: Google_Protobuf_Struct? = nil) async {
        var req = Inaba_V1_RespondRequest()
        (req.threadID, req.requestID, req.optionID) = (id, requestID, optionID)
        if let content { req.content = content }
        await run { _ = try await self.service.respond(request: req).value() }
    }

    /// Asks the agent to stop, or ends its process; with background, its background work too (Thread.backgroundTasks).
    func interrupt(force: Bool, background: Bool = false) async -> Bool {
        var req = Inaba_V1_InterruptRequest()
        (req.threadID, req.force, req.background) = (id, force, background)
        return await run { _ = try await self.service.interrupt(request: req).value() }
    }

    /// Stops one piece of background work as the host says it stops: alone, through the agent, or only with all of it.
    func stopBackground(_ task: Inaba_V1_BackgroundTask) async -> Bool {
        if task.stop == .allOnly { return await interrupt(force: false, background: true) }
        var req = Inaba_V1_StopBackgroundRequest()
        (req.threadID, req.toolCallID) = (id, task.toolCallID)
        return await run { _ = try await self.service.stopBackground(request: req).value() }
    }

    // MARK: Go to Agent

    /// The block Go to brought into view, to scroll to and open, and the tool call in it, marked for a moment.
    private(set) var goTarget: String?
    private(set) var flashCall: String?

    /// Brings a tool call into view, reading older turns in, back to seq (the event that first carried it), while it
    /// is not read in yet.
    func goTo(callID: String, seq: UInt64) async {
        var key = blockKey(callID)
        while key == nil, seq < log.firstSeq, moreAbove, olderError == nil, findQuery.isEmpty {
            let from = log.firstSeq
            await loadOlder()
            if log.firstSeq == from { break }
            key = blockKey(callID)
        }
        guard let key else { return }
        (goTarget, flashCall) = (key, callID)
        try? await Task.sleep(for: .seconds(1.5))
        if flashCall == callID { flashCall = nil }
        if goTarget == key { goTarget = nil }
    }

    private func blockKey(_ callID: String) -> String? {
        blocks.first { b in
            let items: [ThreadLog.Item] = switch b.block {
            case .item(let it): [it]
            case .work(_, let work): work
            }
            return items.contains { if case .tool(let t) = $0 { t.id == callID } else { false } }
        }?.key
    }

    func setOption(_ optionID: String, _ value: String) async {
        var req = Inaba_V1_SetOptionRequest()
        (req.threadID, req.optionID, req.value) = (id, optionID, value)
        await run { self.take(try await self.service.setOption(request: req).value()) }
    }

    /// What was just picked shows at once, until the agent has taken it, so the control does not snap back meanwhile.
    private(set) var pendingOptions: [String: String] = [:]
    private(set) var switchingProvider: String?

    var options: [Inaba_V1_SessionOption] {
        steady.options.map { o in
            var o = o
            if let v = pendingOptions[o.id] { o.value = v }
            return o
        }
    }

    func pick(_ optionID: String, _ value: String) {
        pendingOptions[optionID] = value
        Task {
            await setOption(optionID, value)
            // A later pick of the same option is still on its way, and keeps showing.
            if pendingOptions[optionID] == value { pendingOptions[optionID] = nil }
        }
    }

    /// Hands the conversation over to another provider's agent, between turns.
    func switchProvider(_ id: String) {
        switchingProvider = id
        Task {
            _ = await update { $0.provider = id }
            switchingProvider = nil
        }
    }

    func update(_ change: (inout Inaba_V1_UpdateThreadRequest) -> Void) async -> Bool {
        var req = Inaba_V1_UpdateThreadRequest()
        req.threadID = id
        change(&req)
        return await run { self.take(try await self.service.updateThread(request: req).value()) }
    }

    func rewind(to seq: UInt64, restoreFiles: Bool) async {
        var req = Inaba_V1_RewindRequest()
        (req.threadID, req.seq, req.restoreFiles) = (id, seq, restoreFiles)
        do {
            let res = try await service.rewind(request: req).value()
            // The message taken back returns to the composer for editing.
            text = res.message.text
            attachments = res.message.attachments.filter { !$0.data.isEmpty }
            if restoreFiles { await loadGit() }
            await refresh()
        } catch {
            problem = Problem.describe(error)
        }
    }

    /// A new thread carrying this one's conversation through the turn holding seq, then opened.
    func fork(at seq: UInt64, title: String = "") async {
        if let made = await workspace.fork(thread, at: seq, title: title, report: report) { open(made.id) }
    }

    /// inaba's own commands, which the agent never sees. A failed one puts what was typed back.
    func command(_ name: String, _ arg: String) async {
        switch name {
        case "clear":
            // A new thread beside this one: same project, agent and settings, none of the conversation. One at a time.
            guard !starting else { return }
            starting = true
            defer { starting = false }
            var req = Inaba_V1_CreateThreadRequest()
            (req.provider, req.projectID, req.cwd, req.language) = (thread.provider, thread.projectID, thread.projectID.isEmpty ? thread.cwd : "", thread.language)
            req.options = Dictionary(thread.options.map { ($0.id, $0.value) }, uniquingKeysWith: { a, _ in a })
            do {
                let next = try await service.createThread(request: req).value()
                try await ask(next.id, arg)
                open(next.id)
            } catch {
                problem = Problem.describe(error)
                if !arg.isEmpty { restore("/clear \(arg)", []) }
            }
        case "side":
            // Forked through the last turn that ended, so a side chat works while the agent is still on the current one.
            guard let seq = log.sideForkSeq else {
                problem = String(localized: "A side chat starts once the first turn has ended.")
                if !arg.isEmpty { restore("/\(name) \(arg)", []) }
                return
            }
            let about = arg.isEmpty ? self.name : String(arg.prefix(40))
            let title = String(localized: "Side: \(about)")
            guard let made = await workspace.fork(thread, at: seq, title: title, report: report) else {
                if !arg.isEmpty { restore("/\(name) \(arg)", []) }
                return
            }
            do {
                try await ask(made.id, arg)
                side(made)
            } catch {
                problem = Problem.describe(error)
                if !arg.isEmpty { restore("/\(name) \(arg)", []) }
            }
        case "compact":
            // shortcut: only agents with their own /compact compact.
            guard thread.commands.contains(where: { $0.name == "compact" }) else {
                problem = String(localized: "This agent does not support compaction.")
                return
            }
            var req = Inaba_V1_StartTurnRequest()
            (req.threadID, req.text) = (id, arg.isEmpty ? "/compact" : "/compact \(arg)")
            if !(await run({ _ = try await self.service.startTurn(request: req).value() })), !arg.isEmpty { restore("/compact \(arg)", []) }
        default:
            break
        }
    }

    /// Sends a thread just made its first message, if there is one; a thread that never got it is dropped.
    private func ask(_ threadID: String, _ text: String) async throws {
        guard !text.isEmpty else { return }
        var turn = Inaba_V1_StartTurnRequest()
        (turn.threadID, turn.text) = (threadID, text)
        do {
            _ = try await service.startTurn(request: turn).value()
        } catch {
            var del = Inaba_V1_DeleteThreadRequest()
            del.threadID = threadID
            _ = await service.deleteThread(request: del)
            throw error
        }
    }

    // MARK: Attachments

    /// An image the event stream left out, fetched once per message and place.
    func attachment(seq: UInt64, index: Int) async throws -> Inaba_V1_Attachment {
        let key = "\(seq)/\(index)"
        if let got = attachmentCache[key] { return got }
        var req = Inaba_V1_GetAttachmentRequest()
        (req.threadID, req.seq, req.index) = (id, seq, UInt32(index))
        let got = try await service.getAttachment(request: req).value()
        attachmentCache[key] = got
        return got
    }

    // MARK: Drafts

    static func draftKey(_ id: String) -> String { "draft.\(id)" }

    /// Writing on every key would be wasted work on long texts; a pause is enough.
    private func saveDraftSoon() {
        draftTask?.cancel()
        draftTask = Task {
            try? await Task.sleep(for: .milliseconds(300))
            guard !Task.isCancelled else { return }
            saveDraft()
        }
    }

    func saveDraft() {
        let key = Self.draftKey(id)
        if text.isEmpty { UserDefaults.standard.removeObject(forKey: key) } else { UserDefaults.standard.set(text, forKey: key) }
    }

    // MARK: Find

    private func findAgain() {
        let q = findQuery.trimmingCharacters(in: .whitespaces)
        findHits = q.isEmpty ? [] : blocks.compactMap { b in
            let items: [ThreadLog.Item] = switch b.block {
            case .item(let it): [it]
            case .work(_, let work): work
            }
            let n = items.flatMap(ThreadText.searchable).reduce(0) { $0 + ThreadText.matches(of: q, in: $1).count }
            return n > 0 ? (b.key, n) : nil
        }
        findTarget = target()
    }

    private func target() -> String? {
        var i = findIndex
        for hit in findHits {
            if i < hit.count { return hit.key }
            i -= hit.count
        }
        return nil
    }

    func findStep(_ by: Int) {
        let total = findHits.reduce(0) { $0 + $1.count }
        guard total > 0 else { return }
        findIndex = ((min(findIndex, total - 1) + by) % total + total) % total
    }
}
