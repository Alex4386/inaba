import CryptoKit
import Foundation
import InabaActivity
import InabaPush
import XCTest

final class PushTests: XCTestCase {
    // Sealed by the server's Go (internal/pushseal, TestTheAppOpensWhatGoSeals keeps the same vector).
    let priv = "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA"
    let sealed = "AVwhLLPDjGdwCZHjOJCIJLiz2d71hkKIVc7YrQT6CWJX7iDbn9UD583CgK6q8kvl3FaC2gdI1Gz-W5cCP6MIsCmEwaYIj24ErRpZzFDZOGfU_xByGkcMCuP_JZOY5_j9WdsRUJEKaWoVOhe5pVsTdDjuuEEyVaj-ydOsDg5GwAHqvGwmLlOBluC-X7BahF8jOIrOzTrxP8EdszKtI54wSA"

    func testTheAppOpensWhatTheServerSealed() throws {
        let key = try Curve25519.KeyAgreement.PrivateKey(rawRepresentation: XCTUnwrap(Data(base64URL: priv)))
        XCTAssertEqual(key.publicKey.rawRepresentation.base64URLEncoded, "B6N8vBQgk8i3VdwbEOhstCY3StFqqFPtC9_AsrhtHHw")
        let m = try SealedPush.open(base64URL: sealed, with: key)
        XCTAssertEqual(m, PushMessage(title: "Needs you", body: "Allow rm -rf?", url: "/ui/hosts/h1/threads/t1", tag: "t1", high: true))
        // Another key, or a changed byte, opens nothing.
        XCTAssertThrowsError(try SealedPush.open(base64URL: sealed, with: Curve25519.KeyAgreement.PrivateKey()))
        var bad = try XCTUnwrap(Data(base64URL: sealed))
        bad[bad.count - 1] ^= 1
        XCTAssertThrowsError(try SealedPush.open(bad, with: key))
        XCTAssertThrowsError(try SealedPush.open(Data([1, 2, 3]), with: key))
        XCTAssertThrowsError(try SealedPush.open(Data(), with: key))
    }

    // A withdrawal has no title or body, as the server leaves them empty, and libinaba says which shown ones it removes.
    func testAWithdrawal() throws {
        let m = try JSONDecoder().decode(PushMessage.self, from: Data(#"{"title":"","body":"","url":"","tag":"","withdraw":[{"tag":"t1/input.needed","before":20}]}"#.utf8))
        let ws = try XCTUnwrap(m.withdraw)
        XCTAssertEqual(ws, [PushMessage.Withdrawal(tag: "t1/input.needed", before: 20)])
        let shown = [Withdrawals.Shown(tag: "t1/input.needed", at: 10), .init(tag: "t1/input.needed", at: 30), .init(tag: "t1/turn.ended", at: 10)]
        XCTAssertEqual(Withdrawals.removed(shown, by: ws), [0])
    }
}
