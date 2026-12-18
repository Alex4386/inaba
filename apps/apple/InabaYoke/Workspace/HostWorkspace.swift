import Foundation
import InabaAPI

/// One host's projects and threads, with what the account keeps about them (read marks, snoozes) and
/// who else is there: one copy for the threads column, the project pages and the open thread, so a
/// change made in one shows in all. Changes show at once; the next read puts back what the host has.
@MainActor @Observable
final class HostWorkspace {
    let inaba: Inaba
    let hostID: String
    private(set) var threads: [Inaba_V1_Thread]?
    private(set) var projects: [Inaba_V1_Project]?
    /// A thread can be started: there is a project, not archived, to start it in.
    var canStart: Bool { projects?.contains { !$0.archived } == true }
    /// The host's agents; nil until read.
    private(set) var providers: [Inaba_V1_Provider]?
    /// Seen up to which event, by thread; nil until read.
    private(set) var marks: [String: UInt64]?
    private(set) var snoozes = Snoozes()
    /// Others on this host, from the window's heartbeat.
    var people: [Inaba_V1_Presence] = []
    /// Who drives the thread the window is on, from its heartbeat; nil until presence answers, and off a thread.
    private(set) var seat: Seat?
    /// Why the last read failed; empty when it did not.
    private(set) var error = ""
    /// Why an action failed, said once in an alert.
    var problem: String?
    // What the list-wide dialogs are about.
    var renaming: Inaba_V1_Thread?
    var ending: Inaba_V1_Thread?
    var removing: Inaba_V1_Project?
    private(set) var forking = false
    /// Counts reads, so one that started before a change and lands after it does not put back the list from before.
    private var reads = 0
    /// Reads in a row that failed. The first is read again before it is said: a call cut short while the network
    /// wakes with yoke, or by the direct connections' reset, is not the host being out of reach.
    private var failures = 0

    /// A thread's driver seat, as presence says: the host takes changes to the thread from its driver's account
    /// (any of its tabs and apps) and administrators alone (and the owner, where the host's settings let them).
    struct Seat: Equatable {
        let thread: String
        /// This window drives.
        let mine: Bool
        /// Someone drives; with mine false, another tab or app of this account, or another user.
        let taken: Bool
        let byAnotherUser: Bool
        /// The driver's client id, to take it over from.
        let driver: String
        /// Others are on the thread to take it, were it handed back.
        let watched: Bool
        /// Whether this window may take it: a free seat or one's own is anyone's, another user's only for those the
        /// server says take seats (Host.takesSeats). A copy of mayTake in web/src/Thread.tsx; the server holds to the same rule.
        func mayTake(takesSeats: Bool) -> Bool { !byAnotherUser || takesSeats }
    }

    /// What a heartbeat asks of the seat, as the web's presence does: to take it, hand it back, or (an administrator)
    /// give it to another client on the thread.
    enum Ask { case take, release, give(to: String) }

    /// Says where the window is, and asks of the seat what ask says; a free seat it is alone on, it takes, as a web
    /// tab does. Answers nil when presence could not be reached.
    @discardableResult
    func beat(client: String, thread: String, me: String?, stealth: Bool, ask: Ask? = nil) async -> Inaba_V1_HeartbeatResponse? {
        // An answer to a beat sent before the latest take or hand-over, or before the window moved to another thread,
        // is older than that one's, and would undo it.
        if ask != nil || thread != last?.thread { asks += 1 }
        last = (client, thread, me, stealth)
        let asked = asks
        let from = seat?.thread == thread ? seat?.driver ?? "" : ""
        guard let r = await heartbeat(client: client, thread: thread, stealth: stealth, ask: ask, from: from) else { return nil }
        guard asked == asks else { return r }
        // Set only when it differs: the More menu reads it, and redrawn at each beat, an open submenu closed.
        let present = r.present.filter { $0.userID != me }
        if present != people { people = present }
        // Another user's, unless the driver is one of this account's own clients: among the thread's and in no one
        // else's presence, as heldByOther in web/src/components/presence.tsx tells it. An administrator in stealth
        // is in neither.
        let other = !r.driver.isEmpty && r.driver != client
            && (!r.clients.contains(r.driver) || people.contains { $0.threadID == thread && $0.clients.contains(r.driver) })
        let now = thread.isEmpty ? nil : Seat(thread: thread, mine: r.driver == client, taken: !r.driver.isEmpty, byAnotherUser: other,
                                              driver: r.driver, watched: !r.clients.isEmpty)
        if now != seat { seat = now }
        return r
    }

    /// One heartbeat of client on thread, asking of the seat what ask says, from the driver this window saw. A free
    /// seat it is alone on, it takes: a copy of the auto-take in web/src/Thread.tsx (ThreadView's and useSideSeat's).
    private func heartbeat(client: String, thread: String, stealth: Bool, ask: Ask?, from: String) async -> Inaba_V1_HeartbeatResponse? {
        var req = Inaba_V1_HeartbeatRequest()
        (req.clientID, req.hostID, req.threadID) = (client, hostID, thread)
        switch ask {
        case .take: (req.take, req.from) = (true, from)
        case .release: req.release = true
        case .give(let to): (req.giveTo, req.from) = (to, from)
        case nil: break
        }
        guard var r = try? await inaba.presence.heartbeat(request: req).value() else { return nil }
        if ask == nil, !thread.isEmpty, r.driver.isEmpty, r.clients.isEmpty, !stealth {
            req.take = true
            if let taken = try? await inaba.presence.heartbeat(request: req).value() { r = taken }
        }
        return r
    }

    /// The window's last heartbeat, for asking of the seat of its thread.
    private var last: (client: String, thread: String, me: String?, stealth: Bool)?
    /// Counts takes, hand-overs and moves to another thread, so an answer to a beat sent before one is not applied after it.
    private var asks = 0

    /// Asks of the seat of the thread the window is on, as ask says; a take only where that is allowed
    /// (Seat.mayTake). Answers whether the window drives after.
    @discardableResult
    func askSeat(_ ask: Ask) async -> Bool {
        guard let seat, let last else { return false }
        await beat(client: last.client, thread: seat.thread, me: last.me, stealth: last.stealth, ask: ask)
        return self.seat?.mine == true
    }

    /// Says the window is on no thread, so its seat goes at once rather than when presence forgets it, as a web tab
    /// closing does.
    func leave() async {
        guard let last else { return }
        await beat(client: last.client, thread: "", me: last.me, stealth: last.stealth)
    }

    /// Holds the seat of a side chat's fork under a client id of its own, as the web's side pane does (useSideSeat in
    /// web/src/Thread.tsx): whoever else opens the fork finds it there and watches. Answers whether it drives the
    /// fork, false when presence could not be reached; nil before the window has said where it is.
    func sideSeat(fork: String, release: Bool = false) async -> Bool? {
        guard let last else { return nil }
        let client = last.client + ".side"
        guard let r = await heartbeat(client: client, thread: fork, stealth: last.stealth, ask: release ? .release : nil, from: "") else { return false }
        return r.driver == client
    }

    init(inaba: Inaba, hostID: String) {
        (self.inaba, self.hostID) = (inaba, hostID)
    }

    private var host: InabaHost { inaba.host(hostID) }

    func project(_ id: String) -> Inaba_V1_Project? { projects?.first { $0.id == id } }

    // MARK: Reading

    /// The threads and projects, unless a later read began meanwhile: that one has what is newer. Answers whether
    /// this read's threads are the ones now held.
    @discardableResult func refresh() async -> Bool {
        reads += 1
        let read = reads
        async let t = host.threads.listThreads(request: Inaba_V1_ListThreadsRequest()).result
        async let p = host.projects.listProjects(request: Inaba_V1_ListProjectsRequest()).result
        let (threadsRead, projectsRead) = await (t, p)
        // Cancelled, as the window moved on from it: nothing failed.
        guard read == reads, !Task.isCancelled else { return false }
        if case .success(let r) = projectsRead, r.projects != projects { projects = r.projects }
        switch threadsRead {
        case .success(let r):
            let list = newest(r.threads)
            if list != threads { threads = list }
            LiveActivities.update(hostID: hostID, threads: list)
            // Read again after failing: the server may have restarted meanwhile, forgetting the activities it followed.
            // One between two reads is told by the server's wake after it (Pusher.restarted).
            if failures > 0 { LiveActivities.resume() }
            (failures, error) = (0, "")
            return true
        case .failure(let e):
            failures += 1
            if failures == 1 {
                try? await Task.sleep(for: .seconds(1))
                if read == reads, !Task.isCancelled { return await refresh() }
                return false
            }
            error = Problem.describe(e)
            return false
        }
    }

    /// The account's marks and snoozes, and the host's agents: read when the window comes back.
    func refreshAccount() async {
        async let seen = inaba.presence.listThreadSeen(request: .with { $0.hostID = hostID }).result
        async let snoozed = inaba.notifications.listSnoozes(request: .with { $0.hostID = hostID }).result
        async let agents = host.threads.listProviders(request: Inaba_V1_ListProvidersRequest()).result
        if case .success(let r) = await seen {
            var m = marks ?? [:]
            // A mark made here while the list was on its way is kept when newer.
            for s in r.threads where s.seq > (m[s.threadID] ?? 0) { m[s.threadID] = s.seq }
            if m != marks { marks = m }
        }
        // Set only when changed: each set draws again what reads them, the open thread's More menu among them, which
        // closed the submenu open in it every half minute.
        if case .success(let r) = await snoozed, r.snoozes != snoozes.list { snoozes = Snoozes(r.snoozes) }
        if case .success(let r) = await agents, r.providers != providers { providers = r.providers }
    }

    func agentName(_ provider: String) -> String {
        providers?.first { $0.id == provider }?.shownName ?? provider
    }

    // MARK: Threads
    // The thread actions of the list and of the open thread alike. A failure is said through report, by whoever
    // asked (the open thread, over itself), or else in the list's alert.

    func setPinned(_ t: Inaba_V1_Thread, _ on: Bool, report: Report? = nil) async {
        relabel(t.id, "pinned", on)
        await update(t, report: report) { $0.pinned = on }
    }

    func setArchived(_ t: Inaba_V1_Thread, _ on: Bool, report: Report? = nil) async {
        relabel(t.id, "archived", on)
        await update(t, report: report) { $0.archived = on }
    }

    func rename(_ t: Inaba_V1_Thread, to title: String, report: Report? = nil) async {
        await update(t, report: report) { $0.title = title }
    }

    private func update(_ t: Inaba_V1_Thread, report: Report?, _ change: (inout Inaba_V1_UpdateThreadRequest) -> Void) async {
        var req = Inaba_V1_UpdateThreadRequest()
        req.threadID = t.id
        change(&req)
        await act(report) { _ = try await self.host.threads.updateThread(request: req).value() }
    }

    private func relabel(_ id: String, _ label: String, _ on: Bool) {
        guard let i = threads?.firstIndex(where: { $0.id == id }) else { return }
        threads?[i].labels[label] = on ? "true" : nil
    }

    func end(_ t: Inaba_V1_Thread) async {
        threads?.removeAll { $0.id == t.id }
        await act { _ = try await self.host.threads.deleteThread(request: .with { $0.threadID = t.id }).value() }
    }

    /// A copy through the turn holding seq (its latest event without), as a new thread; nil when it failed or
    /// another fork is on its way.
    func fork(_ t: Inaba_V1_Thread, at seq: UInt64? = nil, title: String = "", report: Report? = nil) async -> Inaba_V1_Thread? {
        guard !forking else { return nil }
        forking = true
        defer { forking = false }
        var made: Inaba_V1_Thread?
        await act(report) {
            made = try await self.host.threads.forkThread(request: .with { ($0.threadID, $0.seq, $0.title) = (t.id, seq ?? t.lastSeq, title) }).value()
        }
        return made
    }

    /// Brings in what was said in the thread's agent session elsewhere, as its CLI resumed in another terminal.
    func catchUp(_ t: Inaba_V1_Thread, report: Report? = nil) async {
        await act(report) { _ = try await self.host.threads.catchUp(request: .with { $0.threadID = t.id }).value() }
    }

    func markSeen(_ t: Inaba_V1_Thread) async {
        let seq = t.activitySeq
        guard seq > 0, (marks?[t.id] ?? 0) < seq else { return }
        marks?[t.id] = seq
        _ = await inaba.presence.markThreadSeen(request: .with { ($0.hostID, $0.threadID, $0.seq) = (hostID, t.id, seq) })
    }

    // shortcut: kept in this window only, as the web UI's: the server's marks only move forward. Add a server reset when unread should last.
    func markUnread(_ t: Inaba_V1_Thread) {
        guard marks != nil, t.activitySeq > 0 else { return }
        marks?[t.id] = t.activitySeq - 1
    }

    // MARK: Snoozes

    func snooze(_ kind: Inaba_V1_SnoozeKind, _ id: String, _ preset: SnoozePreset, report: Report? = nil) async {
        var s = Inaba_V1_Snooze()
        (s.hostID, s.kind, s.targetID) = (hostID, kind, id)
        if let until = preset.until() { s.until = .init(date: until) }
        await act(report) { _ = try await self.inaba.notifications.setSnooze(request: s).value() }
        await refreshAccount()
    }

    func unsnooze(_ kind: Inaba_V1_SnoozeKind, _ id: String, report: Report? = nil) async {
        await act(report) { _ = try await self.inaba.notifications.clearSnooze(request: .with { ($0.hostID, $0.kind, $0.targetID) = (self.hostID, kind, id) }).value() }
        await refreshAccount()
    }

    // MARK: Projects

    func setPinned(_ p: Inaba_V1_Project, _ on: Bool) async {
        repatch(p.id) { $0.pinned = on }
        await act { _ = try await self.host.projects.updateProject(request: .with { ($0.projectID, $0.pinned) = (p.id, on) }).value() }
    }

    func setArchived(_ p: Inaba_V1_Project, _ on: Bool) async {
        repatch(p.id) { $0.archived = on }
        await act { _ = try await self.host.projects.updateProject(request: .with { ($0.projectID, $0.archived) = (p.id, on) }).value() }
    }

    func remove(_ p: Inaba_V1_Project) async {
        projects?.removeAll { $0.id == p.id }
        await act { _ = try await self.host.projects.deleteProject(request: .with { $0.projectID = p.id }).value() }
    }

    private func repatch(_ id: String, _ change: (inout Inaba_V1_Project) -> Void) {
        guard let i = projects?.firstIndex(where: { $0.id == id }) else { return }
        change(&projects![i])
    }

    typealias Report = (String) -> Void

    /// Runs a change, says why it failed (through report, or in the list's alert), and reads the lists again either way.
    private func act(_ report: Report? = nil, _ body: () async throws -> Void) async {
        do {
            try await body()
        } catch {
            let why = Problem.describe(error)
            if let report { report(why) } else { problem = why }
        }
        await refresh()
    }
}
