import Foundation
import InabaAPI
import SwiftUI

/// One open thread: the thread as the host last said, kept current by its event stream, the conversation
/// folded from those events (ThreadLog), and what the person does to it. As web/src/Thread.tsx's Chat and useThread.
@MainActor @Observable
final class Conversation {
    let host: Inaba_V1_Host
    let inaba: Inaba
    private(set) var thread: Inaba_V1_Thread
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
    private(set) var snoozes: [Inaba_V1_Snooze] = []
    /// The host's files module is on, so @ looks files up.
    private(set) var filesModule = false
    /// The model and options sheet is open, as /model opens it.
    var showingOptions = false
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
    private var draftTask: Task<Void, Never>?
    private var seenTask: Task<Void, Never>?
    private var attachmentCache: [String: Inaba_V1_Attachment] = [:]

    init(host: Inaba_V1_Host, thread: Inaba_V1_Thread, inaba: Inaba) {
        (self.host, self.thread, self.inaba, self.opened) = (host, thread, inaba, thread.lastSeq)
        text = UserDefaults.standard.string(forKey: Self.draftKey(thread.id)) ?? ""
    }

    var service: Inaba_V1_ThreadServiceClient { inaba.host(host.id).threads }
    var id: String { thread.id }
    var busy: Bool { thread.status != .idle }
    /// At work: in a turn, or with agents of a background workflow still running after it.
    var working: Bool { thread.status == .running || thread.backgroundAgents > 0 }
    var failed: Bool { thread.status == .idle && thread.lastTurnFailed }
    var provider: Inaba_V1_Provider? { providers.first { $0.id == thread.provider } }
    var name: String { thread.title.isEmpty ? thread.provider : thread.title }
    var replaying: Bool { log.lastSeq < opened }
    var moreAbove: Bool { (first ?? 1) > 1 }
    func providerName(_ id: String) -> String {
        providers.first { $0.id == id }.map { $0.displayName.isEmpty ? $0.id : $0.displayName } ?? id
    }

    /// Everything the thread follows while it is on screen; ends when the view goes.
    func run() async {
        await withTaskGroup(of: Void.self) { group in
            group.addTask { await self.refresh() }
            group.addTask { await self.follow() }
            group.addTask { await self.loadProviders() }
            group.addTask { await self.loadProject() }
            group.addTask { await self.loadGit() }
            group.addTask { await self.loadSnoozes() }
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
            // Read again until it is, the wait growing, as without it the thread is only the list's copy.
            guard !fresh else { return }
            let wait = min(1.5 * pow(2, Double(failures - 1)), 30)
            Task {
                try? await Task.sleep(for: .seconds(wait))
                if !self.fresh, self.loadError != nil { await self.refresh() }
            }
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
        // What changed in the folder is worth another look whenever the thread comes to rest.
        if thread.status != status { Task { await loadGit() } }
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

    /// Older turns, read in when the reader nears the top. One read at a time; after one fails, none for a while.
    func loadOlder() async {
        guard !readingOlder, let from = first, from > 1, lastSeq >= opened else { return }
        readingOlder = true
        var req = Inaba_V1_ListEventsRequest()
        (req.threadID, req.beforeSeq, req.limit) = (id, from, 1000)
        do {
            let events = try await service.listEvents(request: req).value().events
            folded = events + folded
            first = events.first?.seq ?? 1
            if !events.isEmpty { setLog(ThreadLog().applying(folded)) }
            readingOlder = false
        } catch {
            problem = Problem.describe(error)
            try? await Task.sleep(for: .seconds(5))
            readingOlder = false
        }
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

    private func loadModules() async {
        if let r = try? await inaba.host(host.id).modules.listModules(request: .init()).value() {
            filesModule = r.modules.contains { $0.name == "files" && $0.enabled }
        }
    }

    func loadGit() async {
        var req = Inaba_V1_GetGitStatusRequest()
        req.threadID = id
        let status = try? await inaba.host(host.id).git.getStatus(request: req).value()
        if status != git { git = status }
    }

    func loadSnoozes() async {
        var req = Inaba_V1_ListSnoozesRequest()
        req.hostID = host.id
        if let r = try? await inaba.notifications.listSnoozes(request: req).value() { snoozes = r.snoozes }
    }

    /// A snooze in force on the thread, or on its project.
    func snooze(_ kind: Inaba_V1_SnoozeKind, _ target: String) -> Inaba_V1_Snooze? {
        snoozes.first { $0.kind == kind && $0.targetID == target && (!$0.hasUntil || $0.until.date > .now) }
    }

    /// Snoozes the thread's notifications of finished turns until then, or for good with nil.
    func setSnooze(until: Date?) async {
        var req = Inaba_V1_Snooze()
        (req.hostID, req.kind, req.targetID) = (host.id, .thread, id)
        if let until { req.until = Google_Protobuf_Timestamp(date: until) }
        do { _ = try await inaba.notifications.setSnooze(request: req).value() } catch { problem = Problem.describe(error) }
        await loadSnoozes()
    }

    func clearSnooze() async {
        var req = Inaba_V1_ClearSnoozeRequest()
        (req.hostID, req.kind, req.targetID) = (host.id, .thread, id)
        do { _ = try await inaba.notifications.clearSnooze(request: req).value() } catch { problem = Problem.describe(error) }
        await loadSnoozes()
    }

    /// Stops the thread's process and forgets the thread, then leaves it.
    func end() async {
        var req = Inaba_V1_DeleteThreadRequest()
        req.threadID = id
        do {
            _ = try await service.deleteThread(request: req).value()
            ended()
        } catch {
            problem = Problem.describe(error)
        }
    }

    var ended: () -> Void = {}

    // MARK: Sending

    /// Sends a message, shown as on its way until the host has it; if it never gets there, it goes back to the composer.
    func send(_ text: String, _ attachments: [Inaba_V1_Attachment], interrupt: Bool) {
        let sent = Sending(text: text, attachments: attachments)
        sending.append(sent)
        Task {
            var req = Inaba_V1_StartTurnRequest()
            (req.threadID, req.text, req.attachments, req.interrupt) = (id, text, attachments, interrupt)
            do {
                _ = try await service.startTurn(request: req).value()
                sending.removeAll { $0.id == sent.id }
                await refresh()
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
        var req = Inaba_V1_ForkThreadRequest()
        (req.threadID, req.seq, req.title) = (id, seq, title)
        do {
            open(try await service.forkThread(request: req).value().id)
        } catch {
            problem = Problem.describe(error)
        }
    }

    /// inaba's own commands, which the agent never sees. A failed one puts what was typed back.
    func command(_ name: String, _ arg: String) async {
        switch name {
        case "clear":
            // A new thread beside this one: same project, agent and settings, none of the conversation.
            var req = Inaba_V1_CreateThreadRequest()
            (req.provider, req.projectID, req.cwd, req.language) = (thread.provider, thread.projectID, thread.projectID.isEmpty ? thread.cwd : "", thread.language)
            req.options = Dictionary(thread.options.map { ($0.id, $0.value) }, uniquingKeysWith: { a, _ in a })
            do {
                let next = try await service.createThread(request: req).value()
                if !arg.isEmpty {
                    var turn = Inaba_V1_StartTurnRequest()
                    (turn.threadID, turn.text) = (next.id, arg)
                    do {
                        _ = try await service.startTurn(request: turn).value()
                    } catch {
                        // Drops the new thread that never got its message.
                        var del = Inaba_V1_DeleteThreadRequest()
                        del.threadID = next.id
                        _ = await service.deleteThread(request: del)
                        throw error
                    }
                }
                open(next.id)
            } catch {
                problem = Problem.describe(error)
                if !arg.isEmpty { restore("/clear \(arg)", []) }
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
