import CoreGraphics
import Foundation

/// A host's desktop as a person drives it from a picture of it, as the web's DesktopPanel
/// (web/src/modules/desktop/DesktopPanel.tsx) does: where a touch is on the display, what typing sends, and what the
/// agent is doing, in parts the panel puts into words. Written again here as it is the panel's own; a change to one is
/// made to the other.
public enum DesktopInputs {
    /// Where a point over the picture, drawn in frame, is on the display, in its pixels, kept on it.
    public static func displayPoint(_ p: CGPoint, picture frame: CGRect, display: CGSize) -> CGPoint {
        guard frame.width > 0, frame.height > 0 else { return .zero }
        return CGPoint(x: max(0, min(display.width, (p.x - frame.minX) / frame.width * display.width)),
                       y: max(0, min(display.height, (p.y - frame.minY) / frame.height * display.height)))
    }

    /// Where a point of the display, in its pixels, is over the picture drawn in frame: displayPoint's inverse.
    public static func viewPoint(_ p: CGPoint, picture frame: CGRect, display: CGSize) -> CGPoint {
        guard display.width > 0, display.height > 0 else { return .zero }
        return CGPoint(x: frame.minX + p.x / display.width * frame.width, y: frame.minY + p.y / display.height * frame.height)
    }

    /// Key names that are keys rather than text, as the panel's namedKeys.
    public static let namedKeys: Set<String> = Set(["Enter", "Tab", "Escape", "Backspace", "Delete", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight",
                                                    "Home", "End", "PageUp", "PageDown"] + (1...12).map { "F\($0)" })

    /// What text typed sends with the modifiers held, as the panel's onKeyDown: with none but Shift it is typed as it
    /// is; one character with Control, Alt or Meta held is that key pressed with them, as a shortcut.
    public static func typed(_ text: String, modifiers: [String]) -> Inaba_V1_DesktopInput.OneOf_Event {
        guard modifiers.contains(where: { $0 != "Shift" }), text.count == 1 else { return .type(.with { $0.text = text }) }
        return key(text == " " ? "Space" : text.lowercased(), modifiers: modifiers)
    }

    public static func key(_ name: String, modifiers: [String] = []) -> Inaba_V1_DesktopInput.OneOf_Event {
        .key(.with { ($0.key, $0.modifiers, $0.action) = (name, modifiers, .press) })
    }

    /// Whole wheel clicks from a finger's or trackpad's scroll, the rest kept for the next move: a finger moved up
    /// scrolls down, as a touch screen's content follows the finger.
    public struct ScrollLines: Sendable {
        private var rest = CGSize.zero
        /// Points of movement to a line.
        let step: CGFloat
        public init(step: CGFloat = 20) { self.step = step }

        public mutating func add(_ moved: CGSize) -> (dx: Int, dy: Int) {
            rest.width -= moved.width / step
            rest.height -= moved.height / step
            let dx = Int(rest.width.rounded(.towardZero)), dy = Int(rest.height.rounded(.towardZero))
            rest.width -= CGFloat(dx)
            rest.height -= CGFloat(dy)
            return (dx, dy)
        }
    }

    /// The agent's acts that press nothing where the pointer is, so the panel does not ping for them ("move" is an
    /// older host's mouse_move).
    public static let still: Set<String> = ["move", "mouse_move", "screenshot", "zoom", "cursor_position", "type", "key", "hold_key", "wait"]

    /// What the agent is doing, in the parts its pointer's detail carries, as the panel's actLabel reads them.
    public struct Act: Equatable, Sendable {
        public let action: String
        /// For scroll: up, down, left or right, and the wheel clicks.
        public let direction: String, amount: String
        /// For type: how many characters.
        public let count: String
        /// For key and hold_key: the keys; for hold_key and wait: the seconds.
        public let keys: String, seconds: String

        public init(_ p: Inaba_V1_DesktopPointer) {
            let words = p.detail.split(separator: " ", omittingEmptySubsequences: false).map(String.init)
            // The detail's last word is the seconds for hold_key: the keys before it may hold spaces.
            let cut = p.detail.range(of: " ", options: .backwards)
            action = p.action
            direction = words.first ?? ""
            amount = words.count > 1 ? words[1] : ""
            count = p.detail
            if p.action == "hold_key", let cut {
                (keys, seconds) = (String(p.detail[..<cut.lowerBound]), String(p.detail[cut.upperBound...]))
            } else {
                (keys, seconds) = (p.detail, p.detail)
            }
        }
    }
}
