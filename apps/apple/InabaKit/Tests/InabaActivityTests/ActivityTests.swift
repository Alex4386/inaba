import CryptoKit
import Foundation
@testable import InabaActivity
import XCTest

final class ActivityTests: XCTestCase {
    // Sealed by the server's Go (internal/pushseal.Seal) to the key InabaPushTests uses.
    let priv = "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA"
    let sealed = "AedxJH1C5ytzxfrOgwO7Ivc8VBRxcbbp1zKk9aew7q9PfTUt9LqAcJ86aGOoXfI73gNZWNUvuiS-KD58g7GIIGTIoQhLWamgDof9VzPgL2ggEWf_4UlS4tQYquQJ7rA4"

    func testTheWidgetOpensTheTurnTheServerSealed() throws {
        let key = try Curve25519.KeyAgreement.PrivateKey(rawRepresentation: XCTUnwrap(Data(base64URL: priv)))
        XCTAssertEqual(try Sealed.open(TurnState.self, base64URL: sealed, with: key), TurnState(phase: .waiting, at: 1_765_000_000))
        // Another key, or a changed byte, opens nothing.
        XCTAssertThrowsError(try Sealed.open(TurnState.self, base64URL: sealed, with: Curve25519.KeyAgreement.PrivateKey()))
        var bad = try XCTUnwrap(Data(base64URL: sealed))
        bad[bad.count - 1] ^= 1
        XCTAssertThrowsError(try Sealed.open(TurnState.self, bad, with: key))
        XCTAssertThrowsError(try Sealed.open(TurnState.self, Data([1, 2, 3]), with: key))
        XCTAssertThrowsError(try Sealed.open(TurnState.self, Data(), with: key))
    }

    // Sealed by the server's Go to the same seed as a P-256 key (internal/pushseal TestTheAppOpensWhatGoSealsToAP256Key):
    // version 2, what is sealed to the Secure Enclave's key, which the widget and the extension open in Swift.
    let sealedToP256 = "AgQuFSfX9Dz4eE7vVxecY2owLKJTgOrX4ZbSIEbyh-vXzqpNaNSmmyGp8JI0zWp_xeHGzN2EBGBcpCq6ofOlhKspjnBnnn2jOQ5Kw7eMKuT4zPvz_Vd2lWiJ5UqI0_CWgtzL1w-On4BKspCeMmwUKIpT1LK8cPCyLEHzYHYC9W1e"

    func testTheWidgetOpensWhatTheServerSealedToTheSecureEnclavesKey() throws {
        let seed = try XCTUnwrap(Data(base64URL: priv))
        let p256 = try P256.KeyAgreement.PrivateKey(rawRepresentation: seed)
        let x25519 = try Curve25519.KeyAgreement.PrivateKey(rawRepresentation: seed)
        let want = TurnState(phase: .waiting, at: 1_765_000_000)
        XCTAssertEqual(try Sealed.open(TurnState.self, base64URL: sealedToP256, with: PushKeys(p256: p256)), want)
        // Each version opens with its own key, whichever the device holds besides.
        XCTAssertEqual(try Sealed.open(TurnState.self, base64URL: sealed, with: PushKeys(x25519: x25519, p256: p256)), want)
        XCTAssertThrowsError(try Sealed.open(TurnState.self, base64URL: sealedToP256, with: PushKeys(x25519: x25519)))
        XCTAssertThrowsError(try Sealed.open(TurnState.self, base64URL: sealed, with: PushKeys(p256: p256)))
        XCTAssertThrowsError(try Sealed.open(TurnState.self, base64URL: sealedToP256, with: PushKeys(p256: P256.KeyAgreement.PrivateKey())))
        var bad = try XCTUnwrap(Data(base64URL: sealedToP256))
        bad[bad.count - 1] ^= 1
        XCTAssertThrowsError(try Sealed.open(TurnState.self, bad, with: PushKeys(p256: p256)))
        XCTAssertTrue(PushKey.works(p256))
    }

    // A state with no counts, an older server's, still decodes; one with them says how far its agents are.
    func testTheTurnCarriesItsBackgroundAgents() throws {
        let old = try JSONDecoder().decode(TurnState.self, from: Data(#"{"phase":"working","at":1765000000}"#.utf8))
        XCTAssertEqual(old, TurnState(phase: .working, at: 1_765_000_000))
        XCTAssertNil(old.agents)
        let new = try JSONDecoder().decode(TurnState.self, from: Data(#"{"phase":"waiting","at":1765000000,"agentsRunning":1,"agentsTotal":4}"#.utf8))
        XCTAssertEqual(new, TurnState(phase: .waiting, at: 1_765_000_000, agentsRunning: 1, agentsTotal: 4))
        XCTAssertEqual(new.agents?.finished, 3)
        XCTAssertEqual(new.agents?.total, 4)
        // None running is none at all, and counts that do not add up are not shown.
        XCTAssertEqual(TurnState(phase: .working, at: 1, agentsRunning: 0, agentsTotal: 4), TurnState(phase: .working, at: 1))
        XCTAssertNil(TurnState(phase: .working, at: 1, agentsRunning: 5, agentsTotal: 4).agents)
    }

    // What the agent is doing comes with the state, and an older server's state, with none, has none.
    func testTheTurnSaysWhatTheAgentIsDoing() throws {
        let doing = try JSONDecoder().decode(TurnState.self, from: Data(#"{"phase":"working","at":1765000000,"activity":"Bash: go test"}"#.utf8))
        XCTAssertEqual(doing, TurnState(phase: .working, at: 1_765_000_000, activity: "Bash: go test"))
        XCTAssertNil(TurnState(phase: .working, at: 1, activity: "").activity)
        // The app's own, from the thread, goes on one line and short, as the server's does.
        XCTAssertEqual(TurnState(phase: .working, at: 1, activity: "Bash: cat <<EOF\n  a\nEOF").activity, "Bash: cat <<EOF a EOF")
        XCTAssertEqual(TurnState(phase: .working, at: 1, activity: String(repeating: "가", count: 5000)).activity?.count, 100)
        #if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
        // As the app sets it on the device, in plain, it comes back the same.
        XCTAssertEqual(ThreadActivity.ContentState(doing).turn { nil }, doing)
        #endif
    }

    // The thread's title and the host's name come with the state, so a rename while the turn goes on shows; an older
    // server's state has neither, and the widget shows the activity's own. What else the server sends is passed over.
    func testTheTurnCarriesTheThreadsTitle() throws {
        let renamed = try JSONDecoder().decode(TurnState.self, from: Data(#"{"phase":"working","at":1765000000,"title":"inaba 작업용 종합 스레드","hostName":"box","sent":1765000000123}"#.utf8))
        XCTAssertEqual(renamed, TurnState(phase: .working, at: 1_765_000_000, title: "inaba 작업용 종합 스레드", hostName: "box"))
        let old = try JSONDecoder().decode(TurnState.self, from: Data(#"{"phase":"working","at":1765000000}"#.utf8))
        XCTAssertNil(old.title)
        XCTAssertNil(old.hostName)
        XCTAssertEqual(TurnState(phase: .working, at: 1, title: " a\n  b ").title, "a b")
        #if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
        XCTAssertEqual(ThreadActivity.ContentState(renamed).turn { nil }, renamed)
        #endif
    }

    // What the host will do by itself comes with the state, and a turn over with one planned does not end its
    // activity.
    func testTheTurnSaysWhatIsPlanned() throws {
        let planned = try JSONDecoder().decode(TurnState.self, from: Data(#"{"phase":"done","at":1765000000,"activity":"Run the tests","planned":"continue","until":1765000600,"sent":1}"#.utf8))
        XCTAssertEqual(planned, TurnState(phase: .done, at: 1_765_000_000, activity: "Run the tests", planned: .continue, until: 1_765_000_600))
        XCTAssertFalse(planned.ended)
        XCTAssertTrue(try JSONDecoder().decode(TurnState.self, from: Data(#"{"phase":"failed","at":1}"#.utf8)).ended)
        #if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
        XCTAssertEqual(ThreadActivity.ContentState(planned).turn { nil }, planned)
        #endif
    }

    // The watch's notification extension opens what the server sealed with CryptoKit, as the widget does: the
    // vector InabaPushTests opens with libinaba (internal/pushseal's TestTheAppOpensWhatGoSeals keeps it).
    func testTheWatchOpensTheNotificationTheServerSealed() throws {
        let key = try Curve25519.KeyAgreement.PrivateKey(rawRepresentation: XCTUnwrap(Data(base64URL: priv)))
        let message = "AVwhLLPDjGdwCZHjOJCIJLiz2d71hkKIVc7YrQT6CWJX7iDbn9UD583CgK6q8kvl3FaC2gdI1Gz-W5cCP6MIsCmEwaYIj24ErRpZzFDZOGfU_xByGkcMCuP_JZOY5_j9WdsRUJEKaWoVOhe5pVsTdDjuuEEyVaj-ydOsDg5GwAHqvGwmLlOBluC-X7BahF8jOIrOzTrxP8EdszKtI54wSA"
        XCTAssertEqual(try Sealed.open(PushMessage.self, base64URL: message, with: key),
                       PushMessage(title: "Needs you", body: "Allow rm -rf?", url: "/ui/hosts/h1/threads/t1", tag: "t1", high: true))
        XCTAssertThrowsError(try Sealed.open(PushMessage.self, base64URL: message, with: Curve25519.KeyAgreement.PrivateKey()))
    }

    // The server's wake after a restart (internal/push.Message's restarted): no withdrawal in it, which an older app
    // skips, and no notification to show.
    func testTheRestartWakeIsNoWithdrawal() throws {
        let m = try JSONDecoder().decode(PushMessage.self, from: Data(#"{"title":"","body":"","url":"","tag":"","restarted":true}"#.utf8))
        XCTAssertEqual(m.restarted, true)
        XCTAssertNil(m.withdraw)
    }

    func testTheRelayIsAskedWithTheTokenInHex() throws {
        let body = PushRelay.request(token: Data([0xA1, 0xB2, 0x0C]), sandbox: true, serverKey: "k")
        let got = try XCTUnwrap(JSONSerialization.jsonObject(with: body) as? [String: Any])
        XCTAssertEqual(got["platform"] as? String, "apns")
        XCTAssertEqual(got["token"] as? String, "a1b20c")
        XCTAssertEqual(got["sandbox"] as? Bool, true)
        XCTAssertEqual(got["server_key"] as? String, "k")
        XCTAssertNil(got["app"], "the iOS app's registration stays as it was")
    }

    func testTheWatchRegistersForItsOwnApp() throws {
        let body = PushRelay.request(token: Data([1]), sandbox: false, serverKey: "k", app: "watch")
        let got = try XCTUnwrap(JSONSerialization.jsonObject(with: body) as? [String: Any])
        XCTAssertEqual(got["app"] as? String, "watch")
    }

    func testAPlanOfAKindNotKnownReadsAsNone() throws {
        let json = #"{"phase":"done","at":1,"planned":"later","until":2}"#
        let state = try JSONDecoder().decode(TurnState.self, from: Data(json.utf8))
        XCTAssertNil(state.planned)
        XCTAssertTrue(state.ended)
    }
}
