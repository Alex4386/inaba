import Foundation
@testable import InabaAPI
import XCTest

/// PageSound mirrors the web's web/src/modules/browser/pcm.ts.
final class PageSoundTests: XCTestCase {
    private func pcm(_ samples: Int16...) -> Data {
        samples.withUnsafeBufferPointer { Data(buffer: $0) }
    }

    func testTheChannelsComeApart() {
        XCTAssertEqual(PageSound.channels(pcm: pcm(16384, -16384, 0, 32767), count: 2), [[0.5, 0], [-0.5, 32767 / 32768]])
        XCTAssertEqual(PageSound.channels(pcm: pcm(1, 2, 3), count: 1).count, 1)
    }

    func testNoWholeFrameIsNothing() {
        XCTAssertEqual(PageSound.channels(pcm: Data([1]), count: 2), [])
        XCTAssertEqual(PageSound.channels(pcm: pcm(1, 2), count: 0), [])
        // A frame cut short is left out.
        XCTAssertEqual(PageSound.channels(pcm: pcm(1, 2, 3), count: 2)[0].count, 1)
    }
}
