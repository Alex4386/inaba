import CryptoKit
import Foundation
import InabaActivity
import XCTest

final class ActivityTests: XCTestCase {
    // Sealed by the server's Go (internal/pushseal.Seal) to the key InabaPushTests uses.
    let priv = "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA"
    let sealed = "AedxJH1C5ytzxfrOgwO7Ivc8VBRxcbbp1zKk9aew7q9PfTUt9LqAcJ86aGOoXfI73gNZWNUvuiS-KD58g7GIIGTIoQhLWamgDof9VzPgL2ggEWf_4UlS4tQYquQJ7rA4"

    func testTheWidgetOpensTheTurnTheServerSealed() throws {
        let key = try Curve25519.KeyAgreement.PrivateKey(rawRepresentation: XCTUnwrap(Data(base64URL: priv)))
        XCTAssertEqual(try SealedTurn.open(base64URL: sealed, with: key), TurnState(phase: .waiting, at: 1_765_000_000))
        // Another key, or a changed byte, opens nothing.
        XCTAssertThrowsError(try SealedTurn.open(base64URL: sealed, with: Curve25519.KeyAgreement.PrivateKey()))
        var bad = try XCTUnwrap(Data(base64URL: sealed))
        bad[bad.count - 1] ^= 1
        XCTAssertThrowsError(try SealedTurn.open(bad, with: key))
        XCTAssertThrowsError(try SealedTurn.open(Data([1, 2, 3]), with: key))
        XCTAssertThrowsError(try SealedTurn.open(Data(), with: key))
    }
}
