@testable import InabaAPI
import XCTest

final class ProjectBrowserTests: XCTestCase {
    private func profile(_ sharing: Inaba_V1_BrowserSharing = .unspecified, name: String = "") -> Inaba_V1_BrowserProfile {
        var p = Inaba_V1_BrowserProfile()
        (p.sharing, p.profile) = (sharing, name)
        return p
    }

    func testModeFollowsTheProjectsEntry() {
        XCTAssertEqual(ProjectBrowserMode(nil), .host)
        XCTAssertEqual(ProjectBrowserMode(profile()), .host)
        XCTAssertEqual(ProjectBrowserMode(profile(.project)), .own)
        XCTAssertEqual(ProjectBrowserMode(profile(.thread)), .thread)
        XCTAssertEqual(ProjectBrowserMode(profile(.thread, name: "main")), .named)
    }

    func testAnEntryWithNothingToKeepGoes() {
        XCTAssertNil(ProjectBrowserMode.host.profile(name: "main", flags: []))
        XCTAssertEqual(ProjectBrowserMode.host.profile(name: "", flags: ["lang=ko"])?.flags, ["lang=ko"])
        XCTAssertEqual(ProjectBrowserMode.named.profile(name: " main ", flags: [])?.profile, "main")
        XCTAssertEqual(ProjectBrowserMode.own.profile(name: "x", flags: []), profile(.project))
    }

    func testResetTargetIsTheProfileTheHostUses() {
        var s = Inaba_V1_BrowserSettings()
        XCTAssertEqual(browserResetTarget(s, project: "p")?.projectID, "p")
        s.defaults = profile(name: "shared")
        XCTAssertEqual(browserResetTarget(s, project: "p")?.profile, "shared")
        s.projects["p"] = profile(.project)
        XCTAssertEqual(browserResetTarget(s, project: "p")?.projectID, "p")
        s.projects["p"] = profile(.thread)
        XCTAssertNil(browserResetTarget(s, project: "p"))
        s.projects["p"] = profile(name: "mine")
        XCTAssertEqual(browserResetTarget(s, project: "p")?.profile, "mine")
        s.projects = [:]
        s.defaults = profile(.thread)
        XCTAssertNil(browserResetTarget(s, project: "p"))
    }
}
