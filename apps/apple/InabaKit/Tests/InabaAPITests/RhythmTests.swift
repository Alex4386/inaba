import Foundation
@testable import InabaAPI
import XCTest

// As the Android app's FeelTest.

private let at = Date(timeIntervalSince1970: 1_700_000_000)
private func text(_ s: String) -> ThreadLog.Item { .assistant(text: s, at: at, seq: 1) }
private func turn(ended: Bool, own: Bool = false) -> ThreadLog.Item { .turn(.init(seq: 1, startedAt: at, endedAt: ended ? at : nil, own: own)) }
private func permission(_ id: String, answered: Bool = false) -> ThreadLog.Item {
    .permission(.init(requestID: id, title: "", options: [], answer: answered ? "allow" : nil))
}
private func ended(_ reason: String) -> ThreadLog.Item { .note(.turnEnded(reason: reason)) }

final class RhythmTests: XCTestCase {
    func testTicksAreSpacedAndStrongerWithMoreText() {
        var r = Rhythm(gap: 0.07)
        guard case .tick(let small)? = r.read([text("")], [text("ab")], now: 1) else { return XCTFail("no tick") }
        // Within the gap: none, the text owed to the next.
        XCTAssertNil(r.read([text("ab")], [text("ab" + String(repeating: "x", count: 100))], now: 1.03))
        guard case .tick(let big)? = r.read([text("")], [text(String(repeating: "y", count: 10))], now: 1.08) else { return XCTFail("no tick") }
        XCTAssertGreaterThan(big, small)
        XCTAssertEqual(big, 1)
        // No new text, no tick; nor for text that shrank, as a rewind does.
        XCTAssertNil(r.read([text("abc")], [text("abc")], now: 2))
        XCTAssertNil(r.read([text("abc")], [text("a")], now: 3))
    }

    func testOwedTextIsForgottenAfterAPause() {
        var r = Rhythm(gap: 0.07)
        _ = r.read([], [text("a")], now: 1)
        XCTAssertNil(r.read([], [text(String(repeating: "x", count: 200))], now: 1.01))
        XCTAssertEqual(r.read([], [text("a")], now: 5), .tick(strength: 0.3 + 1.0 / 80))
    }

    func testTheTurnEndingAskingAndFailingAreFeltOverTicks() {
        var r = Rhythm()
        XCTAssertEqual(r.read([turn(ended: false), text("a")], [turn(ended: true), text("ab")], now: 1), .done)
        // A turn read already ended, or an own turn moving its end, is not one ending now.
        XCTAssertNil(r.read([], [turn(ended: true)], now: 2))
        XCTAssertNil(r.read([turn(ended: true, own: true)], [turn(ended: true, own: true)], now: 3))
        XCTAssertEqual(r.read([turn(ended: false)], [turn(ended: false), permission("p")], now: 4), .needsYou)
        XCTAssertNil(r.read([permission("p")], [permission("p")], now: 5))
        XCTAssertNil(r.read([permission("p")], [permission("p", answered: true)], now: 6))
        XCTAssertEqual(r.read([turn(ended: false)], [turn(ended: true), .error(text: "boom", at: at)], now: 7), .failed)
        XCTAssertEqual(r.read([turn(ended: false)], [turn(ended: true), ended("max_tokens")], now: 8), .failed)
        XCTAssertNil(r.read([turn(ended: false)], [turn(ended: true), ended("cancelled")], now: 9))
    }
}
