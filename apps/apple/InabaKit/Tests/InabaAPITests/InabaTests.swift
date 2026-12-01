import Connect
import Foundation
@testable import InabaAPI
import XCTest

final class InabaTests: XCTestCase {
    func testTheTokenGoesOnEveryCallAndKeepsTheRest() {
        let r = HTTPRequest<Void>(url: URL(string: "https://x/a")!, headers: ["X-A": ["1"]], message: (), method: .post, trailers: nil, idempotencyLevel: .unknown)
        let out = Bearer(token: "s3cret").authorized(r)
        XCTAssertEqual(out.headers["Authorization"], ["Bearer s3cret"])
        XCTAssertEqual(out.headers["X-A"], ["1"])
        XCTAssertEqual(out.url, r.url)
    }

    func testAHostIsReachedUnderTheServersOwnPath() {
        XCTAssertEqual(Inaba(server: URL(string: "https://example.com")!, token: nil).hostURL("h1").absoluteString, "https://example.com/hosts/h1")
        XCTAssertEqual(Inaba(server: URL(string: "https://example.com/inaba/")!, token: nil).hostURL("h1").absoluteString, "https://example.com/inaba/hosts/h1")
    }
}

final class SingleSignOnTests: XCTestCase {
    func testTheBrowserGetsTheChallengeNotTheVerifier() throws {
        let sso = SingleSignOn(server: URL(string: "https://example.com/inaba")!)
        let u = try XCTUnwrap(URLComponents(url: sso.url, resolvingAgainstBaseURL: false))
        XCTAssertEqual(u.path, "/inaba/auth/oidc/login")
        let challenge = try XCTUnwrap(u.queryItems?.first { $0.name == "app" }?.value)
        // 32 bytes of SHA-256, base64url, unpadded: what the server checks it against.
        XCTAssertEqual(challenge.count, 43)
        XCTAssertFalse(challenge.contains("=") || challenge.contains("+") || challenge.contains("/"))
        XCTAssertFalse(sso.url.absoluteString.contains(sso.verifier))
        XCTAssertNotEqual(SingleSignOn(server: sso.server).verifier, sso.verifier)
    }

    func testAnErrorComesBackAsTheServersReason() async {
        let sso = SingleSignOn(server: URL(string: "https://example.com")!)
        do {
            _ = try await sso.finish(URL(string: "me.alex4386.inaba://oidc-callback?error=refused")!, device: "t")
            XCTFail("signed in without a code")
        } catch let e as SingleSignOnError {
            XCTAssertEqual(e.reason, "refused")
        } catch {
            XCTFail("\(error)")
        }
    }
}

final class ServerAddressTests: XCTestCase {
    func testWhatIsTypedOrPastedIsTheServer() {
        let cases = [
            "inaba.example.com": "https://inaba.example.com",
            " https://inaba.example.com/ ": "https://inaba.example.com",
            "https://inaba.example.com/ui": "https://inaba.example.com",
            // The address bar of any page.
            "https://inaba.example.com/ui/hosts/h1/threads/t1?x=1#y": "https://inaba.example.com",
            "http://nas.local:8080/ui/": "http://nas.local:8080",
            // A server behind a path prefix keeps it.
            "https://example.com/inaba/ui/hosts": "https://example.com/inaba",
        ]
        for (typed, want) in cases {
            XCTAssertEqual(Inaba.serverURL(typed)?.absoluteString, want, typed)
        }
        for bad in ["", "ftp://x", "https://", "not a url at all://"] {
            XCTAssertNil(Inaba.serverURL(bad), bad)
        }
    }
}
