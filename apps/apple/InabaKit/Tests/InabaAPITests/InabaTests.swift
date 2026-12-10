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

    func testARefusedTokenIsToldFromUnaryCallsAndStreams() {
        let told = Counter()
        let b = Bearer(token: "s3cret") { told.add() }
        let refused = ConnectError(code: .unauthenticated, message: "no")
        b.handleUnaryResponse(ResponseMessage<Inaba_V1_User>(code: .unauthenticated, result: .failure(refused))) { _ in }
        XCTAssertEqual(told.n, 1)
        b.handleStreamResult(StreamResult<Inaba_V1_User>.complete(code: .unauthenticated, error: refused, trailers: nil)) { _ in }
        XCTAssertEqual(told.n, 2)
        // Anything else is not about the token.
        b.handleUnaryResponse(ResponseMessage<Inaba_V1_User>(code: .permissionDenied, result: .failure(ConnectError(code: .permissionDenied, message: nil)))) { _ in }
        b.handleUnaryResponse(ResponseMessage<Inaba_V1_User>(result: .success(Inaba_V1_User()))) { _ in }
        b.handleStreamResult(StreamResult<Inaba_V1_User>.complete(code: .unavailable, error: nil, trailers: nil)) { _ in }
        b.handleStreamResult(StreamResult<Inaba_V1_User>.message(Inaba_V1_User())) { _ in }
        XCTAssertEqual(told.n, 2)
    }

    func testAHostIsReachedUnderTheServersOwnPath() {
        XCTAssertEqual(Inaba(server: URL(string: "https://example.com")!, token: nil).hostURL("h1").absoluteString, "https://example.com/hosts/h1")
        XCTAssertEqual(Inaba(server: URL(string: "https://example.com/inaba/")!, token: nil).hostURL("h1").absoluteString, "https://example.com/inaba/hosts/h1")
    }

    func testAHostsOwnPathIsRelayedUnderV1Hosts() {
        let root = URL(string: "https://example.com/inaba/")!
        let host = InabaHost(id: "h1", client: Inaba(server: root, token: nil).client(root), root: root, token: "s3cret")
        let req = host.request("/v1/device-hub/vendor/serve-emu/ws?device=a%20b&frame-meta=1", socket: true)
        XCTAssertEqual(req.url?.absoluteString, "wss://example.com/inaba/v1/hosts/h1/device-hub/vendor/serve-emu/ws?device=a%20b&frame-meta=1")
        XCTAssertEqual(req.value(forHTTPHeaderField: "Authorization"), "Bearer s3cret")
        XCTAssertEqual(host.request("/v1/device-hub/x").url?.absoluteString, "https://example.com/inaba/v1/hosts/h1/device-hub/x")
    }
}

final class AppSignInTests: XCTestCase {
    func testTheBrowserGetsTheChallengeNotTheVerifier() throws {
        let signIn = AppSignIn(server: URL(string: "https://example.com/inaba")!)
        let u = try XCTUnwrap(URLComponents(url: signIn.url, resolvingAgainstBaseURL: false))
        XCTAssertEqual(u.path, "/inaba/ui/")
        let challenge = try XCTUnwrap(u.queryItems?.first { $0.name == "app" }?.value)
        // 32 bytes of SHA-256, base64url, unpadded: what the server checks it against.
        XCTAssertEqual(challenge.count, 43)
        XCTAssertFalse(challenge.contains("=") || challenge.contains("+") || challenge.contains("/"))
        XCTAssertFalse(signIn.url.absoluteString.contains(signIn.verifier))
        XCTAssertNotEqual(AppSignIn(server: signIn.server).verifier, signIn.verifier)
    }

    func testABrowserThatComesBackWithoutACodeDidNotSignIn() async {
        let signIn = AppSignIn(server: URL(string: "https://example.com")!)
        do {
            _ = try await signIn.finish(URL(string: "me.alex4386.inaba://auth-callback?error=x")!, device: "t")
            XCTFail("signed in without a code")
        } catch is AppSignInError {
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

private final class Counter: @unchecked Sendable {
    private let lock = NSLock()
    private var count = 0
    var n: Int { lock.withLock { count } }
    func add() { lock.withLock { count += 1 } }
}
