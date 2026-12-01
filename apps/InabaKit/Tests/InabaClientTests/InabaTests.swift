import Connect
import Foundation
@testable import InabaClient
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
