import Foundation
import InabaAPI
#if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
import ActivityKit
import InabaActivity
#endif

/// A Live Activity for a turn sent from yoke, on iPhone and iPad (the Mac has none): started here, with the
/// thread's title and host. Its push token goes through the device's push relay to the server, which pushes the
/// turn's state, the thread's title and the host's name with it as they change, sealed to the device's key, and
/// forgets it when the turn ends or the server restarts: each time yoke registers for notifications (each time it
/// comes to the front) it gives every running one again.
/// While yoke is open and reads the thread, it moves the activity on itself.
@MainActor
enum LiveActivities {
    #if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
    /// Activities whose push tokens are watched this launch.
    private static var followed: Set<String> = []
    /// Started this launch and not yet seen in their turn, with the thread's activitySeq before it: a list read
    /// before the turn began says done, and has no more than that.
    private static var fresh: [String: UInt64] = [:]
    /// The state last set here, so each read does not set it again.
    private static var shown: [String: TurnState] = [:]
    /// Each thread's relevanceScore, by "host/thread": when it was last opened here, so the Dynamic Island shows the
    /// thread viewed last of those with an activity. A relaunch forgets it, and each activity keeps the score it has.
    /// shortcut: the server's pushes (internal/pushrelay activityPayload) carry no relevance-score, which ActivityKit may
    /// take as 0 while yoke is in the background; yoke's next update in the front sets it again. If that shows wrong on a
    /// device, the device would have to give the relay its score.
    private static var viewedAt: [String: Double] = [:]
    #endif

    /// A thread was opened: its activity, if it has one, goes to the Dynamic Island, its state and timer as they are.
    static func viewed(hostID: String, threadID: String) {
        #if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
        let score = Date().timeIntervalSince1970
        viewedAt[hostID + "/" + threadID] = score
        for a in of(hostID: hostID, threadID: threadID) where a.activityState == .active || a.activityState == .stale {
            // The state last set here, if any: an update still on its way would otherwise be undone by the older one.
            let content = ActivityContent(state: shown[a.id].map { ThreadActivity.ContentState($0) } ?? a.content.state, staleDate: a.content.staleDate, relevanceScore: score)
            Task { await a.update(content) }
        }
        #endif
    }

    /// A turn was sent from yoke: the thread's activity, in place of one it had. seq is the thread's activitySeq
    /// before the turn was sent.
    static func start(host: Inaba_V1_Host, threadID: String, title: String, seq: UInt64) {
        #if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
        guard ActivityAuthorizationInfo().areActivitiesEnabled else { return }
        let had = of(hostID: host.id, threadID: threadID)
        let state = TurnState(phase: .working, at: Date().timeIntervalSince1970)
        let attributes = ThreadActivity(hostID: host.id, threadID: threadID, title: title, hostName: host.name, started: state.at)
        // What the thread had goes once this one is there: one refused, as in the background, leaves it what it had.
        guard let a = try? Activity.request(attributes: attributes, content: .init(state: .init(state), staleDate: nil, relevanceScore: viewedAt[host.id + "/" + attributes.threadID] ?? 0), pushType: .token) else { return }
        clear(had)
        fresh[a.id] = seq
        shown[a.id] = state
        follow(a)
        #endif
    }

    /// yoke is leaving the screen with a thread open whose agent is still at it: the thread goes on in the Dynamic Island
    /// and on the Lock Screen, as one sent from yoke does, timed from when its turn began. One it has already is left as it is.
    static func carry(host: Inaba_V1_Host, thread: Inaba_V1_Thread, title: String, since: Date?) {
        #if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
        let phase = thread.turnPhase
        let had = of(hostID: host.id, threadID: thread.id)
        guard phase == .working || phase == .waiting || phase == .needsYou, ActivityAuthorizationInfo().areActivitiesEnabled,
              !had.contains(where: { $0.activityState == .active || $0.activityState == .stale })
        else { return }
        let state = thread.turnState(at: (since ?? Date()).timeIntervalSince1970)
        let attributes = ThreadActivity(hostID: host.id, threadID: thread.id, title: title, hostName: host.name, started: state.at)
        guard let a = try? Activity.request(attributes: attributes, content: .init(state: .init(state), staleDate: nil, relevanceScore: viewedAt[host.id + "/" + attributes.threadID] ?? 0), pushType: .token) else { return }
        // One whose turn ended is still on the Lock Screen: it goes as this one comes, so the thread has one.
        clear(had)
        shown[a.id] = state
        follow(a)
        #endif
    }

    /// Gives the server every running activity again, as it keeps them in memory alone: once the device is registered.
    static func resume() {
        #if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
        // Ended ones stay on the Lock Screen a while, but the server has nothing more to push to them.
        for a in Activity<ThreadActivity>.activities where a.activityState == .active || a.activityState == .stale {
            follow(a)
            if let token = a.pushToken { send(token, a) }
        }
        #endif
    }

    /// A host's threads as just read: each activity of theirs moved to its thread's state, ended once the turn has.
    static func update(hostID: String, threads: [Inaba_V1_Thread]) {
        #if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
        for a in Activity<ThreadActivity>.activities where a.attributes.hostID == hostID && (a.activityState == .active || a.activityState == .stale) {
            guard let t = threads.first(where: { $0.id == a.attributes.threadID }) else { continue }
            let phase = t.turnPhase
            let ended = phase == .done || phase == .failed
            if let seq = fresh[a.id] {
                if ended, t.activitySeq <= seq { continue }
                fresh[a.id] = nil
            }
            // Its content as it is, as a relaunch forgets shown: setting the same phase again would restart its timer.
            var state = t.turnState(at: Date().timeIntervalSince1970)
            let current = shown[a.id].flatMap({ $0.phase == phase ? $0 : nil }) ?? a.content.state.turn(key: { PushKey.load(group: Pusher.group) })
            // The host's name the server pushed stays: the thread's row has none.
            state.hostName = current?.hostName
            if let current, current.phase == phase {
                state.at = current.at
                if current == state {
                    shown[a.id] = state
                    continue
                }
            }
            shown[a.id] = state
            let content = ActivityContent(state: ThreadActivity.ContentState(state), staleDate: nil, relevanceScore: viewedAt[hostID + "/" + t.id] ?? a.content.relevanceScore)
            // Left on the Lock Screen a while, as the server's own end leaves it.
            Task {
                if ended { await a.end(content, dismissalPolicy: .after(Date().addingTimeInterval(15 * 60))) } else { await a.update(content) }
            }
        }
        #endif
    }

    /// The Live Activity's Stop, run here, yoke being launched for it alone if need be. The host lets one's own devices
    /// stop a turn whichever of them drives; someone else's seat refuses it.
    static func stop(hostID: String, threadID: String) async throws {
        guard let inaba = Pusher.shared.signedIn else { return }
        // The turn only, as no question fits the Lock Screen: background work goes on, stopped from the thread.
        _ = try await inaba.host(hostID).threads.interrupt(request: .with { $0.threadID = threadID }).value()
    }

    /// Signed out: the key is gone, so nothing pushed could be opened.
    static func endAll() {
        #if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
        for a in Activity<ThreadActivity>.activities { Task { await a.end(nil, dismissalPolicy: .immediate) } }
        #endif
    }

    #if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
    /// A thread's activities, the ended ones the Lock Screen still shows too.
    private static func of(hostID: String, threadID: String) -> [Activity<ThreadActivity>] {
        Activity<ThreadActivity>.activities.filter { $0.attributes.hostID == hostID && $0.attributes.threadID == threadID }
    }

    /// Takes activities off the screen at once, for the one that takes their place.
    private static func clear(_ activities: [Activity<ThreadActivity>]) {
        for a in activities { Task { await a.end(nil, dismissalPolicy: .immediate) } }
    }

    /// Each token the activity is given, to the server; the watch ends with the activity.
    private static func follow(_ a: Activity<ThreadActivity>) {
        guard followed.insert(a.id).inserted else { return }
        Task {
            for await token in a.pushTokenUpdates { send(token, a) }
            followed.remove(a.id)
            fresh[a.id] = nil
            shown[a.id] = nil
        }
    }

    private static func send(_ token: Data, _ a: Activity<ThreadActivity>) {
        Task { await Pusher.shared.follow(activityToken: token, host: a.attributes.hostID, thread: a.attributes.threadID, since: a.attributes.started) }
    }
    #endif
}

#if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
extension Inaba_V1_Thread {
    /// Where its turn is, as the server pushes it (phaseOf): from its row's state, so background agents and
    /// tasks it waits on are waiting, not done.
    var turnPhase: TurnState.Phase {
        switch state {
        case .asks: .needsYou
        case .working: .working
        case .waiting, .background: .waiting
        case .failed: .failed
        default: .done
        }
    }

    /// Its turn's state from its row, its background agents and what it is doing or waits on with it, the phase begun at at.
    func turnState(at: Double) -> TurnState {
        let activity: String
        switch state {
        case .working(let what): activity = what
        case .waiting(let first, _): activity = first
        default: activity = ""
        }
        return TurnState(phase: turnPhase, at: at, agentsRunning: Int(backgroundAgents), agentsTotal: Int(backgroundAgentsTotal), activity: activity, title: title)
    }
}
#endif
