/// What a terminal's special keys send, with Shift, Option (Alt) and Control held, as the web's terminal sends them:
/// xterm.js's evaluateKeyboardEvent (web/node_modules/@xterm/xterm/src/common/input/Keyboard.ts), so a program on the
/// host reads the same keys from the app as from the web. Text, Control with a letter and Option as Meta are left to
/// the terminal view, which sends them alike. Written again here as xterm.js is the web's own; a change to one is made
/// to the other.
public enum TerminalKeys {
    public enum Key: Hashable, Sendable {
        case up, down, right, left, home, end, pageUp, pageDown, delete, backspace
        /// F1 to F12.
        case f(Int)
    }

    /// As xterm numbers them: the number after the key's own in its sequence is these plus one.
    public struct Modifiers: OptionSet, Hashable, Sendable {
        public let rawValue: Int
        public init(rawValue: Int) { self.rawValue = rawValue }
        public static let shift = Modifiers(rawValue: 1)
        public static let alt = Modifiers(rawValue: 2)
        public static let control = Modifiers(rawValue: 4)
    }

    /// The bytes for key with m held, or nil for one the terminal keeps to itself: Shift with Page Up or Down scrolls
    /// its own screen. applicationCursor is the mode a program such as vim or less asks for, where the plain arrows,
    /// Home and End send SS3 sequences.
    public static func bytes(_ key: Key, _ m: Modifiers, applicationCursor: Bool) -> [UInt8]? {
        let n = m.rawValue + 1
        func csi(_ s: String) -> [UInt8] { Array("\u{1b}[\(s)".utf8) }
        func ss3(_ s: String) -> [UInt8] { Array("\u{1b}O\(s)".utf8) }
        switch key {
        case .up, .down, .right, .left, .home, .end:
            let c = [Key.up: "A", .down: "B", .right: "C", .left: "D", .home: "H", .end: "F"][key]!
            if !m.isEmpty { return csi("1;\(n)\(c)") }
            return applicationCursor ? ss3(c) : csi(c)
        case .delete:
            return m.isEmpty ? csi("3~") : csi("3;\(n)~")
        case .pageUp, .pageDown:
            let code = key == .pageUp ? 5 : 6
            if m.contains(.shift) { return nil }
            // Only Control is told, as xterm.js does.
            return m.contains(.control) ? csi("\(code);\(n)~") : csi("\(code)~")
        case .backspace:
            let b: [UInt8] = m.contains(.control) ? [0x08] : [0x7f]
            return m.contains(.alt) ? [0x1b] + b : b
        case .f(let i):
            guard (1...12).contains(i) else { return nil }
            if i <= 4 {
                let c = ["P", "Q", "R", "S"][i - 1]
                return m.isEmpty ? ss3(c) : csi("1;\(n)\(c)")
            }
            let code = [15, 17, 18, 19, 20, 21, 23, 24][i - 5]
            return m.isEmpty ? csi("\(code)~") : csi("\(code);\(n)~")
        }
    }
}
