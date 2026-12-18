import ActivityKit
import InabaActivity
import OSLog
import SwiftUI
import WidgetKit

@main
struct InabaYokeActivity: WidgetBundle {
    var body: some Widget { TurnActivity() }
}

/// A thread's turn, sent from yoke, on the Lock Screen and in the Dynamic Island, laid out as Clock's timer is: its control
/// at the start (Stop, while the agent works), how long it has been at it large at the end under where it is, and the thread.
struct TurnActivity: Widget {
    /// The width of each side of the compact island: the timer's under ten minutes, 0:00, in the island's 17-point digits,
    /// as narrow as Clock's own. Left to itself the timer asks for far more, and room for 00:00 or hours made the island
    /// wide and empty beside the mark.
    static let compact: CGFloat = 40

    var body: some WidgetConfiguration {
        ActivityConfiguration(for: ThreadActivity.self) { context in
            LockScreen(context: context)
        } dynamicIsland: { context in
            let turn = Turn(context.state)
            return DynamicIsland {
                // The Lock Screen's banner, the same in the island.
                DynamicIslandExpandedRegion(.bottom) {
                    Banner(turn: turn, attributes: context.attributes).padding(.horizontal, 6)
                }
            } compactLeading: {
                // Both sides as wide, as the system pads the narrower to the wider anyway; each holds to its outer edge.
                Mark(turn: turn, size: 20).accessibilityLabel(Text(verbatim: "Inaba"))
                    .frame(width: Self.compact, alignment: .leading)
            } compactTrailing: {
                Group {
                    // The left side already shows the state's glyph: past the timer, the right one says it in words.
                    if let until = turn.until {
                        Text(timerInterval: Date.now...max(until, .now), countsDown: true)
                            .monospacedDigit().multilineTextAlignment(.trailing).minimumScaleFactor(0.6)
                            .foregroundStyle(turn.mark.1)
                            .frame(width: Self.compact, alignment: .trailing)
                    } else if turn.timed, let since = turn.since {
                        // Past ten minutes, and more past an hour, it is wider than the side: smaller, rather than cut short.
                        Text(timerInterval: since...Date.distantFuture, countsDown: false)
                            .monospacedDigit().multilineTextAlignment(.trailing).minimumScaleFactor(0.6)
                        .frame(width: Self.compact, alignment: .trailing)
                    } else {
                        turn.phaseTitle.font(.caption.weight(.semibold)).foregroundStyle(turn.mark.1).lineLimit(1).fixedSize()
                            .frame(minWidth: Self.compact, alignment: .trailing)
                    }
                }
            } minimal: {
                Mark(turn: turn, size: 18)
            }
            // The line round the island in the dark, in the turn's colour (HIG).
            .keylineTint(turn.mark.1)
            .widgetURL(context.attributes.url)
        }
        // The small one too: the Apple Watch's Smart Stack, and CarPlay.
        .supplementalActivityFamilies([.small])
    }
}

/// The Lock Screen's, or the small one in the Apple Watch's Smart Stack (and CarPlay): the mark, the thread and where
/// the turn is, and its timer; no Stop on the watch, where a tap opens the thread on the phone.
private struct LockScreen: View {
    let context: ActivityViewContext<ThreadActivity>
    @Environment(\.activityFamily) private var family

    var body: some View {
        let turn = Turn(context.state)
        Group {
            if family == .small {
                // The watch's Smart Stack and CarPlay: where the turn is over its track, the thread under it.
                VStack(alignment: .leading, spacing: 6) {
                    HStack(alignment: .firstTextBaseline) {
                        turn.phaseTitle.font(.headline).foregroundStyle(turn.mark.1).lineLimit(1).contentTransition(.opacity)
                        Spacer(minLength: 4)
                        Elapsed(turn: turn).font(.caption2.weight(.semibold))
                    }
                    Track(turn: turn, tint: turn.mark.1)
                    Text(verbatim: turn.title(context.attributes)).font(.caption2).foregroundStyle(.secondary).lineLimit(1)
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 8)
            } else {
                Banner(turn: turn, attributes: context.attributes).padding(16)
            }
        }
        .widgetURL(context.attributes.url)
    }
}

/// inaba's purple, its icon's, for a turn at work. The background stays the system's (HIG: light or dark with the
/// appearance, and a person's own Lock Screen); the turn's colour is in its track and words, as HIG asks for.
private enum Brand {
    static let tint = Color(.displayP3, red: 0.5, green: 0.3, blue: 1)
}

/// The Lock Screen's: the host and how long the turn has gone on, where it is in large words over what the agent does,
/// the turn's track, and the thread with Stop.
private struct Banner: View {
    let turn: Turn
    let attributes: ThreadActivity

    var body: some View {
        let (symbol, tint) = turn.mark
        VStack(alignment: .leading, spacing: 10) {
            // The computer the turn runs on, and how long it has gone on.
            HStack {
                Label { Text(verbatim: turn.hostName(attributes)) } icon: { Image(systemName: "desktopcomputer") }
                    .lineLimit(1)
                Spacer(minLength: 8)
                Elapsed(turn: turn)
            }
            .font(.caption.weight(.semibold))
            .foregroundStyle(.secondary)
            // The thread and where its turn is, with Stop across from it.
            HStack(spacing: 12) {
                Image(systemName: symbol)
                    .font(.system(size: 18, weight: .semibold))
                    .foregroundStyle(tint)
                    .frame(width: 40, height: 40)
                    .background(tint.opacity(0.18), in: .circle)
                    .contentTransition(.symbolEffect(.replace))
                    // Round it, how far its background agents are: the share of them done.
                    .overlay {
                        if let agents = turn.state?.agents, !turn.ended {
                            Circle().trim(from: 0, to: CGFloat(agents.finished) / CGFloat(agents.total))
                                .stroke(tint, style: StrokeStyle(lineWidth: 3, lineCap: .round))
                                .rotationEffect(.degrees(-90))
                                .animation(.smooth, value: agents.finished)
                        }
                    }
                VStack(alignment: .leading, spacing: 1) {
                    Text(verbatim: turn.title(attributes)).font(.headline).lineLimit(1)
                    turn.phaseTitle.font(.subheadline).foregroundStyle(tint).lineLimit(1).contentTransition(.opacity)
                }
                Spacer(minLength: 8)
                if turn.running {
                    Button(intent: StopTurnIntent(hostID: attributes.hostID, threadID: attributes.threadID)) {
                        Round(symbol: "stop.fill", tint: .red)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text("Stop"))
                }
                // What the host will do by itself: sent now, or called off.
                switch turn.planned {
                case .continue:
                    Button(intent: PlanIntent(hostID: attributes.hostID, threadID: attributes.threadID, action: .sendNow)) {
                        Round(symbol: "arrow.up", tint: tint)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text("Send Now"))
                    Button(intent: PlanIntent(hostID: attributes.hostID, threadID: attributes.threadID, action: .cancelContinue)) {
                        Round(symbol: "xmark", tint: .secondary)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text("Cancel"))
                case .resume:
                    Button(intent: PlanIntent(hostID: attributes.hostID, threadID: attributes.threadID, action: .cancelResume)) {
                        Round(symbol: "xmark", tint: .secondary)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text("Cancel"))
                case nil:
                    EmptyView()
                }
            }
            // What it does now, in a line: its background agents, or the agent's own step.
            if turn.hasDetail {
                // Its icon under the mark, its words under the title.
                HStack(spacing: 12) {
                    Image(systemName: turn.detailSymbol).frame(width: 40)
                    turn.detail.lineLimit(1).contentTransition(.opacity)
                }
                .font(.footnote)
                .foregroundStyle(.secondary)
            }
        }
    }
}

/// A button of the banner's, a symbol in a circle of its colour, as wide as the mark across from it.
private struct Round<S: ShapeStyle>: View {
    let symbol: String
    let tint: S

    var body: some View {
        Image(systemName: symbol)
            .font(.system(size: 14, weight: .bold))
            .foregroundStyle(tint)
            .frame(width: 40, height: 40)
            .background(tint.opacity(0.18), in: .circle)
    }
}

/// How long the turn has gone on, while it does, or how long until the host goes on with it by itself; nothing else
/// once it ends.
private struct Elapsed: View {
    let turn: Turn

    var body: some View {
        if let until = turn.until {
            Text(timerInterval: Date.now...max(until, .now), countsDown: true)
                .monospacedDigit().multilineTextAlignment(.trailing).frame(maxWidth: 70, alignment: .trailing)
        } else if turn.timed, let since = turn.since {
            Text(timerInterval: since...Date.distantFuture, countsDown: false)
                .monospacedDigit().multilineTextAlignment(.trailing).frame(maxWidth: 70, alignment: .trailing)
        }
    }
}

/// The turn's way, from sent to its end: sent, the agent at work (or a question for the person, or waiting on its
/// tasks), done or failed. The way fills as it goes, the second leg as its background agents finish; the stop it is
/// at stands out. Each update moves it, as the system animates a Live Activity's changes.
private struct Track: View {
    let turn: Turn
    let tint: Color

    var body: some View {
        HStack(spacing: 4) {
            // The message the turn began with.
            stop("text.bubble.fill", at: false)
            leg(1)
            stop(turn.middle, at: !turn.ended)
            if let agents = turn.state?.agents, !turn.ended, agents.total <= 8 {
                // One piece an agent, filled as each finishes.
                HStack(spacing: 2) {
                    ForEach(0..<agents.total, id: \.self) { i in
                        Capsule().fill(i < agents.finished ? tint : tint.opacity(0.2)).frame(height: 4)
                    }
                }
            } else {
                leg(turn.secondLeg)
            }
            stop(turn.end, at: turn.ended)
        }
        // Room for the ring round the stop it is at, at either end.
        .padding(.horizontal, 4)
        .animation(.smooth(duration: 1.2), value: turn.secondLeg)
        .accessibilityElement()
        .accessibilityLabel(turn.phaseTitle)
    }

    private func leg(_ filled: Double) -> some View {
        Capsule().fill(tint.opacity(0.2))
            .overlay(alignment: .leading) { Capsule().fill(tint).scaleEffect(x: filled, anchor: .leading) }
            .frame(height: 4)
    }

    private func stop(_ symbol: String, at: Bool) -> some View {
        Image(systemName: symbol)
            .font(.system(size: at ? 11 : 9, weight: .bold))
            .frame(width: at ? 24 : 18, height: at ? 24 : 18)
            .background(tint.opacity(at ? 1 : 0.2), in: .circle)
            .foregroundStyle(at ? AnyShapeStyle(.white) : AnyShapeStyle(tint))
            .overlay { if at { Circle().stroke(tint.opacity(0.3), lineWidth: 4).padding(-4) } }
            .contentTransition(.symbolEffect(.replace))
    }
}

/// Where the turn is at a glance, as its own symbol: the agent at work, waiting, a question for the person, done or
/// failed; while background agents run, at work in a ring that fills as they finish.
private struct Mark: View {
    let turn: Turn
    let size: CGFloat

    var body: some View {
        let (name, color) = turn.mark
        let glyph = Image(systemName: name).foregroundStyle(color).contentTransition(.symbolEffect(.replace))
        if let agents = turn.state?.agents {
            ZStack {
                Circle().stroke(color.opacity(0.25), lineWidth: size * 0.09)
                Circle().trim(from: 0, to: CGFloat(agents.finished) / CGFloat(agents.total))
                    .stroke(color, style: StrokeStyle(lineWidth: size * 0.09, lineCap: .round))
                    .rotationEffect(.degrees(-90))
                glyph.font(.system(size: size * 0.4, weight: .semibold))
            }
            .frame(width: size, height: size)
            .accessibilityElement()
            .accessibilityLabel(Text("Running background agents (\(agents.finished)/\(agents.total))"))
        } else {
            glyph.font(.system(size: size * 0.7, weight: .semibold))
                .frame(width: size, height: size)
                .accessibilityHidden(true)
        }
    }
}

/// The state shown: opened with the device's key when the server pushed it sealed. Should that fail (no key yet,
/// or the device not unlocked since it started), the turn shows as working, with no time; why is logged, to be
/// told apart in Console: the key not there, or the state not sealed to it.
private struct Turn {
    let state: TurnState?

    init(_ content: ThreadActivity.ContentState) {
        let keys = PushKey.forActivity(group: "group.me.alex4386.inaba.yoke")
        state = content.turn { keys }
        if state == nil, content.sealed != nil {
            Logger(subsystem: "me.alex4386.inaba.yoke.activity", category: "turn")
                .error("could not open the turn's state: \(keys.p256 == nil ? "no Secure Enclave key in the group" : "not sealed to this device's key", privacy: .public)")
        }
    }

    /// The thread's title and the host's name as the server last pushed them, renamed since the activity began; else its own.
    func title(_ attributes: ThreadActivity) -> String { state?.title ?? attributes.title }
    func hostName(_ attributes: ThreadActivity) -> String { state?.hostName ?? attributes.hostName }

    /// A turn is under way, so it can be stopped; while waiting on a task the turn has ended, and Stop has nothing to stop.
    var running: Bool { state?.phase == .working }

    /// Whether it shows the elapsed timer: while working or waiting, and not opened, as it goes on as working.
    var timed: Bool { state.map { $0.phase == .working || $0.phase == .waiting } ?? true }

    /// When the phase began, as the host says: the timer counts from it. nil when it does not say, and -:-- shows.
    var since: Date? { state?.at.map(Date.init(timeIntervalSince1970:)) }

    /// Whether the turn has ended, done or failed.
    var ended: Bool { state?.phase == .done || state?.phase == .failed }

    /// What the host will do by itself once the turn is over, while it is still to come.
    var planned: TurnState.Planned? { until == nil ? nil : state?.planned }

    /// When it will, if it still is to come.
    var until: Date? {
        guard state?.planned != nil, let until = state?.until.map(Date.init(timeIntervalSince1970:)), until > .now else { return nil }
        return until
    }

    /// The track's middle stop: the agent at work, a question for the person, or its tasks waited on.
    var middle: String {
        switch state?.phase {
        case .needsYou: "questionmark"
        case .waiting: "clock"
        default: "hourglass"
        }
    }

    /// The track's last stop: done, or failed.
    var end: String { state?.phase == .failed ? "exclamationmark" : "checkmark" }

    /// How far the second leg is: its background agents' share finished while some run, all of it once ended.
    var secondLeg: Double {
        if ended { return 1 }
        if let agents = state?.agents { return Double(agents.finished) / Double(agents.total) }
        return 0
    }

    /// Where the turn is, as the banner's large words.
    var phaseTitle: Text {
        switch planned {
        case .resume: return Text("Quota Exceeded")
        case .continue: return Text("Continuing…")
        case nil: break
        }
        return switch state?.phase {
        case .needsYou: Text("Needs you")
        case .waiting: Text("Waiting…")
        case .done: Text("Done")
        case .failed: Text("Failed")
        case .working, nil: Text("Working…")
        }
    }

    /// Under it: how far its background agents are, else what the agent is doing.
    /// The symbol for what it does now: its background agents, the question it asks, or the agent's own step.
    var detailSymbol: String {
        if planned == .continue { return "text.bubble" }
        if state?.agents != nil { return "square.stack.3d.up" }
        return state?.phase == .needsYou ? "questionmark.circle" : "apple.terminal"
    }

    /// Whether there is anything to say of what it does now.
    var hasDetail: Bool { planned == .continue ? !(state?.activity ?? "").isEmpty : !ended && (state?.agents != nil || !(state?.activity ?? "").isEmpty) }

    var detail: Text {
        // The suggestion the host will send.
        if planned == .continue, let activity = state?.activity { return Text(verbatim: activity) }
        if let agents = state?.agents, !ended { return Text("Running background agents (\(agents.finished)/\(agents.total))") }
        if let activity = state?.activity, !activity.isEmpty, !ended { return Text(verbatim: activity) }
        return Text(verbatim: "")
    }

    /// The mark's symbol and colour for where the turn is.
    var mark: (String, Color) {
        switch planned {
        case .resume: return ("gauge.with.dots.needle.100percent", .orange)
        case .continue: return ("arrow.uturn.forward.circle.fill", Brand.tint)
        case nil: break
        }
        return switch state?.phase {
        case .needsYou: ("questionmark.bubble.fill", .blue)
        case .failed: ("exclamationmark.circle.fill", .red)
        case .done: ("checkmark.circle.fill", .green)
        case .waiting: ("clock", .orange)
        // An hourglass for a turn at work: a Live Activity cannot turn a throbber (Apple DTS, forum thread 757696).
        case .working, nil: ("hourglass", Brand.tint)
        }
    }
}
