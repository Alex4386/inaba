import CoreGraphics
@testable import InabaAPI
import XCTest

/// PointerShape mirrors the web's web/src/lib/cursor.ts (cursorPlan) and BrowserPanel.tsx's SHAPES.
final class PointerShapeTests: XCTestCase {
    func testAPointerIsTheSizeItIsOnThePictureButNotASpeck() {
        // A Retina Mac's 64-pixel arrow, on a picture at half size.
        let half = PointerShape.drawn(image: CGSize(width: 64, height: 64), hot: CGPoint(x: 8, y: 6), scale: 0.5)
        XCTAssertEqual(half.size, CGSize(width: 32, height: 32))
        XCTAssertEqual(half.hot, CGPoint(x: 4, y: 3))
        // A 32-pixel pointer of a 4K screen in a small pane.
        XCTAssertEqual(PointerShape.drawn(image: CGSize(width: 32, height: 32), hot: .zero, scale: 0.1).size, CGSize(width: 16, height: 16))
    }

    func testKeywordsHaveSymbols() {
        XCTAssertEqual(PointerShape.symbol("text").name, "character.cursor.ibeam")
        XCTAssertTrue(PointerShape.symbol("ew-resize").middle)
        XCTAssertEqual(PointerShape.symbol("pointer").middle, false)
        XCTAssertEqual(PointerShape.symbol("something-new").name, "cursorarrow")
    }
}
