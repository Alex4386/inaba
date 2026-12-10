import Foundation

/// What the open thread is felt as, with Haptic Feedback on (InabaYoke's Haptics plays it). As Feel in the Android
/// app's thread/Feel.kt.
public enum Feel: Equatable, Sendable {
    /// Text of the agent's answer came in: strength, 0 to 1, with how much.
    case tick(strength: Double)
    case sent
    case done
    case needsYou
    case failed
}

/// When the open thread is felt, from what one message of its stream changed in the log: a tick as the answer's text
/// comes in, at most one a gap, so a fast stream is a gentle rhythm rather than a buzz, and stronger the more text came;
/// the turn ending, the agent asking, or the turn failing, over any tick. A stream's first message, the log read whole,
/// is not given to it: history is not felt. As Rhythm in the Android app.
public struct Rhythm: Sendable {
    private let gap: TimeInterval
    private var last: TimeInterval
    private var owed = 0

    public init(gap: TimeInterval = 0.07) { (self.gap, last) = (gap, -gap) }

    public mutating func read(_ before: [ThreadLog.Item], _ after: [ThreadLog.Item], now: TimeInterval) -> Feel? {
        var (chars, failed, asks, done, stopped) = (0, false, false, false, false)
        for (i, item) in after.enumerated() {
            let was = i < before.count ? before[i] : nil
            switch item {
            case .assistant(let text, _, _):
                // UTF-16, as Android counts, so both feel a stream alike.
                var had = 0
                if case .assistant(let old, _, _)? = was { had = old.utf16.count }
                chars += max(0, text.utf16.count - had)
            case .error:
                if case .error? = was {} else { failed = true }
            case .note(.turnEnded(let reason)):
                // The person's own stop is neither a failure nor a turn done.
                if case .note(.turnEnded)? = was {} else if reason == "cancelled" { stopped = true } else { failed = true }
            case .permission(let p) where p.answer == nil:
                if case .permission(let o)? = was, o.requestID == p.requestID {} else { asks = true }
            case .form(let f) where f.answer == nil:
                if case .form(let o)? = was, o.requestID == f.requestID {} else { asks = true }
            // An own turn is made ended and moves its end as the agent goes on: only a turn the person began ends.
            case .turn(let t) where t.endedAt != nil && !t.own:
                if case .turn(let o)? = was, o.endedAt == nil { done = true }
            default: break
            }
        }
        if failed { return .failed }
        if asks { return .needsYou }
        if done { return stopped ? nil : .done }
        guard chars > 0 else { return nil }
        // Text from a stream that paused is not saved up into the next tick.
        if now - last > 1 { owed = 0 }
        owed += chars
        guard now - last >= gap else { return nil }
        last = now
        defer { owed = 0 }
        return .tick(strength: min(1, 0.3 + Double(owed) / 80))
    }
}
