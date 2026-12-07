import CryptoKit
import Foundation
@testable import InabaPush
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
        // The watch's opener, CryptoKit's, opens the same and refuses the same.
        XCTAssertEqual(try SealedPush.openWithCryptoKit(XCTUnwrap(Data(base64URL: sealed)), with: key), m)
        XCTAssertThrowsError(try SealedPush.openWithCryptoKit(bad, with: key))
        XCTAssertThrowsError(try SealedPush.openWithCryptoKit(XCTUnwrap(Data(base64URL: sealed)), with: Curve25519.KeyAgreement.PrivateKey()))
        XCTAssertThrowsError(try SealedPush.openWithCryptoKit(Data([1, 2, 3]), with: key))
    }

    func testTheRelayIsAskedWithTheTokenInHex() throws {
        let body = PushRelay.request(token: Data([0xA1, 0xB2, 0x0C]), sandbox: true, serverKey: "k")
        let got = try XCTUnwrap(JSONSerialization.jsonObject(with: body) as? [String: Any])
        XCTAssertEqual(got["platform"] as? String, "apns")
        XCTAssertEqual(got["token"] as? String, "a1b20c")
        XCTAssertEqual(got["sandbox"] as? Bool, true)
        XCTAssertEqual(got["server_key"] as? String, "k")
        XCTAssertNil(got["apart"])
        let watch = try XCTUnwrap(JSONSerialization.jsonObject(with: PushRelay.request(token: Data([1]), sandbox: false, serverKey: "k", platform: "apns-watch", apart: true)) as? [String: Any])
        XCTAssertEqual(watch["platform"] as? String, "apns-watch")
        XCTAssertEqual(watch["apart"] as? Bool, true)
    }
}
