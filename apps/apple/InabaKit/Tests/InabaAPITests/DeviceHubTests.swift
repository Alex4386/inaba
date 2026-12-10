import CoreGraphics
@testable import InabaAPI
import XCTest

/// DeviceHub mirrors the web's stream.ts: these are stream.test.ts's cases (web/src/modules/devices/stream.test.ts),
/// with the avcC and AVCC sample yoke makes for VideoToolbox, which the web leaves to WebCodecs.
final class DeviceHubTests: XCTestCase {
    /// One stream.avcc record: [u32 BE 1 + payload length][tag][payload].
    private func record(_ tag: UInt8, _ payload: [UInt8]) -> [UInt8] {
        let n = UInt32(1 + payload.count)
        return [UInt8(n >> 24), UInt8(n >> 16 & 0xff), UInt8(n >> 8 & 0xff), UInt8(n & 0xff), tag] + payload
    }

    func testTakesEveryWholeRecord() {
        let (records, rest) = DeviceHub.takeRecords(record(1, [1, 0x64, 0, 0x1f]) + record(2, [9, 9]) + record(3, []))
        XCTAssertEqual(records.map(\.tag), [1, 2, 3])
        XCTAssertEqual(records.map(\.payload), [[1, 0x64, 0, 0x1f], [9, 9], []])
        XCTAssertTrue(rest.isEmpty)
    }

    func testKeepsASplitRecordUntilWhole() {
        let bytes = record(2, [1, 2, 3]) + record(3, [4])
        var (records, rest) = DeviceHub.takeRecords(Array(bytes[0..<6]))
        XCTAssertEqual(records, [])
        XCTAssertEqual(rest.count, 6)
        (records, rest) = DeviceHub.takeRecords(rest + bytes[6..<10])
        XCTAssertEqual(records.map(\.tag), [2])
        XCTAssertEqual(rest, [0, 0])
        (records, rest) = DeviceHub.takeRecords(rest + bytes[10...])
        XCTAssertEqual(records, [DeviceHub.Record(tag: 3, payload: [4])])
        XCTAssertTrue(rest.isEmpty)
    }

    func testSkipsAZeroLength() {
        XCTAssertEqual(DeviceHub.takeRecords([0, 0, 0, 0] + record(4, [0xff, 0xd8])).records.map(\.tag), [4])
    }

    /// A serve-emu frame header: SEMU, version, flags, reserved, pts, and in version 2 the send time.
    private func header(_ version: UInt8, key: Bool, pts: UInt64) -> [UInt8] {
        var out: [UInt8] = [0x53, 0x45, 0x4d, 0x55, version, key ? 1 : 0, 0, 0]
        out += (0..<8).map { UInt8(pts >> (56 - 8 * $0) & 0xff) }
        if version == 2 { out += (0..<8).map { UInt8(UInt64(1_700_000_000_000_000) >> (56 - 8 * $0) & 0xff) } }
        return out
    }

    private let annexB: [UInt8] = [0, 0, 0, 1, 0x65, 0xaa]

    func testReadsAVersion2Header() {
        let frame = DeviceHub.parseFrame(header(2, key: true, pts: 33_333) + annexB)
        XCTAssertEqual(frame, DeviceHub.EmuFrame(key: true, pts: 33_333, payload: annexB))
    }

    func testReadsAVersion1Header() {
        XCTAssertEqual(DeviceHub.parseFrame(header(1, key: false, pts: 5) + annexB), DeviceHub.EmuFrame(key: false, pts: 5, payload: annexB))
    }

    func testTakesAFrameWithoutTheMagicAsBareAnnexB() {
        XCTAssertEqual(DeviceHub.parseFrame(annexB), DeviceHub.EmuFrame(key: nil, pts: nil, payload: annexB))
    }

    func testDropsAPtsTooLargeForANumber() {
        XCTAssertNil(DeviceHub.parseFrame(header(2, key: true, pts: 1 << 60) + annexB).pts)
    }

    func testSplitsOnThreeAndFourByteStartCodes() {
        let au: [UInt8] = [0, 0, 0, 1, 0x67, 1, 2, 0, 0, 1, 0x68, 3, 0, 0, 0, 1, 0x65, 4, 5]
        XCTAssertEqual(DeviceHub.nalUnits(au), [[0x67, 1, 2], [0x68, 3], [0x65, 4, 5]])
    }

    func testAvccSampleLeavesOutParameterSets() {
        XCTAssertEqual(DeviceHub.avccSample([[0x67, 1, 2], [0x68, 3], [0x09, 0xf0], [0x65, 4, 5]]), [0, 0, 0, 3, 0x65, 4, 5])
    }

    func testReadsAnAvcC() {
        // Version, profile, compatibility, level, 4-byte lengths, one SPS, one PPS.
        let avcC: [UInt8] = [1, 0x64, 0, 0x1f, 0xff, 0xe1, 0, 3, 0x67, 0x64, 0x1f, 1, 0, 2, 0x68, 0xee]
        XCTAssertEqual(DeviceHub.parameterSets(avcC: avcC), DeviceHub.ParameterSets(sps: [[0x67, 0x64, 0x1f]], pps: [[0x68, 0xee]], nalLength: 4))
        XCTAssertNil(DeviceHub.parameterSets(avcC: Array(avcC[0..<10])))
    }

    func testTaggedPutsTheTagBeforeTheJSON() throws {
        let bytes = DeviceHub.tagged(3, ["type": "begin", "x": 0.5, "y": 0.25])
        XCTAssertEqual(bytes.first, 3)
        let body = try JSONSerialization.jsonObject(with: bytes.dropFirst()) as? NSDictionary
        XCTAssertEqual(body, ["type": "begin", "x": 0.5, "y": 0.25] as NSDictionary)
        XCTAssertEqual(DeviceHub.tagged(17), Data([17]))
    }

    func testHidUsages() {
        let cases: [(String, Int?)] = [("KeyA", 4), ("KeyZ", 29), ("Digit1", 30), ("Digit9", 38), ("Digit0", 39), ("F1", 58), ("F12", 69),
                                       ("Numpad1", 89), ("Numpad0", 98), ("Enter", 40), ("ArrowUp", 82), ("MetaRight", 231), ("Fn", nil)]
        for (code, usage) in cases { XCTAssertEqual(DeviceHub.hidUsage(code), usage, code) }
    }

    func testAndroidKeys() {
        typealias K = DeviceHub.Key
        XCTAssertEqual(DeviceHub.androidKey(K(key: "a", code: "KeyA")), ["type": "text", "text": "a", "ack": false])
        XCTAssertEqual(DeviceHub.androidKey(K(key: "Backspace")), ["type": "key", "keycode": 67, "metaState": 0, "ack": false])
        XCTAssertEqual(DeviceHub.androidKey(K(key: "ArrowLeft", shift: true, ctrl: true)), ["type": "key", "keycode": 21, "metaState": 0x1001, "ack": false])
        XCTAssertEqual(DeviceHub.androidKey(K(key: "c", code: "KeyC", ctrl: true)), ["type": "key", "keycode": 31, "metaState": 0x1000, "ack": false])
        XCTAssertNil(DeviceHub.androidKey(K(key: "q", code: "KeyQ", ctrl: true)))
        XCTAssertEqual(DeviceHub.androidKey(K(key: "Escape")), ["type": "back", "ack": false])
    }

    func testTextChunks() {
        XCTAssertEqual(DeviceHub.textChunks("hello", max: 300), ["hello"])
        XCTAssertEqual(DeviceHub.textChunks("", max: 300), [])
        let text = String(repeating: "가", count: 150) + String(repeating: "😀", count: 80)
        let chunks = DeviceHub.textChunks(text, max: 300)
        XCTAssertEqual(chunks.joined(), text)
        for c in chunks { XCTAssertLessThanOrEqual(c.utf8.count, 300) }
        XCTAssertEqual(chunks.first, String(repeating: "가", count: 100))
    }

    func testOrientation() {
        for o in DeviceHub.Orientation.allCases {
            XCTAssertEqual(DeviceHub.shownPoint(o, DeviceHub.rawPoint(o, CGPoint(x: 0.25, y: 0.625))), CGPoint(x: 0.25, y: 0.625))
        }
        XCTAssertEqual(DeviceHub.rawPoint(.landscapeLeft, CGPoint(x: 0.25, y: 0.625)), CGPoint(x: 0.625, y: 0.75))
        XCTAssertEqual(DeviceHub.rawPoint(.landscapeRight, CGPoint(x: 0.25, y: 0.5)), CGPoint(x: 0.5, y: 0.25))
        XCTAssertEqual(DeviceHub.Orientation.allCases.map(\.next), [.landscapeLeft, .portraitUpsideDown, .landscapeRight, .portrait])
    }

    private func touch(_ x: Double, _ y: Double, _ width: Double = 0, _ height: Double = 0) -> Inaba_V1_AgentTouch {
        .with { ($0.x, $0.y, $0.width, $0.height) = (x, y, width, height) }
    }

    func testTouchPointUsesTheAgentsOwnSize() {
        XCTAssertEqual(DeviceHub.touchPoint(touch(100, 400, 200, 800), platform: .ios, screen: nil), CGPoint(x: 0.5, y: 0.5))
        XCTAssertEqual(DeviceHub.touchPoint(touch(-5, 900, 200, 800), platform: .android, screen: nil), CGPoint(x: 0, y: 1))
    }

    func testTouchPointFallsBackToThePicturesSizeOnAndroidOnly() {
        let screen = DeviceHub.ScreenSize(width: 1080, height: 2400, orientation: .portrait)
        XCTAssertEqual(DeviceHub.touchPoint(touch(540, 600), platform: .android, screen: screen), CGPoint(x: 0.5, y: 0.25))
        XCTAssertNil(DeviceHub.touchPoint(touch(540, 600), platform: .android, screen: nil))
        XCTAssertNil(DeviceHub.touchPoint(touch(540, 600), platform: .ios, screen: screen))
    }

    func testTouchPointTurnsARawPointOnATurnedSimulator() {
        let screen = DeviceHub.ScreenSize(width: 1170, height: 2532, orientation: .landscapeLeft)
        XCTAssertEqual(DeviceHub.touchPoint(touch(50, 200, 200, 800), platform: .ios, screen: screen), DeviceHub.shownPoint(.landscapeLeft, CGPoint(x: 0.25, y: 0.25)))
        XCTAssertEqual(DeviceHub.touchPoint(touch(200, 50, 800, 200), platform: .ios, screen: screen), CGPoint(x: 0.25, y: 0.25))
    }
}
