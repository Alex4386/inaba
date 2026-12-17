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
            let turn = Turn(context.state)
            HStack(alignment: .center, spacing: 12) {
                Control(turn: turn, attributes: context.attributes, size: 46)
                // The thread, its host and where the turn is, down the side: over the timer, where the turn is took the
                // width the thread's name needed, and a stack of them showed a few letters of each.
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: turn.title(context.attributes)).font(.headline).lineLimit(2).truncationMode(.tail)
                    Text(verbatim: turn.hostName(context.attributes)).font(.subheadline).foregroundStyle(.secondary).lineLimit(1)
                    turn.words.font(.caption.weight(.medium)).lineLimit(1).contentTransition(.opacity)
                }
                Spacer(minLength: 8)
                Clock(turn: turn, size: 30, words: false)
            }
            .padding()
            .widgetURL(context.attributes.url)
        } dynamicIsland: { context in
            let turn = Turn(context.state)
            return DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    // The mark at its box's start, in line with the bottom row's, where centred it stood in from it.
                    Control(turn: turn, attributes: context.attributes, size: 50, mark: .leading)
                        .padding(.leading, 4)
                        .frame(maxHeight: .infinity, alignment: .center)
                }
                DynamicIslandExpandedRegion(.trailing) {
                    Clock(turn: turn, size: 36)
                        .padding(.trailing, 4)
                        .frame(maxHeight: .infinity, alignment: .center)
                }
                DynamicIslandExpandedRegion(.bottom) {
                    // The thread over its host, each on lines of its own: side by side a long title pushed the host out
                    // of sight. No second mark here: the one at the start says it is inaba's, and where the turn is.
                    VStack(alignment: .leading, spacing: 1) {
                        Text(verbatim: turn.title(context.attributes)).font(.subheadline.weight(.semibold)).lineLimit(2).truncationMode(.tail)
                        Text(verbatim: turn.hostName(context.attributes)).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 4)
                }
            } compactLeading: {
                // Both sides as wide, as the system pads the narrower to the wider anyway; each holds to its outer edge.
                Mark(turn: turn, size: 20).accessibilityLabel(Text(verbatim: "Inaba"))
                    .frame(width: Self.compact, alignment: .leading)
            } compactTrailing: {
                Group {
                    // Too narrow for -:--: with no time from the host, the glyph alone.
                    if turn.timed, let since = turn.since {
                        // Past ten minutes, and more past an hour, it is wider than the side: smaller, rather than cut short.
                        Text(timerInterval: since...Date.distantFuture, countsDown: false)
                            .monospacedDigit().multilineTextAlignment(.trailing).minimumScaleFactor(0.6)
                    } else {
                        turn.symbol
                    }
                }
                .frame(width: Self.compact, alignment: .trailing)
            } minimal: {
                Mark(turn: turn, size: 18)
            }
            .widgetURL(context.attributes.url)
        }
    }
}

/// The start: Stop while the agent works, in a tinted circle as Clock's controls are; otherwise the mark.
private struct Control: View {
    let turn: Turn
    let attributes: ThreadActivity
    let size: CGFloat
    /// Where the mark sits in Stop's box: centred on the Lock Screen, so the thread's title does not move when Stop goes.
    var mark: Alignment = .center

    var body: some View {
        if turn.running {
            Button(intent: StopTurnIntent(hostID: attributes.hostID, threadID: attributes.threadID)) {
                Label("Stop", systemImage: "stop.fill")
                    .labelStyle(.iconOnly)
                    .font(.system(size: size * 0.4, weight: .semibold))
                    .frame(width: size, height: size)
                    .background(.red.opacity(0.25), in: .circle)
                    .foregroundStyle(.red)
            }
            .buttonStyle(.plain)
        } else {
            Mark(turn: turn, size: size * 0.72).frame(width: size, height: size, alignment: mark)
        }
    }
}

/// The mark, saying where the turn is at a glance: its background agents as a ring filling as they finish, or a badge
/// at its corner, as the notifications' pictures have, for one that needs the person, failed or is done.
private struct Mark: View {
    let turn: Turn
    let size: CGFloat

    var body: some View {
        if let agents = turn.state?.agents {
            ZStack {
                Circle().stroke(.tint.opacity(0.25), lineWidth: size * 0.09)
                Circle().trim(from: 0, to: CGFloat(agents.finished) / CGFloat(agents.total))
                    .stroke(.tint, style: StrokeStyle(lineWidth: size * 0.09, lineCap: .round))
                    .rotationEffect(.degrees(-90))
                Ears().frame(width: size * 0.56, height: size * 0.56).foregroundStyle(.tint)
            }
            .frame(width: size, height: size)
            .accessibilityElement()
            .accessibilityLabel(Text("Running background agents (\(agents.finished)/\(agents.total))"))
        } else {
            Ears().frame(width: size * 0.84, height: size * 0.84).foregroundStyle(.tint)
                .frame(width: size, height: size)
                .overlay(alignment: .bottomTrailing) { badge }
        }
    }

    @ViewBuilder private var badge: some View {
        let glyph: (String, Color)? = switch turn.state?.phase {
        case .needsYou: ("questionmark", .blue)
        case .failed: ("exclamationmark", .red)
        case .done: ("checkmark", .green)
        default: nil
        }
        if let (name, color) = glyph {
            Image(systemName: name)
                .font(.system(size: size * 0.24, weight: .heavy))
                .foregroundStyle(.white)
                .frame(width: size * 0.46, height: size * 0.46)
                .background(color, in: .circle)
                .overlay(Circle().stroke(.black, lineWidth: size * 0.04))
                .accessibilityHidden(true)
        }
    }
}

/// The end: where the turn is, small, over how long it has been at it, large; once it stops, its glyph large instead.
private struct Clock: View {
    let turn: Turn
    let size: CGFloat
    /// Where the turn is, over the timer; the Lock Screen says it under the thread instead.
    var words = true

    var body: some View {
        VStack(alignment: .trailing, spacing: 0) {
            // Narrow, as what the agent is doing can be long: it wraps under the timer's width rather than taking the thread's.
            if words {
                turn.words.font(.caption.weight(.medium)).lineLimit(2).multilineTextAlignment(.trailing).contentTransition(.opacity)
                    .frame(maxWidth: 160, alignment: .trailing)
            }
            if turn.timed {
                Group {
                    if let since = turn.since {
                        Text(timerInterval: since...Date.distantFuture, countsDown: false)
                    } else {
                        // The host has not said when it began: no time, rather than one counted from the device's clock.
                        Text(verbatim: "-:--").accessibilityHidden(true)
                    }
                }
                .font(.system(size: size, weight: .light, design: .rounded))
                .monospacedDigit()
                .multilineTextAlignment(.trailing)
                // Past an hour, 1:18:26 is wider than the room: smaller on one line, never broken over three.
                .lineLimit(1)
                .minimumScaleFactor(0.6)
                .frame(maxWidth: 130, alignment: .trailing)
            } else if turn.state != nil {
                // The glyph has no line's leading over it, as the timer's digits do: room of its own under the words.
                turn.symbol.font(.system(size: size * 0.8)).contentTransition(.symbolEffect(.replace)).padding(.top, 6)
            }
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

    /// The threads list's words for it (ThreadStateText): while it is at work, how far its background agents are while
    /// some run, else what the agent is doing or waits on, as the list's row says it; so "Needs you" always shows.
    @ViewBuilder var words: some View {
        let going = state?.phase == .working || state?.phase == .waiting
        if let agents = state?.agents, going {
            Text("Running background agents (\(agents.finished)/\(agents.total))").foregroundStyle(.secondary)
        } else if let activity = state?.activity, going {
            Text(verbatim: activity).foregroundStyle(.secondary)
        } else {
            phaseWords
        }
    }

    @ViewBuilder private var phaseWords: some View {
        switch state?.phase {
        case .needsYou: Text("Needs you").foregroundStyle(.blue).fontWeight(.medium)
        case .waiting: Text("Waiting…").foregroundStyle(.secondary)
        case .done: Text("Done").foregroundStyle(.secondary)
        case .failed: Text("Failed").foregroundStyle(.red)
        case .working, nil: Text("Working…").foregroundStyle(.secondary)
        }
    }

    /// The threads list's glyph for it (ThreadGlyph), where there is no timer to show.
    @ViewBuilder var symbol: some View {
        switch state?.phase {
        case .needsYou: Image(systemName: "questionmark.circle.fill").foregroundStyle(.blue).accessibilityLabel(Text("Needs you"))
        case .failed: Image(systemName: "exclamationmark.circle.fill").foregroundStyle(.red).accessibilityLabel(Text("Failed"))
        case .done: Image(systemName: "checkmark.circle.fill").foregroundStyle(.secondary).accessibilityLabel(Text("Done"))
        // A ProgressView in a widget does not turn: an empty ring. Three dots say it goes on.
        case .working, .waiting, nil: Image(systemName: "ellipsis").foregroundStyle(.secondary).accessibilityLabel(Text("Working…"))
        }
    }
}

/// inaba's mark (web/src/components/logo.tsx), filled as the app's icon draws it: two ears and a head, in its
/// 24-unit box, with the banner's face cut out of it.
private struct Ears: Shape {
    func path(in rect: CGRect) -> Path {
        let oval = { (cx: CGFloat, cy: CGFloat, rx: CGFloat, ry: CGFloat, angle: CGFloat) in
            Path(ellipseIn: CGRect(x: -rx, y: -ry, width: rx * 2, height: ry * 2))
                .applying(CGAffineTransform(translationX: cx, y: cy).rotated(by: angle * .pi / 180))
        }
        let rabbit = oval(8.7, 6.8, 2.6, 5.3, -10).union(oval(15.3, 6.8, 2.6, 5.3, 10)).union(oval(12, 16.6, 7.6, 5.4, 0))
        var nose = Path()
        nose.addLines([CGPoint(x: 11.4, y: 18.4), CGPoint(x: 12.6, y: 18.4), CGPoint(x: 12, y: 19.1)])
        nose.closeSubpath()
        let face = oval(9.4, 16.4, 0.6, 0.85, 0).union(oval(14.6, 16.4, 0.6, 0.85, 0))
            .union(nose.strokedPath(StrokeStyle(lineWidth: 0.6, lineJoin: .round)).union(nose))
        let s = min(rect.width, rect.height) / 24
        return rabbit.subtracting(face).applying(CGAffineTransform(translationX: rect.minX, y: rect.minY).scaledBy(x: s, y: s))
    }
}
