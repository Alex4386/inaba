import Foundation
#if canImport(WatchConnectivity)
import WatchConnectivity
#endif

/// Hands the sign-in to Inaba Yoke on the paired Apple Watch, which then calls the server on its own: the server and
/// the token, or nothing once signed out. The latest is what the watch gets, whenever its app next runs.
@MainActor
final class WatchLink: NSObject {
    static let shared = WatchLink()
    private var pending: [String: Any]?

    /// What the watch is to be signed in with; nil signs it out.
    func send(server: String?, token: String?) {
        var context: [String: Any] = [:]
        if let server, let token { context = ["server": server, "token": token] }
        pending = context
        #if canImport(WatchConnectivity) && !targetEnvironment(macCatalyst)
        guard WCSession.isSupported() else { return }
        let session = WCSession.default
        if session.delegate == nil { session.delegate = self }
        if session.activationState == .activated { flush() } else { session.activate() }
        #endif
    }

    private func flush() {
        #if canImport(WatchConnectivity) && !targetEnvironment(macCatalyst)
        guard let pending, WCSession.default.isPaired, WCSession.default.isWatchAppInstalled else { return }
        try? WCSession.default.updateApplicationContext(pending)
        #endif
    }
}

#if canImport(WatchConnectivity) && !targetEnvironment(macCatalyst)
extension WatchLink: WCSessionDelegate {
    nonisolated func session(_ session: WCSession, activationDidCompleteWith state: WCSessionActivationState, error: Error?) {
        Task { @MainActor in flush() }
    }
    // A watch app installed, or a watch paired, after the sign-in gets it too.
    nonisolated func sessionWatchStateDidChange(_ session: WCSession) {
        Task { @MainActor in flush() }
    }
    nonisolated func sessionDidBecomeInactive(_ session: WCSession) {}
    // Switching to another watch: the new one is talked to from here on.
    nonisolated func sessionDidDeactivate(_ session: WCSession) { session.activate() }
}
#endif
