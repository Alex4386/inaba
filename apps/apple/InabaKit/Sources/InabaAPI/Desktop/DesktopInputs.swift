import CoreGraphics
import Foundation
#if canImport(LibinabaYoke)
import LibinabaYoke
#endif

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

#if canImport(LibinabaYoke)
/// A touch screen used as a trackpad over a desktop's picture, and the scroll of a wheel or two fingers over it, read by
/// libinaba (internal/rules.Trackpad), which says what to send the desktop. One for each picture; touches come from
/// the main thread.
public final class Trackpad {
    public enum Kind: String, Encodable { case down, move, up, cancel, wheel }

    /// What the screen felt, as rules.TouchEvent: where the fingers are, between them, in points; for wheel, how far
    /// it scrolled. scale is the display's pixels to a point of the picture.
    public struct Event: Encodable {
        let kind: Kind, fingers: Int, x: Double, y: Double, t: Double, scale: Double, width: Double, height: Double
        let cursor: [String: Double]?

        public init(_ kind: Kind, fingers: Int = 0, at p: CGPoint, time: TimeInterval = 0, scale: CGFloat = 1, display: CGSize = .zero, cursor: CGPoint? = nil) {
            (self.kind, self.fingers, x, y, t) = (kind, fingers, Double(p.x), Double(p.y), time)
            (self.scale, width, height) = (Double(scale), Double(display.width), Double(display.height))
            self.cursor = cursor.map { ["x": Double($0.x), "y": Double($0.y)] }
        }
    }

    /// What to send, as rules.PointerAct.
    public struct Act: Decodable {
        public let act: String
        public let x: Double, y: Double
        public let button: String?, count: UInt32?, dx: Int?, dy: Int?

        /// The input it is; a scroll at the pointer.
        public var event: Inaba_V1_DesktopInput.OneOf_Event? {
            switch act {
            case "move": .move(.with { ($0.x, $0.y) = (x, y) })
            case "click": .click(.with { ($0.x, $0.y, $0.button, $0.count) = (x, y, button == "right" ? .right : .left, count ?? 1) })
            case "down", "up": .click(.with { ($0.x, $0.y, $0.button, $0.count, $0.action) = (x, y, .left, 1, act == "down" ? .down : .up) })
            case "scroll": .scroll(.with { ($0.x, $0.y, $0.dx, $0.dy) = (x, y, Double(dx ?? 0), Double(dy ?? 0)) })
            default: nil
            }
        }
    }

    private let pad = inaba_trackpad_new()
    public init() {}
    deinit { inaba_trackpad_free(pad) }

    public func feed(_ e: Event) -> [Act] {
        guard let body = try? JSONEncoder().encode(e), let out = try? libinaba(body, { inaba_trackpad_feed(pad, $0, $1, $2, $3) }) else { return [] }
        return (try? JSONDecoder().decode([Act].self, from: out)) ?? []
    }
}
#endif
