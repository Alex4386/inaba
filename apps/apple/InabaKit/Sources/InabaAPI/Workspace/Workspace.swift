import Foundation
import InabaProto

/// What a thread is doing now, or how it was left: the web UI's threadState, for a row's second line.
public enum ThreadState: Equatable, Sendable {
    case asks
    /// In a turn: what the agent is doing, empty when it does not say.
    case working(String)
    /// Waiting on tasks its agent started in the background: what the first is for, and how many more.
    case waiting(String, Int)
    case background(UInt32)
    case failed
    case inTerminal
    case done
    case notStarted
}

extension Inaba_V1_Thread {
    /// In a turn, or with agents of a background workflow or tasks it waits on still running after it.
    public var isWorking: Bool { status == .running || backgroundAgents > 0 || !waitingFor.isEmpty }
    /// The last turn ended in an error; a new turn clears it.
    public var hasFailed: Bool { status == .idle && lastTurnFailed }
    // Labels are on when set to anything, as the web UI reads them.
    public var isPinned: Bool { !(labels["pinned"] ?? "").isEmpty }
    public var isArchived: Bool { !(labels["archived"] ?? "").isEmpty }
    /// When the conversation last moved, or when the thread was made.
    public var lastActive: Date { hasUpdatedAt ? updatedAt.date : createdAt.date }

    public var state: ThreadState {
        if status == .waiting { return .asks }
        if status == .running { return .working(activity) }
        // What it waits on rather than done: the agent goes on once the task ends.
        if let first = waitingFor.first { return .waiting(first, waitingFor.count - 1) }
        if backgroundAgents > 0 { return .background(backgroundAgents) }
        if hasFailed { return .failed }
        if mode == .terminal { return .inTerminal }
        return activitySeq > 0 ? .done : .notStarted
    }

    /// Unread when the conversation moved past the mark; a thread never opened is unread once it has any.
    /// Without the marks (nil, not read yet) nothing is unread, rather than everything.
    public func isUnread(marks: [String: UInt64]?) -> Bool {
        guard let marks else { return false }
        return activitySeq > (marks[id] ?? 0)
    }
}

/// Threads last active first, by id where that was the same moment, as every list of the web UI draws them.
public func newest(_ threads: [Inaba_V1_Thread]) -> [Inaba_V1_Thread] {
    threads.sorted { ($0.lastActive, $1.id) > ($1.lastActive, $0.id) }
}

/// Pinned threads first, each part keeping its order.
public func pinnedFirst(_ threads: [Inaba_V1_Thread]) -> [Inaba_V1_Thread] {
    threads.filter(\.isPinned) + threads.filter { !$0.isPinned }
}

/// A thread of one of the account's hosts, in a list of every host's: the watch's and Inaba Yoke's Recent.
public struct HostThread: Identifiable, Hashable {
    public let host: Inaba_V1_Host
    public var thread: Inaba_V1_Thread
    public var id: String { host.id + "/" + thread.id }

    public init(host: Inaba_V1_Host, thread: Inaba_V1_Thread) {
        (self.host, self.thread) = (host, thread)
    }
}

/// Every host's threads last active first, by host and thread where that was the same moment.
public func newest(_ threads: [HostThread]) -> [HostThread] {
    threads.sorted { ($0.thread.lastActive, $1.id) > ($1.thread.lastActive, $0.id) }
}

/// Every host's threads in one list, as Recent draws them on the watch, the iPhone and Android (RecentThreads in
/// ThreadMeta.kt is this in Kotlin: a change to one is a change to the other): those asking for an answer, then those
/// working, then the rest, each last active first. Archived ones are left out, and of the rest only the latest few:
/// Recent is for what is going on now.
public struct RecentThreads: Equatable {
    public let asks: [HostThread]
    public let working: [HostThread]
    public let earlier: [HostThread]
    /// How many of the rest are past the limit.
    public let more: Int

    public init(_ threads: [HostThread], limit: Int) {
        let list = newest(threads).filter { !$0.thread.isArchived }
        asks = list.filter { $0.thread.status == .waiting }
        working = list.filter { $0.thread.status != .waiting && $0.thread.isWorking }
        let rest = list.filter { $0.thread.status != .waiting && !$0.thread.isWorking }
        earlier = Array(rest.prefix(max(limit, 0)))
        more = rest.count - earlier.count
    }
}

public enum ProjectSort: String, CaseIterable, Sendable {
    case recent, name, created
}

/// Projects pinned first, then by the order chosen: recent puts the one whose threads were last active
/// first, a project with none by when it was added.
public func sortProjects(_ projects: [Inaba_V1_Project], threads: [Inaba_V1_Thread], by sort: ProjectSort) -> [Inaba_V1_Project] {
    var last: [String: Date] = [:]
    if sort == .recent {
        for t in threads { last[t.projectID] = max(last[t.projectID] ?? .distantPast, t.lastActive) }
    }
    let key = { (p: Inaba_V1_Project) in sort == .recent ? (last[p.id] ?? p.createdAt.date) : p.createdAt.date }
    return projects.sorted { a, b in
        if a.pinned != b.pinned { return a.pinned }
        if sort == .name {
            let c = a.name.localizedStandardCompare(b.name)
            if c != .orderedSame { return c == .orderedAscending }
        } else if key(a) != key(b) {
            return key(a) > key(b)
        }
        return a.name.localizedStandardCompare(b.name) == .orderedAscending
    }
}

/// How long a snooze lasts, as the web UI offers it.
public enum SnoozePreset: CaseIterable, Sendable {
    case hour, tomorrow, week, forever

    /// When it wakes, from now, in local time; nil for never.
    public func until(from now: Date = .now, calendar: Calendar = .current) -> Date? {
        switch self {
        case .hour: return now.addingTimeInterval(3600)
        // The next calendar day at 09:00 on the wall clock, across DST too.
        case .tomorrow:
            let day = calendar.date(byAdding: .day, value: 1, to: calendar.startOfDay(for: now))!
            return calendar.date(bySettingHour: 9, minute: 0, second: 0, of: day)
        case .week: return calendar.date(byAdding: .day, value: 7, to: now)
        case .forever: return nil
        }
    }
}

/// A snooze in force: when it wakes, nil for never.
public struct Muted: Equatable, Sendable {
    public let until: Date?
}

/// The account's snoozes on a host: a snoozed thread or project stays quiet about finished turns.
public struct Snoozes: Sendable {
    public let list: [Inaba_V1_Snooze]

    public init(_ list: [Inaba_V1_Snooze] = []) { self.list = list }

    public func find(_ kind: Inaba_V1_SnoozeKind, _ id: String, now: Date = .now) -> Muted? {
        guard let s = list.first(where: { $0.kind == kind && $0.targetID == id && !($0.hasUntil && $0.until.date <= now) }) else { return nil }
        return Muted(until: s.hasUntil ? s.until.date : nil)
    }

    public func thread(_ id: String) -> Muted? { find(.thread, id) }
    public func project(_ id: String) -> Muted? { find(.project, id) }
}

extension Inaba_V1_Provider {
    /// Its name as the host shows it, or its id without one.
    public var shownName: String { displayName.isEmpty ? id : displayName }
}

extension Inaba_V1_User {
    public var shownName: String { displayName.isEmpty ? name : displayName }
}

extension Data {
    /// The bytes a base64 data: URL holds (a host's, a project's, an agent's picture); nil for anything else.
    public init?(dataURL url: String) {
        guard url.hasPrefix("data:"), let comma = url.firstIndex(of: ","), url[..<comma].hasSuffix(";base64") else { return nil }
        self.init(base64Encoded: String(url[url.index(after: comma)...]))
    }
}

/// Whether git would take a branch name, so a typo shows before the thread starts.
/// The host has the final say: it asks git (checkBranchName in internal/host/git.go) and answers with git's reason.
/// shortcut: a simplified `git check-ref-format --branch` written again in Swift; move it to libinaba's yoke subset once that lands.
public func validBranchName(_ name: String) -> Bool {
    name != "" && name != "@"
        && name.range(of: #"[\s~^:?*\[\\\x{00}-\x{1f}\x{7f}]"#, options: .regularExpression) == nil
        && name.range(of: #"\.\.|@\{|//|/\.|^[-./]|[./]$|\.lock$|\.lock/"#, options: .regularExpression) == nil
}

/// A web UI address in the app: …/hosts/{host}[/threads/{thread} | /projects/{project}[/threads]], the server's
/// own or yoke's (me.alex4386.inaba://hosts/…).
public struct WorkspaceRoute: Equatable, Sendable {
    public let host: String
    public var thread: String?
    public var project: String?
    /// The project's list of threads, rather than starting a thread in it.
    public var projectThreads = false

    public init?(_ url: URL) {
        let parts = ([url.host()].compactMap { $0 } + url.pathComponents).filter { $0 != "/" }
        guard let h = parts.firstIndex(of: "hosts"), parts.count > h + 1 else { return nil }
        host = parts[h + 1]
        if parts.count > h + 3 {
            switch parts[h + 2] {
            case "threads": thread = parts[h + 3]
            case "projects":
                project = parts[h + 3]
                projectThreads = parts.count > h + 4 && parts[h + 4] == "threads"
            default: break
            }
        }
    }
}

/// What a window shows for the thread it was asked for, by id, as a notification or a link names it before the host
/// or its threads have been read.
public enum ThreadPick: Equatable, Sendable {
    /// None was asked for.
    case unpicked
    /// The host or its threads are still being read, or none of those reads began after it was asked for.
    case loading
    /// A read that began after it was asked for did not have it: ended, removed, or never this host's.
    case gone
    case thread(Inaba_V1_Thread)
}

/// - parameter hostKnown: the host has been read, which the thread's screen needs as well.
/// - parameter readSince: a read of the threads that began after this id was asked for has landed, so a new thread
///   or one a notification names is not taken as gone from a list read before it.
public func pickThread(_ id: String, in threads: [Inaba_V1_Thread]?, hostKnown: Bool, readSince: Bool) -> ThreadPick {
    guard !id.isEmpty else { return .unpicked }
    guard hostKnown, let threads else { return .loading }
    if let t = threads.first(where: { $0.id == id }) { return .thread(t) }
    return readSince ? .gone : .loading
}
