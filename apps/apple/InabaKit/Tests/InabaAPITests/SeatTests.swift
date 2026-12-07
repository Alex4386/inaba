@testable import InabaAPI
import XCTest

/// Whose the seat is, which a reply written into a notification goes by: take it when free or one's own, never another user's.
final class SeatTests: XCTestCase {
    private func heartbeat(driver: String, mine: [String], other: [String] = []) -> Inaba_V1_HeartbeatResponse {
        var r = Inaba_V1_HeartbeatResponse()
        (r.driver, r.clients) = (driver, mine)
        if !other.isEmpty {
            var p = Inaba_V1_Presence()
            (p.userID, p.threadID, p.clients) = ("them", "t", other)
            r.present = [p]
        }
        return r
    }

    func testFree() {
        let s = Seat(heartbeat(driver: "", mine: ["reply"]), client: "reply", thread: "t", me: "me")
        XCTAssertFalse(s.taken)
        XCTAssertFalse(s.byAnotherUser)
    }

    func testMyOtherTab() {
        let s = Seat(heartbeat(driver: "tab", mine: ["tab", "reply"]), client: "reply", thread: "t", me: "me")
        XCTAssertFalse(s.mine)
        XCTAssertFalse(s.byAnotherUser)
    }

    func testAnotherUser() {
        let s = Seat(heartbeat(driver: "theirs", mine: ["reply"], other: ["theirs"]), client: "reply", thread: "t", me: "me")
        XCTAssertTrue(s.byAnotherUser)
        XCTAssertFalse(s.mayTake(takesSeats: false))
    }
}
