@testable import InabaAPI
import XCTest

/// TerminalKeys mirrors xterm.js's evaluateKeyboardEvent, which the web's terminal sends keys by.
final class TerminalKeysTests: XCTestCase {
    private func bytes(_ key: TerminalKeys.Key, _ m: TerminalKeys.Modifiers = [], app: Bool = false) -> String? {
        TerminalKeys.bytes(key, m, applicationCursor: app).map { String(decoding: $0, as: UTF8.self) }
    }

    func testArrowsHomeAndEnd() {
        XCTAssertEqual(bytes(.up), "\u{1b}[A")
        XCTAssertEqual(bytes(.up, app: true), "\u{1b}OA")
        XCTAssertEqual(bytes(.left, .control), "\u{1b}[1;5D")
        XCTAssertEqual(bytes(.right, .alt), "\u{1b}[1;3C")
        XCTAssertEqual(bytes(.down, [.shift, .control], app: true), "\u{1b}[1;6B")
        XCTAssertEqual(bytes(.home), "\u{1b}[H")
        XCTAssertEqual(bytes(.end, app: true), "\u{1b}OF")
        XCTAssertEqual(bytes(.end, .shift), "\u{1b}[1;2F")
    }

    func testDeleteAndBackspace() {
        XCTAssertEqual(bytes(.delete), "\u{1b}[3~")
        XCTAssertEqual(bytes(.delete, .control), "\u{1b}[3;5~")
        XCTAssertEqual(bytes(.backspace), "\u{7f}")
        XCTAssertEqual(bytes(.backspace, .control), "\u{8}")
        XCTAssertEqual(bytes(.backspace, .alt), "\u{1b}\u{7f}")
    }

    func testPagesScrollWithShift() {
        XCTAssertEqual(bytes(.pageUp), "\u{1b}[5~")
        XCTAssertEqual(bytes(.pageDown, .alt), "\u{1b}[6~")
        XCTAssertEqual(bytes(.pageDown, .control), "\u{1b}[6;5~")
        XCTAssertNil(bytes(.pageUp, .shift))
    }

    func testFunctionKeys() {
        XCTAssertEqual(bytes(.f(1)), "\u{1b}OP")
        XCTAssertEqual(bytes(.f(4), .shift), "\u{1b}[1;2S")
        XCTAssertEqual(bytes(.f(5)), "\u{1b}[15~")
        XCTAssertEqual(bytes(.f(10)), "\u{1b}[21~")
        XCTAssertEqual(bytes(.f(11), .alt), "\u{1b}[23;3~")
        XCTAssertEqual(bytes(.f(12)), "\u{1b}[24~")
        XCTAssertNil(bytes(.f(13)))
    }
}
