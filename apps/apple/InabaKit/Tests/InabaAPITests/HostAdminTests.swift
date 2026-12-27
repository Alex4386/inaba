import Foundation
@testable import InabaAPI
import XCTest

final class HostAdminTests: XCTestCase {
    func testPairsReadAsEnvFilesAndComeBackSorted() {
        let env = HostAdmin.pairs(" B=2 \n\nA = x=y\nFLAG\n", separator: "=")
        XCTAssertEqual(env, ["A": "x=y", "B": "2", "FLAG": ""])
        XCTAssertEqual(HostAdmin.lines(env, separator: "="), "A=x=y\nB=2\nFLAG=")
        XCTAssertEqual(HostAdmin.pairs("Authorization: Bearer a:b", separator: ":"), ["Authorization": "Bearer a:b"])
    }

    func testAnAgentIDFollowsTheHostsRule() {
        for ok in ["claude", "claude-2", "my_agent", "0", String(repeating: "a", count: 40)] {
            XCTAssertTrue(HostAdmin.validProviderID(ok), ok)
        }
        for bad in ["", "-claude", "Claude", "a b", String(repeating: "a", count: 41)] {
            XCTAssertFalse(HostAdmin.validProviderID(bad), bad)
        }
    }

    func testADeviceCodeNeedsItsEightLetters() {
        XCTAssertEqual(HostAdmin.deviceCode("bcdf ghjk"), "BCDF-GHJK")
        XCTAssertEqual(HostAdmin.deviceCode("BCDF-GHJ"), nil)
        XCTAssertEqual(HostAdmin.deviceCode(in: URL(string: "https://x/ui/device?code=BCDF-GHJK")!), "BCDF-GHJK")
        XCTAssertEqual(HostAdmin.deviceCode(in: URL(string: "https://x/ui/device")!), "")
        XCTAssertNil(HostAdmin.deviceCode(in: URL(string: "https://x/ui/invite/t")!))
    }

    func testAnInviteIsTakenFromItsLinkOrAlone() {
        XCTAssertEqual(HostAdmin.inviteToken("https://x/inaba/ui/invite/abc123"), "abc123")
        XCTAssertEqual(HostAdmin.inviteToken(" abc123 "), "abc123")
        XCTAssertNil(HostAdmin.inviteToken("https://x/ui/device?code=A"))
        XCTAssertNil(HostAdmin.inviteToken("not a token"))
        XCTAssertEqual(HostAdmin.inviteURL(server: URL(string: "https://x/inaba")!, token: "t").absoluteString, "https://x/inaba/ui/invite/t")
    }

    func testTheRegistryIconIsTheAgentTheCommandRuns() {
        var claude = Inaba_V1_AcpAgent()
        (claude.id, claude.command, claude.icon) = ("claude-acp", ["npx", "-y", "@agentclientprotocol/claude-agent-acp@1.2.0"], "c.svg")
        XCTAssertEqual(HostAdmin.agentIcon(id: "mine", command: ["npx", "@agentclientprotocol/claude-agent-acp"], icon: "", registry: [claude]), "c.svg")
        // The host suggests claude-3 once claude and claude-2 are taken; any of them is still Claude.
        claude.providerID = "claude-3"
        XCTAssertEqual(HostAdmin.agentIcon(id: "claude-2", command: ["x"], icon: "", registry: [claude]), "c.svg")
        XCTAssertEqual(HostAdmin.agentIcon(id: "claude", command: ["x"], icon: "", registry: [claude]), "c.svg")
        XCTAssertNil(HostAdmin.agentIcon(id: "claudette", command: ["x"], icon: "", registry: [claude]))
        XCTAssertEqual(HostAdmin.agentIcon(id: "x", command: [], icon: "data:own", registry: [claude]), "data:own")
        XCTAssertNil(HostAdmin.agentIcon(id: "x", command: ["y"], icon: "", registry: [claude]))
        // Agents started with the same word are told apart by the program.
        let agy = Inaba_V1_AcpAgent.with { ($0.id, $0.command, $0.icon) = ("antigravity-acp", ["agy", "acp"], "a.svg") }
        let opencode = Inaba_V1_AcpAgent.with { ($0.id, $0.command, $0.icon) = ("opencode", ["opencode", "acp"], "o.svg") }
        XCTAssertEqual(HostAdmin.agentIcon(id: "mine", command: ["opencode", "acp"], icon: "", registry: [agy, opencode]), "o.svg")
        XCTAssertNil(HostAdmin.agentIcon(id: "mine", command: ["other", "acp"], icon: "", registry: [agy, opencode]))
    }

    func testAGeneratedPasswordIsLongAndCopyable() {
        let p = HostAdmin.randomPassword()
        XCTAssertEqual(p.count, 20)
        XCTAssertFalse(p.contains("+") || p.contains("/"))
        XCTAssertNotEqual(p, HostAdmin.randomPassword())
    }
}
