import CoreGraphics
import Foundation

/// A device's screen from the host's device hub, as the web reads and drives it (web/src/modules/devices/stream.ts):
/// the wire's framing, keys and points, written again here as the web decodes with WebCodecs and yoke with
/// VideoToolbox, and tested with stream.test.ts's cases (DeviceHubTests). A change to one is made to the other.
///
/// iOS (serve-sim) sends its video as a streamed body of length-prefixed AVCC records and takes input on a socket of
/// its own, which also says the screen's size and orientation. Android (serve-emu) sends Annex B frames and takes JSON
/// input over one socket.
public enum DeviceHub {
    /// Where the host serves the hub's paths.
    public static let path = "/v1/device-hub"

    public enum Platform: String, Sendable { case ios, android }

    public enum Orientation: String, Sendable, CaseIterable {
        // shortcut (stream.ts's): the turn's direction is read from the hub's code, not tried on a simulator; swap the
        // middle two if the rotate button turns it the wrong way.
        case portrait, landscapeLeft = "landscape_left", portraitUpsideDown = "portrait_upside_down", landscapeRight = "landscape_right"

        public var next: Orientation {
            let all = Self.allCases
            return all[(all.firstIndex(of: self)! + 1) % all.count]
        }
    }

    public struct ScreenSize: Equatable, Sendable {
        public var width: Double, height: Double
        public var orientation: Orientation
        public init(width: Double, height: Double, orientation: Orientation) { (self.width, self.height, self.orientation) = (width, height, orientation) }
    }

    // serve-sim's stream.avcc record tags.
    public static let avccDescription: UInt8 = 1
    public static let avccKey: UInt8 = 2
    public static let avccDelta: UInt8 = 3
    public static let avccSeed: UInt8 = 4

    // serve-sim's input socket tags, client to server and back.
    public static let wsTouch: UInt8 = 3
    public static let wsButton: UInt8 = 4
    public static let wsKey: UInt8 = 6
    public static let wsOrientation: UInt8 = 7
    public static let wsPaste: UInt8 = 18
    public static let wsConfig: UInt8 = 130
    public static let wsAdmitted: UInt8 = 131
    public static let wsPasteDone: UInt8 = 146

    /// serve-sim refuses a paste frame larger than this.
    public static let maxPasteBytes = 4 * 1024 * 1024
    /// serve-emu keeps this many UTF-8 bytes of a text message and drops the rest without saying so.
    public static let maxTextBytes = 300

    public struct Record: Equatable, Sendable {
        public let tag: UInt8
        public let payload: [UInt8]
    }

    /// Splits the whole records off the front of buf: [u32 BE length = 1 + payload][u8 tag][payload]. The rest waits
    /// for more bytes.
    public static func takeRecords(_ buf: [UInt8]) -> (records: [Record], rest: [UInt8]) {
        var records: [Record] = []
        var at = 0
        while buf.count - at >= 4 {
            let length = Int(u32(buf, at))
            if length < 1 {
                at += 4
                continue
            }
            if buf.count - at - 4 < length { break }
            records.append(Record(tag: buf[at + 4], payload: Array(buf[(at + 5)..<(at + 4 + length)])))
            at += 4 + length
        }
        return (records, Array(buf[at...]))
    }

    public struct EmuFrame: Equatable, Sendable {
        public var key: Bool?
        public var pts: UInt64?
        public var payload: [UInt8]
    }

    private static let frameMagic: UInt32 = 0x5345_4D55 // "SEMU"

    /// Reads serve-emu's frame header, asked for with frame-meta=1; a message without one is taken as bare Annex B.
    public static func parseFrame(_ data: [UInt8]) -> EmuFrame {
        if data.count > 16, u32(data, 0) == frameMagic {
            let version = data[4]
            let head = version == 2 && data.count > 24 ? 24 : version == 1 ? 16 : 0
            if head > 0 {
                let pts = (u64(data, 8))
                // As the web's, which keeps only what a JavaScript number holds exactly.
                return EmuFrame(key: data[5] & 1 == 1, pts: pts <= 9_007_199_254_740_991 ? pts : nil, payload: Array(data[head...]))
            }
        }
        return EmuFrame(key: nil, pts: nil, payload: data)
    }

    /// The NAL units of an Annex B access unit, without their start codes.
    public static func nalUnits(_ data: [UInt8]) -> [[UInt8]] {
        var starts: [Int] = []
        var i = 0
        while i + 2 < data.count {
            if data[i] == 0, data[i + 1] == 0, data[i + 2] == 1 {
                starts.append(i + 3)
                i += 2
            }
            i += 1
        }
        return starts.enumerated().map { n, start in
            if n + 1 == starts.count { return Array(data[start...]) }
            var end = starts[n + 1] - 3
            // A four-byte start code's leading zero belongs to it, not to the unit before.
            if end > start, data[end - 1] == 0 { end -= 1 }
            return Array(data[start..<max(start, end)])
        }
    }

    public static func nalType(_ nal: [UInt8]) -> UInt8 { nal.first.map { $0 & 0x1f } ?? 0 }
    public static let nalIDR: UInt8 = 5
    public static let nalSPS: UInt8 = 7
    public static let nalPPS: UInt8 = 8
    public static let nalAUD: UInt8 = 9

    /// NAL units as an AVCC sample, each after its length in four bytes, as VideoToolbox decodes them: the parameter
    /// sets and access unit delimiters of an Annex B frame left out, as they go in the format instead.
    public static func avccSample(_ nals: [[UInt8]]) -> [UInt8] {
        var out: [UInt8] = []
        for nal in nals where !nal.isEmpty && ![nalSPS, nalPPS, nalAUD].contains(nalType(nal)) {
            let n = UInt32(nal.count)
            out += [UInt8(n >> 24), UInt8(n >> 16 & 0xff), UInt8(n >> 8 & 0xff), UInt8(n & 0xff)]
            out += nal
        }
        return out
    }

    public struct ParameterSets: Equatable, Sendable {
        public var sps: [[UInt8]], pps: [[UInt8]]
        /// Bytes of the length before each NAL unit in a sample.
        public var nalLength: Int
        public init(sps: [[UInt8]], pps: [[UInt8]], nalLength: Int) { (self.sps, self.pps, self.nalLength) = (sps, pps, nalLength) }
    }

    /// The SPS and PPS of an avcC record (ISO/IEC 14496-15), which serve-sim sends as a stream's description: what
    /// VideoToolbox's format is made from, where WebCodecs takes the record whole.
    public static func parameterSets(avcC b: [UInt8]) -> ParameterSets? {
        guard b.count >= 7, b[0] == 1 else { return nil }
        var sets = ParameterSets(sps: [], pps: [], nalLength: Int(b[4] & 3) + 1)
        var at = 6
        func take(_ n: Int) -> [[UInt8]]? {
            var out: [[UInt8]] = []
            for _ in 0..<n {
                guard at + 2 <= b.count else { return nil }
                let len = Int(b[at]) << 8 | Int(b[at + 1])
                guard at + 2 + len <= b.count else { return nil }
                out.append(Array(b[(at + 2)..<(at + 2 + len)]))
                at += 2 + len
            }
            return out
        }
        guard let sps = take(Int(b[5] & 0x1f)), at < b.count else { return nil }
        let ppsCount = Int(b[at])
        at += 1
        guard let pps = take(ppsCount), !sps.isEmpty, !pps.isEmpty else { return nil }
        (sets.sps, sets.pps) = (sps, pps)
        return sets
    }

    /// One serve-sim input message: a tag byte, then the body as JSON when there is one.
    public static func tagged(_ tag: UInt8, _ body: [String: AnyHashable]? = nil) -> Data {
        var out = Data([tag])
        if let body, let json = try? JSONSerialization.data(withJSONObject: body) { out.append(json) }
        return out
    }

    /// USB HID keyboard usages (page 0x07) by KeyboardEvent.code, as serve-sim takes them. A hardware key on iOS
    /// says its usage itself (UIKey.keyCode); this is for the keys yoke names, from its own row of them.
    private static let hidUsages: [String: Int] = {
        var u: [String: Int] = [
            "Enter": 40, "Escape": 41, "Backspace": 42, "Tab": 43, "Space": 44, "Minus": 45, "Equal": 46, "BracketLeft": 47, "BracketRight": 48,
            "Backslash": 49, "Semicolon": 51, "Quote": 52, "Backquote": 53, "Comma": 54, "Period": 55, "Slash": 56, "CapsLock": 57,
            "PrintScreen": 70, "ScrollLock": 71, "Pause": 72, "Insert": 73, "Home": 74, "PageUp": 75, "Delete": 76, "End": 77, "PageDown": 78,
            "ArrowRight": 79, "ArrowLeft": 80, "ArrowDown": 81, "ArrowUp": 82, "NumLock": 83, "NumpadDivide": 84, "NumpadMultiply": 85,
            "NumpadSubtract": 86, "NumpadAdd": 87, "NumpadEnter": 88, "Numpad0": 98, "NumpadDecimal": 99, "IntlBackslash": 100,
            "ControlLeft": 224, "ShiftLeft": 225, "AltLeft": 226, "MetaLeft": 227, "ControlRight": 228, "ShiftRight": 229, "AltRight": 230, "MetaRight": 231,
            "Digit0": 39,
        ]
        for i in 0..<26 { u["Key\(Character(UnicodeScalar(65 + i)!))"] = 4 + i }
        for i in 1...9 { (u["Digit\(i)"], u["Numpad\(i)"]) = (29 + i, 88 + i) }
        for i in 1...12 { u["F\(i)"] = 57 + i }
        return u
    }()

    public static func hidUsage(_ code: String) -> Int? { hidUsages[code] }

    private static func isOneChar(_ key: String) -> Bool { key.unicodeScalars.count == 1 }

    // Android KeyEvent keycodes, as serve-emu's own page maps keys: chords by code, named keys by key.
    private static let androidChords = ["KeyA": 29, "KeyC": 31, "KeyV": 50, "KeyX": 52, "KeyY": 53, "KeyZ": 54]
    private static let androidKeys = [
        "Backspace": 67, "Delete": 112, "ArrowUp": 19, "ArrowDown": 20, "ArrowLeft": 21, "ArrowRight": 22, "Tab": 61, "Home": 122, "End": 123,
        "PageUp": 92, "PageDown": 93, "Enter": 66,
    ]
    private static let metaShift = 1, metaAlt = 2, metaCtrl = 0x1000

    /// A key as KeyboardEvent names it: its key and code, and what is held.
    public struct Key: Sendable {
        public var key: String, code: String
        public var shift = false, alt = false, ctrl = false, meta = false
        public init(key: String, code: String = "", shift: Bool = false, alt: Bool = false, ctrl: Bool = false, meta: Bool = false) {
            (self.key, self.code, self.shift, self.alt, self.ctrl, self.meta) = (key, code, shift, alt, ctrl, meta)
        }
    }

    /// The serve-emu message for a key pressed, or nil for one it has no use for. An input method's composing is
    /// left out here, as UIKit gives its result as text.
    public static func androidKey(_ e: Key) -> [String: AnyHashable]? {
        if e.key == "Escape" { return ["type": "back", "ack": false] }
        if e.ctrl || e.meta, let chord = androidChords[e.code] { return ["type": "key", "keycode": chord, "metaState": metaCtrl, "ack": false] }
        if let keycode = androidKeys[e.key] {
            let metaState = (e.shift ? metaShift : 0) | (e.alt ? metaAlt : 0) | (e.ctrl ? metaCtrl : 0)
            return ["type": "key", "keycode": keycode, "metaState": metaState, "ack": false]
        }
        if !e.ctrl, !e.meta, isOneChar(e.key) { return ["type": "text", "text": e.key, "ack": false] }
        return nil
    }

    /// Splits text into pieces of at most max UTF-8 bytes, only between code points.
    public static func textChunks(_ text: String, max: Int) -> [String] {
        var chunks: [String] = []
        var chunk = String.UnicodeScalarView()
        var bytes = 0
        for ch in text.unicodeScalars {
            let n = String(ch).utf8.count
            if bytes + n > max, !chunk.isEmpty {
                chunks.append(String(chunk))
                (chunk, bytes) = (String.UnicodeScalarView(), 0)
            }
            chunk.append(ch)
            bytes += n
        }
        if !chunk.isEmpty { chunks.append(String(chunk)) }
        return chunks
    }

    /// Whether serve-sim's picture is the portrait framebuffer of a turned simulator, which is turned upright to show.
    public static func turned(_ screen: ScreenSize?) -> Bool {
        guard let screen else { return false }
        return screen.width <= screen.height && screen.orientation != .portrait
    }

    /// A point on the upright picture as shown, in the turned simulator's raw framebuffer.
    public static func rawPoint(_ o: Orientation, _ p: CGPoint) -> CGPoint {
        switch o {
        case .landscapeLeft: CGPoint(x: p.y, y: 1 - p.x)
        case .landscapeRight: CGPoint(x: 1 - p.y, y: p.x)
        case .portraitUpsideDown: CGPoint(x: 1 - p.x, y: 1 - p.y)
        case .portrait: p
        }
    }

    /// A point in the turned simulator's raw framebuffer, on the upright picture as shown: rawPoint's inverse.
    public static func shownPoint(_ o: Orientation, _ p: CGPoint) -> CGPoint {
        switch o {
        case .landscapeLeft: CGPoint(x: 1 - p.y, y: p.x)
        case .landscapeRight: CGPoint(x: p.y, y: 1 - p.x)
        case .portraitUpsideDown: CGPoint(x: 1 - p.x, y: 1 - p.y)
        case .portrait: p
        }
    }

    /// Where the agent last touched, as parts of the upright picture as shown, or nil when that cannot be told.
    public static func touchPoint(_ touch: Inaba_V1_AgentTouch, platform: Platform, screen: ScreenSize?) -> CGPoint? {
        var (width, height) = (touch.width, touch.height)
        if !(width > 0 && height > 0) {
            // An iOS screen's points are not its picture's pixels, so without the agent's own size there is no scale.
            guard platform == .android, let screen else { return nil }
            (width, height) = (screen.width, screen.height)
        }
        let clamp = { (n: Double) in min(1, max(0, n)) }
        let at = CGPoint(x: clamp(touch.x / width), y: clamp(touch.y / height))
        // A portrait-shaped size on a turned simulator is the raw framebuffer's; a landscape one is already upright.
        if platform == .ios, turned(screen), width <= height, let screen { return shownPoint(screen.orientation, at) }
        return at
    }

    /// The screen's shape as shown, width over height: turned devices are wide.
    public static func aspect(_ platform: Platform, _ screen: ScreenSize?) -> Double {
        guard let screen else { return platform == .ios ? 9 / 19.5 : 9 / 20 }
        let long = max(screen.width, screen.height), short = min(screen.width, screen.height)
        return screen.orientation.rawValue.hasPrefix("landscape") ? long / short : short / long
    }

    /// The degrees serve-sim's picture is turned to show it upright: it sends the raw portrait framebuffer when iOS
    /// is turned.
    public static func rotation(_ platform: Platform, _ screen: ScreenSize?) -> Double {
        guard platform == .ios, let screen, screen.width <= screen.height else { return 0 }
        return switch screen.orientation {
        case .landscapeLeft: 90
        case .landscapeRight: -90
        case .portraitUpsideDown: 180
        case .portrait: 0
        }
    }

    private static func u32(_ b: [UInt8], _ at: Int) -> UInt32 {
        UInt32(b[at]) << 24 | UInt32(b[at + 1]) << 16 | UInt32(b[at + 2]) << 8 | UInt32(b[at + 3])
    }

    private static func u64(_ b: [UInt8], _ at: Int) -> UInt64 { UInt64(u32(b, at)) << 32 | UInt64(u32(b, at + 4)) }
}
