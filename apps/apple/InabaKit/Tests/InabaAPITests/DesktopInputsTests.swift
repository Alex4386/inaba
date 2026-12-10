import CoreGraphics
@testable import InabaAPI
import XCTest

/// DesktopInputs mirrors the web's DesktopPanel (web/src/modules/desktop/DesktopPanel.tsx): its `at`, onKeyDown and actLabel.
final class DesktopInputsTests: XCTestCase {
    func testDisplayPointScalesAndKeepsOnTheDisplay() {
        let frame = CGRect(x: 10, y: 20, width: 200, height: 100)
        let display = CGSize(width: 1920, height: 960)
        XCTAssertEqual(DesktopInputs.displayPoint(CGPoint(x: 110, y: 70), picture: frame, display: display), CGPoint(x: 960, y: 480))
        XCTAssertEqual(DesktopInputs.displayPoint(CGPoint(x: 0, y: 500), picture: frame, display: display), CGPoint(x: 0, y: 960))
        XCTAssertEqual(DesktopInputs.viewPoint(CGPoint(x: 960, y: 480), picture: frame, display: display), CGPoint(x: 110, y: 70))
    }

    func testTypedTextAndShortcuts() {
        XCTAssertEqual(DesktopInputs.typed("a", modifiers: []), .type(.with { $0.text = "a" }))
        XCTAssertEqual(DesktopInputs.typed("A", modifiers: ["Shift"]), .type(.with { $0.text = "A" }))
        XCTAssertEqual(DesktopInputs.typed("C", modifiers: ["Control"]), DesktopInputs.key("c", modifiers: ["Control"]))
        XCTAssertEqual(DesktopInputs.typed(" ", modifiers: ["Meta"]), DesktopInputs.key("Space", modifiers: ["Meta"]))
        XCTAssertEqual(DesktopInputs.typed("hello", modifiers: ["Control"]), .type(.with { $0.text = "hello" }))
    }

    func testScrollLinesKeepTheRest() {
        var lines = DesktopInputs.ScrollLines(step: 20)
        XCTAssertEqual(lines.add(CGSize(width: 0, height: -15)).dy, 0)
        // The finger went up 30 points in all: one line down, 10 points kept.
        XCTAssertEqual(lines.add(CGSize(width: 0, height: -15)).dy, 1)
        XCTAssertEqual(lines.add(CGSize(width: 50, height: 0)).dx, -2)
    }

    private func pointer(_ action: String, _ detail: String) -> Inaba_V1_DesktopPointer {
        .with { ($0.action, $0.detail) = (action, detail) }
    }

    func testActReadsTheDetail() {
        let scroll = DesktopInputs.Act(pointer("scroll", "down 3"))
        XCTAssertEqual([scroll.direction, scroll.amount], ["down", "3"])
        let hold = DesktopInputs.Act(pointer("hold_key", "ctrl+shift space 2"))
        XCTAssertEqual([hold.keys, hold.seconds], ["ctrl+shift space", "2"])
        let key = DesktopInputs.Act(pointer("key", "ctrl+s"))
        XCTAssertEqual(key.keys, "ctrl+s")
        XCTAssertEqual(DesktopInputs.Act(pointer("type", "12")).count, "12")
    }
}
