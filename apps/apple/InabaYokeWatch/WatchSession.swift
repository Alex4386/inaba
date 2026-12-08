import Foundation
import InabaAPI
import WatchConnectivity

/// The sign-in the iPhone handed over (WatchLink there): its server and token, kept in this watch's Keychain, so the
/// app calls the server on its own, with or without the iPhone near. The iPhone signing out signs this out too.
@MainActor @Observable
final class WatchSession: NSObject {
    static let shared = WatchSession()
    private(set) var inaba: Inaba?
    /// A thread a notification was tapped for, for the list to open.
    var opened: WorkspaceRoute?

    private var server: String? {
        get { UserDefaults.standard.string(forKey: "server") }
        set { UserDefaults.standard.set(newValue, forKey: "server") }
    }

    private override init() {
        super.init()
        if let server, let url = URL(string: server), let token = Keychain.token(for: server) {
            inaba = watched(Inaba(server: url, token: token))
        }
        if WCSession.isSupported() {
            WCSession.default.delegate = self
            WCSession.default.activate()
        }
    }

    /// What the iPhone sent: a server and token signs in with them, nothing signs out.
    private func take(_ context: [String: Any]) {
        let (next, token) = (context["server"] as? String, context["token"] as? String)
        // The token the server refused here, which the iPhone's last context still carries at every launch.
        if let token, token == UserDefaults.standard.string(forKey: "refused") { return }
        if let old = server, old != next { Keychain.setToken(nil, for: old) }
        if let next, let token, let url = URL(string: next), Keychain.setToken(token, for: next) {
            server = next
            if inaba?.server != url || inaba?.token != token {
                signOutPush()
                inaba = watched(Inaba(server: url, token: token))
            }
        } else {
            signOutPush()
            server = nil
            inaba = nil
        }
    }

    /// The sign-in, with a refusal asking the server who the token is: one it no longer knows signs out here, until
    /// the iPhone hands over another.
    private func watched(_ inaba: Inaba) -> Inaba {
        inaba.onUnauthenticated { [weak self] in Task { @MainActor in await self?.check(inaba) } }
    }

    private func check(_ inaba: Inaba) async {
        let res = await inaba.auth.whoAmI(request: Inaba_V1_WhoAmIRequest())
        guard self.inaba?.token == inaba.token, case .failure(let e) = res.result, e.code == .unauthenticated else { return }
        if let server { Keychain.setToken(nil, for: server) }
        UserDefaults.standard.set(inaba.token, forKey: "refused")
        signOutPush()
        (server, self.inaba) = (nil, nil)
    }

    /// The watch's notifications stop with its sign-in (WatchPusher), the server told with the token while it works.
    private func signOutPush() {
        guard let inaba else { return }
        Task { await WatchPusher.shared.forget(inaba) }
    }
}

extension WatchSession: WCSessionDelegate {
    nonisolated func session(_ session: WCSession, activationDidCompleteWith state: WCSessionActivationState, error: Error?) {
        // What was sent while the app was not running; empty when nothing ever was, which signs nothing out.
        let context = session.receivedApplicationContext
        guard !context.isEmpty else { return }
        Task { @MainActor in take(context) }
    }

    nonisolated func session(_ session: WCSession, didReceiveApplicationContext context: [String: Any]) {
        Task { @MainActor in take(context) }
    }
}
