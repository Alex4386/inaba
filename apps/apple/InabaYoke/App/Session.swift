import Foundation
import OSLog
import InabaAPI
import UIKit

/// Who is signed in, to which server: the server's address (and the id of the token yoke made) in the
/// defaults, the API token in the Keychain, kept on this device only. Signing out revokes the token
/// yoke made; one pasted from the web UI is the web UI's to revoke.
@MainActor @Observable
final class Session {
    private(set) var inaba: Inaba?
    private(set) var user: Inaba_V1_User?
    /// Why yoke signed out by itself, and when, for the sign-in to say, kept until the next sign-in; nil when the person signed out.
    private(set) var signedOutReason: String?

    /// The last server signed in to, offered again at sign-in.
    var lastServer: String {
        get { UserDefaults.standard.string(forKey: "server") ?? "" }
        set { UserDefaults.standard.set(newValue, forKey: "server") }
    }

    /// The id of the token yoke made, to revoke when signing out.
    private var tokenID: String? {
        get { UserDefaults.standard.string(forKey: "tokenID") }
        set { UserDefaults.standard.set(newValue, forKey: "tokenID") }
    }

    /// Waiting for the first unlock since a restart to read the sign-in.
    private var unlocked: [NSObjectProtocol] = []
    /// Started before the first unlock since a restart: this process may read its defaults empty for its whole life,
    /// as iOS kept what it read before the unlock.
    private var startedLocked = false

    init() {
        guard UIApplication.shared.isProtectedDataAvailable else {
            startedLocked = true
            // Started before the first unlock since a restart (woken by a push, or prewarmed): the defaults and the
            // Keychain cannot be read yet, and read as empty they would look like a first launch, which clears the
            // sign-in. A process suspended at the unlock never hears of it, so becoming active reads it too.
            unlocked = [UIApplication.protectedDataDidBecomeAvailableNotification, UIApplication.didBecomeActiveNotification].map { name in
                NotificationCenter.default.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in
                    MainActor.assumeIsolated {
                        guard let self, !self.unlocked.isEmpty, UIApplication.shared.isProtectedDataAvailable else { return }
                        self.restore()
                    }
                }
            }
            return
        }
        restore()
    }

    /// Reads the sign-in kept on this device.
    private func restore() {
        unlocked.forEach(NotificationCenter.default.removeObserver)
        unlocked = []
        signedOutReason = UserDefaults.standard.string(forKey: "signedOutReason")
        // The Keychain outlives the app; a token from before it was deleted is not signed in again. A first launch is
        // told by the defaults and a file in the container together, both gone with the app, and never by a process
        // started before the unlock, whose defaults can read empty: that cleared a good sign-in after a restart.
        let marker = URL.applicationSupportDirectory.appending(path: "launched")
        let launched = UserDefaults.standard.bool(forKey: "launched") || FileManager.default.fileExists(atPath: marker.path)
        Logger(subsystem: "me.alex4386.inaba.yoke", category: "session").notice(
            "restore: launched \(launched, privacy: .public), started locked \(self.startedLocked, privacy: .public), server kept \(!self.lastServer.isEmpty, privacy: .public)")
        if !launched && !startedLocked {
            if Keychain.removeAll() { said(String(localized: "Inaba Yoke was installed again, or its settings were lost, so its sign-in was cleared.")) }
        }
        UserDefaults.standard.set(true, forKey: "launched")
        if !FileManager.default.fileExists(atPath: marker.path) {
            try? FileManager.default.createDirectory(at: marker.deletingLastPathComponent(), withIntermediateDirectories: true)
            FileManager.default.createFile(atPath: marker.path, contents: nil)
        }
        // A server read empty for the same reason is the one the Keychain keeps a token for.
        if lastServer.isEmpty, let kept = Keychain.servers().first { lastServer = kept }
        if let url = URL(string: lastServer), let token = Keychain.token(for: lastServer) {
            // Shown signed in at once; who it is comes when the server answers.
            inaba = watched(Inaba(server: url, token: token, tokenID: tokenID))
            Task { await refreshUser() }
        }
        // Nothing read by a process started before the unlock is not a sign-out to hand the watch.
        if inaba != nil || !startedLocked { WatchLink.shared.send(server: inaba?.server.absoluteString, token: inaba?.token) }
    }

    /// Keeps why yoke signed out by itself, with when, for the sign-in to say however long after; nil forgets it.
    private func said(_ reason: String?) {
        signedOutReason = reason.map { "\($0) \(Date.now.formatted(date: .abbreviated, time: .shortened))" }
        UserDefaults.standard.set(signedOutReason, forKey: "signedOutReason")
    }

    /// Signs in on the server's own page: `browse` shows it (ASWebAuthenticationSession) and answers its last address.
    func signIn(server: String, browse: (URL, String) async throws -> URL) async throws {
        let url = try Self.serverURL(server)
        let signIn = AppSignIn(server: url)
        let callback = try await browse(signIn.url, AppSignIn.callbackScheme)
        let (inaba, user) = try await signIn.finish(callback, device: Self.device)
        try await keep(inaba, user, server: url.absoluteString)
    }

    /// What the server's sign-in offers; nil when it cannot be reached yet.
    func config(server: String) async -> Inaba_V1_GetConfigResponse? {
        guard let url = try? Self.serverURL(server) else { return nil }
        return try? await Inaba.config(server: url)
    }

    /// Why yoke cannot sign in to the server yet, before its sign-in page opens; nil when it can.
    func whyNot(server: String) async throws -> String? {
        let url = try Self.serverURL(server)
        guard let config = await config(server: server) else { return String(localized: "Can't reach that server.") }
        guard await Inaba.signsInApps(server: url) else { return String(localized: "This server is too old for Inaba Yoke. Update it first.") }
        if config.needsOnboarding { return String(localized: "This server has no account yet. Open the setup link in its log to create the first one.") }
        return nil
    }

    /// The name this device's sign-in is listed by under Signed-In Apps. iOS gives apps the model, not the
    /// name the person gave the device, so the day it was made tells two iPhones apart.
    static var device: String {
        // On a Mac, UIDevice says iPad: yoke runs there as the iPad app does.
        let model = ProcessInfo.processInfo.isMacCatalystApp ? "Mac" : UIDevice.current.model
        return String(localized: "Inaba Yoke on \(model), \(Date.now.formatted(date: .abbreviated, time: .omitted))")
    }

    /// Signs out here at once, and revokes the token yoke made on the server, as far as it is reached.
    func signOut() {
        said(nil)
        forget(revoking: true)
    }

    /// Signs out here, however it happens: notifications stop with the sign-in.
    private func forget(revoking: Bool = false) {
        let signedIn = inaba
        // The server forgets this device's notifications first, while the token still works (if it does).
        Task {
            await Pusher.shared.forget()
            if revoking { await signedIn?.revoke() }
        }
        Keychain.setToken(nil, for: lastServer)
        tokenID = nil
        (inaba, user) = (nil, nil)
        WatchLink.shared.send(server: nil, token: nil)
    }

    /// Keeps the sign-in, or undoes it: one the Keychain would not keep would be gone at the next launch.
    private func keep(_ inaba: Inaba, _ user: Inaba_V1_User, server: String) async throws {
        guard let token = inaba.token else { return }
        guard Keychain.setToken(token, for: server) else {
            await inaba.revoke()
            throw SignInError.notKept
        }
        (lastServer, tokenID) = (server, inaba.tokenID)
        (self.inaba, self.user) = (watched(inaba), user)
        said(nil)
        WatchLink.shared.send(server: server, token: token)
    }

    /// The sign-in, with any call the server refuses asking it who the token is: one stray refusal
    /// does not sign out a token that still works.
    private func watched(_ inaba: Inaba) -> Inaba {
        inaba.onUnauthenticated { [weak self] in Task { @MainActor in await self?.refreshUser() } }
    }

    /// Asking who the token is, so a burst of refusals asks once.
    private var checking = false

    /// Who the token is; one the server no longer knows (revoked, or expired) signs out.
    func refreshUser() async {
        guard let inaba, !checking else { return }
        checking = true
        defer { checking = false }
        let res = await inaba.auth.whoAmI(request: Inaba_V1_WhoAmIRequest())
        // Signed in again, or out, in the meantime: this answer is about a token no longer used.
        guard self.inaba?.token == inaba.token else { return }
        switch res.result {
        case .success(let u): if u != user { user = u }
        case .failure(let e) where e.code == .unauthenticated:
            // As Account shows the server: its port too, which tells two servers on one machine apart.
            let server = [inaba.server.host(), inaba.server.port.map(String.init)].compactMap { $0 }.joined(separator: ":")
            said(String(localized: "Your sign-in to \(server) ended. Sign in again."))
            forget()
        case .failure: break
        }
    }

    /// The address as typed or pasted (Inaba.serverURL), or why it is not one.
    static func serverURL(_ typed: String) throws -> URL {
        guard let url = Inaba.serverURL(typed) else { throw SignInError.badAddress }
        return url
    }
}

enum SignInError: LocalizedError {
    case badAddress, notKept
    var errorDescription: String? {
        switch self {
        case .badAddress: String(localized: "That is not a server address. It is the one inaba opens at in the browser.")
        case .notKept: String(localized: "The sign-in could not be saved on this device. Try again.")
        }
    }
}
