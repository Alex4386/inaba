@testable import InabaAPI
import XCTest

final class AccountTests: XCTestCase {
    func testAgentLanguageFollowsTheChoice() {
        XCTAssertEqual(AgentLanguage.tag(choice: "interface", interface: "ko"), "ko")
        XCTAssertEqual(AgentLanguage.tag(choice: "", interface: "ja"), "ja")
        XCTAssertEqual(AgentLanguage.tag(choice: "auto", interface: "ko"), "")
        XCTAssertEqual(AgentLanguage.tag(choice: "zh-Hant", interface: "en"), "zh-Hant")
    }

    func testBrowsersAreNamedAsPeopleCallThem() {
        XCTAssertEqual(browserName("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15"), "Safari · macOS")
        XCTAssertEqual(browserName("Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Version/18.0 Mobile/15E148 Safari/604.1"), "Safari · iOS")
        XCTAssertEqual(browserName("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120.0 Safari/537.36 Edg/120.0"), "Edge · Windows")
        XCTAssertEqual(browserName("curl/8.0"), "curl/8.0")
        XCTAssertEqual(browserName(""), "—")
    }

    func testAPasswordIsCheckedAsTheServerChecksIt() {
        XCTAssertEqual(Password.minimum, 8)
        XCTAssertTrue(Password.valid("12345678"))
        XCTAssertFalse(Password.valid("1234567"))
        XCTAssertFalse(Password.valid(""))
        // Seven characters as Swift counts them, eight code points as the server does.
        XCTAssertTrue(Password.valid("123456e\u{301}"))
    }

    func testAllEventsAreSentAsNone() {
        // The server's list, through libinaba.
        XCTAssertEqual(ChannelEvents.all, ["turn.ended", "turn.failed", "input.needed", "agent.notified"])
        XCTAssertEqual(ChannelEvents.wire(Set(ChannelEvents.all)), [])
        XCTAssertEqual(ChannelEvents.wire(["input.needed", "turn.ended"]), ["turn.ended", "input.needed"])
        XCTAssertEqual(ChannelEvents.chosen([]), Set(ChannelEvents.all))
        XCTAssertEqual(ChannelEvents.chosen(["turn.failed"]), ["turn.failed"])
    }
}
