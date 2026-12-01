import Foundation
@testable import InabaAPI
import XCTest

/// Against a real inaba-server, when INABA_TEST_SERVER, INABA_TEST_USER and INABA_TEST_PASSWORD say
/// where and who (a throwaway one: it makes an API token there).
final class ServerTests: XCTestCase {
    func testSigningInKeepsATokenThatCallsTheServerAndItsHosts() async throws {
        let env = ProcessInfo.processInfo.environment
        guard let s = env["INABA_TEST_SERVER"], let user = env["INABA_TEST_USER"], let pass = env["INABA_TEST_PASSWORD"] else {
            throw XCTSkip("no INABA_TEST_SERVER")
        }
        let (inaba, me) = try await Inaba.signIn(server: URL(string: s)!, username: user, password: pass, device: "InabaKit test")
        XCTAssertEqual(me.name, user)
        XCTAssertNotNil(inaba.token)
        // The token alone, with no cookie, is signed in.
        let again = Inaba(server: inaba.server, token: inaba.token)
        _ = try await again.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).value()
        let tokens = try await again.auth.listTokens(request: Inaba_V1_ListTokensRequest()).value()
        XCTAssertTrue(tokens.tokens.contains { $0.name == "InabaKit test" })
        // Signing out revokes the token signing in made.
        XCTAssertNotNil(inaba.tokenID)
        await inaba.revoke()
        let gone = await again.auth.whoAmI(request: Inaba_V1_WhoAmIRequest())
        XCTAssertEqual(gone.error?.code, .unauthenticated)
        // A wrong password is the server's error, not a crash or a hang.
        do {
            _ = try await Inaba.signIn(server: inaba.server, username: user, password: "wrong-password", device: "x")
            XCTFail("signed in with a wrong password")
        } catch let e as ConnectError {
            XCTAssertEqual(e.code, .unauthenticated)
        }
        // Without a token, nothing but the public calls.
        let none = await Inaba(server: inaba.server, token: nil).hosts.listHosts(request: Inaba_V1_ListHostsRequest())
        XCTAssertEqual(none.error?.code, .unauthenticated)
    }
}
