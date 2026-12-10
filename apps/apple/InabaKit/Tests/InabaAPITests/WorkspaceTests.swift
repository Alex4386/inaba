import Foundation
@testable import InabaAPI
import XCTest

final class WorkspaceTests: XCTestCase {
    private func thread(_ id: String, project: String = "", at seconds: TimeInterval, pinned: Bool = false) -> Inaba_V1_Thread {
        var t = Inaba_V1_Thread()
        (t.id, t.projectID, t.updatedAt) = (id, project, .init(date: Date(timeIntervalSince1970: seconds)))
        if pinned { t.labels["pinned"] = "true" }
        return t
    }

    private func project(_ id: String, _ name: String, added seconds: TimeInterval, pinned: Bool = false) -> Inaba_V1_Project {
        var p = Inaba_V1_Project()
        (p.id, p.name, p.createdAt, p.pinned) = (id, name, .init(date: Date(timeIntervalSince1970: seconds)), pinned)
        return p
    }

    func testADataURLGivesItsBytesOnlyWhenBase64() {
        XCTAssertEqual(Data(dataURL: "data:image/png;base64,aGk="), Data("hi".utf8))
        XCTAssertNil(Data(dataURL: "data:text/plain,hi"))
        XCTAssertNil(Data(dataURL: "https://example.com/a.png"))
    }

    func testThreadStateFollowsTheWebUI() {
        var t = Inaba_V1_Thread()
        t.status = .idle
        XCTAssertEqual(t.state, .notStarted)
        t.activitySeq = 3
        XCTAssertEqual(t.state, .done)
        t.mode = .terminal
        XCTAssertEqual(t.state, .inTerminal)
        t.lastTurnFailed = true
        XCTAssertEqual(t.state, .failed)
        t.backgroundAgents = 2
        XCTAssertEqual(t.state, .background(2))
        XCTAssertTrue(t.isWorking)
        t.waitingFor = ["Wait for the release", "Watch the build"]
        XCTAssertEqual(t.state, .waiting("Wait for the release", 1))
        t.backgroundAgents = 0
        t.waitingFor = ["Wait for the release"]
        XCTAssertEqual(t.state, .waiting("Wait for the release", 0))
        XCTAssertTrue(t.isWorking)
        t.status = .running
        t.activity = "Bash"
        XCTAssertEqual(t.state, .working("Bash"))
        XCTAssertFalse(t.hasFailed)
        t.status = .waiting
        XCTAssertEqual(t.state, .asks)
    }

    func testUnreadNeedsTheMarks() {
        var t = thread("a", at: 0)
        t.activitySeq = 5
        XCTAssertFalse(t.isUnread(marks: nil))
        XCTAssertTrue(t.isUnread(marks: [:]))
        XCTAssertTrue(t.isUnread(marks: ["a": 4]))
        XCTAssertFalse(t.isUnread(marks: ["a": 5]))
    }

    func testThreadsNewestThenPinnedFirst() {
        let list = newest([thread("old", at: 1), thread("b", at: 5), thread("a", at: 5), thread("pin", at: 0, pinned: true)])
        XCTAssertEqual(list.map(\.id), ["a", "b", "old", "pin"])
        XCTAssertEqual(pinnedFirst(list).map(\.id), ["pin", "a", "b", "old"])
    }

    func testRecentPutsAsksThenWorkingThenTheLatestOfTheRest() {
        var a = Inaba_V1_Host(), b = Inaba_V1_Host()
        (a.id, b.id) = ("a", "b")
        var asks = thread("asks", at: 1)
        asks.status = .waiting
        var working = thread("working", at: 2)
        working.status = .running
        var waiting = thread("waits", at: 3)
        waiting.waitingFor = ["Watch the build"]
        var archived = thread("archived", at: 9)
        archived.labels["archived"] = "true"
        let all = [HostThread(host: a, thread: asks), HostThread(host: b, thread: working), HostThread(host: a, thread: waiting),
                   HostThread(host: a, thread: archived), HostThread(host: a, thread: thread("old", at: 4)),
                   HostThread(host: b, thread: thread("same", at: 5)), HostThread(host: a, thread: thread("same", at: 5))]
        let r = RecentThreads(all, limit: 1)
        XCTAssertEqual(r.asks.map(\.id), ["a/asks"])
        XCTAssertEqual(r.working.map(\.id), ["a/waits", "b/working"])
        // The same moment on two hosts: by host, as the watch has always ordered them.
        XCTAssertEqual(r.earlier.map(\.id), ["a/same"])
        XCTAssertEqual(r.more, 2)
        XCTAssertEqual(RecentThreads(all, limit: 10).earlier.map(\.id), ["a/same", "b/same", "a/old"])
    }

    func testProjectsSortPinnedFirst() {
        let ps = [project("x", "Zeta", added: 10), project("y", "alpha", added: 20), project("z", "Mid", added: 1, pinned: true)]
        let ts = [thread("t", project: "x", at: 100)]
        XCTAssertEqual(sortProjects(ps, threads: ts, by: .recent).map(\.id), ["z", "x", "y"])
        XCTAssertEqual(sortProjects(ps, threads: ts, by: .name).map(\.id), ["z", "y", "x"])
        XCTAssertEqual(sortProjects(ps, threads: ts, by: .created).map(\.id), ["z", "y", "x"])
    }

    func testSnoozePresetsAndWaking() {
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = TimeZone(identifier: "Asia/Seoul")!
        let now = cal.date(from: DateComponents(year: 2026, month: 12, day: 31, hour: 23, minute: 30))!
        XCTAssertEqual(SnoozePreset.tomorrow.until(from: now, calendar: cal), cal.date(from: DateComponents(year: 2027, month: 1, day: 1, hour: 9)))
        XCTAssertEqual(SnoozePreset.hour.until(from: now), now.addingTimeInterval(3600))
        XCTAssertNil(SnoozePreset.forever.until(from: now))

        var past = Inaba_V1_Snooze()
        (past.kind, past.targetID, past.until) = (.thread, "a", .init(date: .now.addingTimeInterval(-60)))
        var ever = Inaba_V1_Snooze()
        (ever.kind, ever.targetID) = (.project, "p")
        let s = Snoozes([past, ever])
        XCTAssertNil(s.thread("a"))
        XCTAssertEqual(s.project("p"), Muted(until: nil))
    }

    func testBranchNames() {
        for ok in ["main", "feat/x", "a.b", "fix-1"] { XCTAssertTrue(validBranchName(ok), ok) }
        for bad in ["", "@", "a b", "a..b", "-x", "x/", "x.lock", "a~1", "a:b", "x//y", "a/.b", "a@{b", "a\\b"] {
            XCTAssertFalse(validBranchName(bad), bad)
        }
    }

    func testRoutes() {
        let t = WorkspaceRoute(URL(string: "https://s.example/ui/hosts/h1/threads/t1")!)
        XCTAssertEqual(t?.host, "h1")
        XCTAssertEqual(t?.thread, "t1")
        let list = WorkspaceRoute(URL(string: "https://s.example/ui/hosts/h1/projects/p1/threads")!)
        XCTAssertEqual(list?.project, "p1")
        XCTAssertEqual(list?.projectThreads, true)
        XCTAssertEqual(WorkspaceRoute(URL(string: "https://s.example/ui/hosts/h1/projects/p1")!)?.projectThreads, false)
        XCTAssertNil(WorkspaceRoute(URL(string: "https://s.example/ui/admin")!))
        XCTAssertEqual(WorkspaceRoute(URL(string: "me.alex4386.inaba://hosts/h2/threads/t2")!)?.thread, "t2")
        XCTAssertNil(WorkspaceRoute(URL(string: "me.alex4386.inaba://auth-callback?code=x")!))
    }

    func testAPickedThreadLoadsUntilAReadSinceSaysItIsGone() {
        let t = thread("t1", at: 1)
        XCTAssertEqual(pickThread("", in: [t], hostKnown: true, readSince: true), .unpicked)
        // A notification's thread before the host, or its threads, are read: a wait, not "No Thread".
        XCTAssertEqual(pickThread("t1", in: nil, hostKnown: false, readSince: false), .loading)
        XCTAssertEqual(pickThread("t1", in: [t], hostKnown: false, readSince: true), .loading)
        XCTAssertEqual(pickThread("t1", in: nil, hostKnown: true, readSince: true), .loading)
        XCTAssertEqual(pickThread("t1", in: [t], hostKnown: true, readSince: false), .thread(t))
        // Missing from a list read before it was asked for, as a thread just started: still a wait.
        XCTAssertEqual(pickThread("t2", in: [t], hostKnown: true, readSince: false), .loading)
        XCTAssertEqual(pickThread("t2", in: [t], hostKnown: true, readSince: true), .gone)
        XCTAssertEqual(pickThread("t2", in: [], hostKnown: true, readSince: true), .gone)
    }
}
