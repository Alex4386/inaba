@testable import InabaAPI
import XCTest

final class ProjectBrowserTests: XCTestCase {
    func testAnEntryWithNothingToKeepGoes() {
        XCTAssertNil(projectBrowserEntry(profile: "", flags: []))
        XCTAssertEqual(projectBrowserEntry(profile: "", flags: ["lang=ko"])?.flags, ["lang=ko"])
        XCTAssertEqual(projectBrowserEntry(profile: "work", flags: [])?.profile, "work")
    }
}
