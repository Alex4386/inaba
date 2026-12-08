import ActivityKit
import InabaActivity
import SwiftUI
import WidgetKit

@main
struct InabaYokeActivity: WidgetBundle {
    var body: some Widget { TurnActivity() }
}

/// A thread's turn, sent from yoke, on the Lock Screen and in the Dynamic Island, laid out as Clock's timer is:
/// the mark, the thread and its host, where the turn is in the words the threads list uses, and how long it has been at it.
struct TurnActivity: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: ThreadActivity.self) { context in
            let turn = Turn(context.state)
            HStack(alignment: .center, spacing: 12) {
                Ears().frame(width: 28, height: 28).foregroundStyle(.tint)
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: context.attributes.title).font(.headline).lineLimit(1)
                    Text(verbatim: context.attributes.hostName).font(.subheadline).foregroundStyle(.secondary).lineLimit(1)
                    turn.words.font(.subheadline)
                }
                Spacer(minLength: 0)
                if let since = turn.since {
                    Text(timerInterval: since...Date.distantFuture, countsDown: false)
                        .font(.title.weight(.semibold)).monospacedDigit().multilineTextAlignment(.trailing).frame(maxWidth: 110)
                }
            }
            .padding()
            .widgetURL(context.attributes.url)
        } dynamicIsland: { context in
            let turn = Turn(context.state)
            return DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    Ears().frame(width: 24, height: 24).foregroundStyle(.tint)
                }
                DynamicIslandExpandedRegion(.trailing) {
                    if let since = turn.since {
                        Text(timerInterval: since...Date.distantFuture, countsDown: false)
                            .monospacedDigit().multilineTextAlignment(.trailing).frame(maxWidth: 64)
                    }
                }
                DynamicIslandExpandedRegion(.center) {
                    Text(verbatim: context.attributes.title).font(.headline).lineLimit(1)
                }
                DynamicIslandExpandedRegion(.bottom) {
                    turn.words.font(.subheadline)
                }
            } compactLeading: {
                Ears().frame(width: 18, height: 18).foregroundStyle(.tint)
            } compactTrailing: {
                if let since = turn.since {
                    Text(timerInterval: since...Date.distantFuture, countsDown: false).monospacedDigit().frame(maxWidth: 44)
                } else {
                    turn.symbol
                }
            } minimal: {
                Ears().frame(width: 18, height: 18).foregroundStyle(.tint)
            }
            .widgetURL(context.attributes.url)
        }
    }
}

/// The state shown: opened with the device's key when the server pushed it sealed. Should that fail (no key yet,
/// or the device not unlocked since it started), the turn shows as working, without a timer, rather than anything wrong.
private struct Turn {
    let state: TurnState?

    init(_ content: ThreadActivity.ContentState) {
        state = content.turn { PushKey.load(group: "group.me.alex4386.inaba.yoke") }
    }

    /// When the phase began, for the elapsed timer: while working or waiting only.
    var since: Date? {
        guard let state, state.phase == .working || state.phase == .waiting else { return nil }
        return Date(timeIntervalSince1970: state.at)
    }

    /// The threads list's words for it (ThreadStateText), with no detail.
    @ViewBuilder var words: some View {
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
        case .working, .waiting, nil: ProgressView().accessibilityLabel(Text("Working…"))
        }
    }
}

/// inaba's mark, the web's rabbit ears (web/src/components/logo.tsx), filled as the app's icon draws them: two
/// ears and the top half of a head, in its 24-unit box.
private struct Ears: Shape {
    func path(in rect: CGRect) -> Path {
        var p = Path()
        for (cx, angle) in [(8.0, -10.0), (16.0, 10.0)] {
            p.addEllipse(in: CGRect(x: -2.8, y: -7.5, width: 5.6, height: 15),
                         transform: CGAffineTransform(translationX: cx, y: 10).rotated(by: angle * .pi / 180))
        }
        // The head: the top half of an ellipse 14 wide and 9 high, resting on y 21.5.
        p.addArc(center: .zero, radius: 1, startAngle: .degrees(180), endAngle: .degrees(360), clockwise: false,
                 transform: CGAffineTransform(translationX: 12, y: 21.5).scaledBy(x: 7, y: 4.5))
        p.closeSubpath()
        let s = min(rect.width, rect.height) / 24
        return p.applying(CGAffineTransform(translationX: rect.minX, y: rect.minY).scaledBy(x: s, y: s))
    }
}
