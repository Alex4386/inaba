import Foundation
import InabaAPI
import SwiftUI

/// One open thread: the thread as the host last said, kept current by its event stream, the conversation
/// folded from those events (ThreadLog), and what the person does to it. As web/src/Thread.tsx's Chat and useThread.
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
    private(set) var log = ThreadLog()
    private(set) var blocks: [(key: String, block: ThreadLog.Block)] = []
    /// The first event read: a thread opens at its last turns, and 1 means nothing is left above.
    private(set) var first: UInt64?
    /// How far the log went when the thread was opened: the replay up to there is drawn a few times a second.
    private(set) var opened: UInt64
    /// How much of that replay has arrived, for the loading screen.
    private(set) var received: UInt64 = 0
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
    /// The thread browser's tabs as its panel last read them, for the menu to list.
    var browserPages: [Inaba_V1_BrowserPage] = []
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
    /// The scene is in front, so what arrives counts as read.
    var active = true { didSet { markSeenSoon() } }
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
    }

    private var lastSeq: UInt64 = 0
    private var folded: [Inaba_V1_Event] = []
    private var buffer: [Inaba_V1_Event] = []
    private var flushTask: Task<Void, Never>?
    private var readSeq: UInt64 = 0
    private var since: [Inaba_V1_Event] = []
    private var readSoon: Task<Void, Never>?
    private var reading = 0
    private var readingOlder = false
    private var starting = false
    private var draftTask: Task<Void, Never>?
    private var seenTask: Task<Void, Never>?
    private var attachmentCache: [String: Inaba_V1_Attachment] = [:]

    init(host: Inaba_V1_Host, thread: Inaba_V1_Thread, workspace: HostWorkspace) {
        (self.host, self.thread, self.inaba, self.workspace, self.opened) = (host, thread, workspace.inaba, workspace, thread.lastSeq)
        (id, steady) = (thread.id, Self.steady(thread))
        text = UserDefaults.standard.string(forKey: Self.draftKey(thread.id)) ?? ""
    }

    static func steady(_ t: Inaba_V1_Thread) -> Inaba_V1_Thread {
        var s = t
        (s.lastSeq, s.activitySeq, s.activity) = (0, 0, "")
        s.clearUpdatedAt()
        s.clearUsage()
        return s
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
    var replaying: Bool { log.lastSeq < opened }
    var moreAbove: Bool { (first ?? 1) > 1 }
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
        }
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

    /// The thread as read, with the events applied since put back: a read may have left before they happened.
    func take(_ got: Inaba_V1_Thread) {
        guard got.lastSeq >= readSeq else { return }
        readSeq = got.lastSeq
        since = since.filter { $0.seq > got.lastSeq }
        thread = ThreadMeta.withEvents(got, since)
        // Its Live Activity moves with it while it is open, as the list that moves it otherwise is not read then. Only
        // as read: events alone do not carry the tasks waited on, and would end it while the agent still waits.
        LiveActivities.update(hostID: host.id, threads: [got])
        (fresh, loadError, failures) = (true, nil, 0)
        if thread.lastSeq > opened, lastSeq < thread.lastSeq { opened = thread.lastSeq }
    }

    /// What events say about the thread; the rest is read once, a second after.
    private func onEvents(_ events: [Inaba_V1_Event]) {
        let news = events.filter { $0.seq > thread.lastSeq && $0.seq > readSeq }
        guard !news.isEmpty else { return }
        since.append(contentsOf: news)
        let status = thread.status
        thread = ThreadMeta.withEvents(thread, news)
        // The terminal was started again, here or from another client: the one shown has ended. As the web does.
        if news.contains(where: { $0.modeChanged.mode == .terminal }) {
            attachTerminal()
        }
        if thread.mode != .terminal { terminalExited = false }
        // Only a call made just now, not one replayed as the thread opens.
        if browserModule, news.contains(where: { e in
            guard case .toolCall(let c) = e.payload else { return false }
            return Self.isBrowserTool(c.title) && ThreadLog.time(e) > .now - 30
        }) { agentBrowsed += 1 }
        // What changed in the folder is worth another look whenever the thread comes to rest.
        if thread.status != status { Task { await loadGit() } }
        // Said to VoiceOver, which otherwise has to keep looking to notice.
        if thread.status != status, thread.status == .waiting {
            AccessibilityNotification.Announcement(String(localized: "Waiting for your answer")).post()
        } else if status == .running, thread.status == .idle {
            AccessibilityNotification.Announcement(String(localized: "Done")).post()
        }
        guard ThreadMeta.needsRead(news), readSoon == nil else { return }
        readSoon = Task {
            repeat { try? await Task.sleep(for: .seconds(1)) } while reading > 0
            readSoon = nil
            await refresh()
        }
    }

    // MARK: The stream

    /// Follows the event log, resuming after the last event seen whenever the stream breaks.
    private func follow() async {
        var wait = 1.0
        while !Task.isCancelled {
            let stream = service.subscribe()
            var req = Inaba_V1_SubscribeRequest()
            (req.threadID, req.afterSeq, req.tail) = (id, lastSeq, 300)
            do {
                try stream.send(req)
                for await result in stream.results() {
                    switch result {
                    case .message(let event):
                        receive(event)
                        (wait, streamError) = (1, nil)
                    case .complete(let code, let error, _):
                        if code != .ok { streamError = error.map(Problem.describe) ?? String(localized: "The connection to the host was lost.") }
                    case .headers:
                        break
                    }
                }
            } catch {
                streamError = Problem.describe(error)
            }
            stream.cancel()
            if !buffer.isEmpty { flush() }
            // Longer while the host is away, as while it restarts.
            try? await Task.sleep(for: .seconds(wait))
            wait = min(wait * 2, 30)
        }
    }

    private func receive(_ event: Inaba_V1_Event) {
        if first == nil { first = event.seq }
        lastSeq = event.seq
        buffer.append(event)
        if event.seq < opened {
            received = event.seq
            // Drawn as it comes over a slow link, a few times a second, so the conversation is there before all of it is.
            schedule(after: .milliseconds(250))
        } else if event.seq == opened {
            flush()
        } else {
            schedule(after: .milliseconds(30))
        }
    }

    private func schedule(after delay: Duration) {
        guard flushTask == nil else { return }
        flushTask = Task {
            try? await Task.sleep(for: delay)
            guard !Task.isCancelled else { return }
            flush()
        }
    }

    private func flush() {
        flushTask?.cancel()
        flushTask = nil
        let events = buffer
        buffer = []
        guard !events.isEmpty else { return }
        folded.append(contentsOf: events)
        setLog(log.applying(events))
        onEvents(events)
    }

    private func setLog(_ next: ThreadLog) {
        log = next
        blocks = ThreadLog.keyed(ThreadLog.blocks(next.items))
        if !findQuery.isEmpty { findAgain() }
        markSeenSoon()
    }

    /// Why older turns could not be read, said at the top of the conversation with Try Again, not over the screen:
    /// scrolling up asked for them, not the reader. Bumping olderTries reads them again.
    private(set) var olderError: String?
    private(set) var olderTries = 0
    func retryOlder() { (olderError, olderTries) = (nil, olderTries + 1) }

    /// Older turns, read in when the reader nears the top. One read at a time.
    /// None while finding: matches are counted from the top, so what comes in above would move the current one.
    func loadOlder() async {
        guard !readingOlder, findQuery.isEmpty, let from = first, from > 1, lastSeq >= opened else { return }
        readingOlder = true
        var req = Inaba_V1_ListEventsRequest()
        (req.threadID, req.beforeSeq, req.limit) = (id, from, 1000)
        do {
            let events = try await service.listEvents(request: req).value().events
            folded = events + folded
            first = events.first?.seq ?? 1
            if !events.isEmpty { setLog(ThreadLog().applying(folded)) }
            olderError = nil
        } catch {
            olderError = Problem.describe(error)
        }
        readingOlder = false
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
        if let r = try? await service.listProviders(request: .init()).value() { providers = r.providers }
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

    var ended: () -> Void = {}

    // MARK: Sending

    /// Sends a message, shown as on its way until the host has it; if it never gets there, it goes back to the composer.
    func send(_ text: String, _ attachments: [Inaba_V1_Attachment], interrupt: Bool) {
        let sent = Sending(text: text, attachments: attachments)
        sending.append(sent)
        let before = thread.activitySeq
        Task {
            var req = Inaba_V1_StartTurnRequest()
            (req.threadID, req.text, req.attachments, req.interrupt) = (id, text, attachments, interrupt)
            do {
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

    func interrupt(force: Bool) async -> Bool {
        var req = Inaba_V1_InterruptRequest()
        (req.threadID, req.force) = (id, force)
        return await run { _ = try await self.service.interrupt(request: req).value() }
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
        thread.options.map { o in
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
