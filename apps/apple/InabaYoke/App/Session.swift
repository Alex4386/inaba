import Foundation
import InabaAPI
import UIKit

/// Who is signed in, to which server: the server's address (and the id of the token yoke made) in the
/// defaults, the API token in the Keychain, kept on this device only. Signing out revokes the token
/// yoke made; one pasted from the web UI is the web UI's to revoke.
@MainActor @Observable
final class Session {
    private(set) var inaba: Inaba?
    private(set) var user: Inaba_V1_User?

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

    init() {
        // The Keychain outlives the app; a token from before it was deleted is not signed in again.
        if !UserDefaults.standard.bool(forKey: "launched") {
            Keychain.removeAll()
            UserDefaults.standard.set(true, forKey: "launched")
        }
        if let url = URL(string: lastServer), let token = Keychain.token(for: lastServer) {
            // Shown signed in at once; who it is comes when the server answers.
            inaba = Inaba(server: url, token: token, tokenID: tokenID)
            Task { await refreshUser() }
        }
    }

    func signIn(server: String, username: String, password: String, totp: String) async throws {
        let url = try Self.serverURL(server)
        let (inaba, user) = try await Inaba.signIn(server: url, username: username, password: password, totp: totp, device: Self.device)
        try await keep(inaba, user, server: url.absoluteString)
    }

    func signIn(server: String, token: String) async throws {
        let url = try Self.serverURL(server)
        let (inaba, user) = try await Inaba.signIn(server: url, token: token.trimmingCharacters(in: .whitespacesAndNewlines))
        try await keep(inaba, user, server: url.absoluteString)
    }

    /// Single sign-on: `browse` shows the sign-in page (ASWebAuthenticationSession) and answers its last address.
    func signIn(server: String, browse: (URL, String) async throws -> URL) async throws {
        let url = try Self.serverURL(server)
        let sso = SingleSignOn(server: url)
        let callback = try await browse(sso.url, SingleSignOn.callbackScheme)
        let (inaba, user) = try await sso.finish(callback, device: Self.device)
        try await keep(inaba, user, server: url.absoluteString)
    }

    /// What the server's sign-in offers; nil when it cannot be reached yet.
    func config(server: String) async -> Inaba_V1_GetConfigResponse? {
        guard let url = try? Self.serverURL(server) else { return nil }
        return try? await Inaba.config(server: url)
    }

    /// The name this device's API token is listed by in the web UI. iOS gives apps the model, not the
    /// name the person gave the device, so the day it was made tells two iPhones apart.
    static var device: String {
        // On a Mac, UIDevice says iPad: yoke runs there as the iPad app does.
        let model = ProcessInfo.processInfo.isMacCatalystApp ? "Mac" : UIDevice.current.model
        return String(localized: "yoke on \(model), \(Date.now.formatted(date: .abbreviated, time: .omitted))")
    }

    /// Signs out here at once, and revokes the token yoke made on the server, as far as it is reached.
    func signOut() {
        // The server forgets this device's notifications first, while the token still works.
        if let inaba {
            Task {
                await Pusher.shared.forget()
                await inaba.revoke()
            }
        }
        forget()
    }

    private func forget() {
        Keychain.setToken(nil, for: lastServer)
        tokenID = nil
        (inaba, user) = (nil, nil)
    }

    /// Keeps the sign-in, or undoes it: one the Keychain would not keep would be gone at the next launch.
    private func keep(_ inaba: Inaba, _ user: Inaba_V1_User, server: String) async throws {
        guard let token = inaba.token else { return }
        guard Keychain.setToken(token, for: server) else {
            await inaba.revoke()
            throw SignInError.notKept
        }
        (lastServer, tokenID) = (server, inaba.tokenID)
        (self.inaba, self.user) = (inaba, user)
    }

    /// Who the token is; one the server no longer knows (revoked, or expired) signs out.
    func refreshUser() async {
        guard let inaba else { return }
        let res = await inaba.auth.whoAmI(request: Inaba_V1_WhoAmIRequest())
        // Signed in again, or out, in the meantime: this answer is about a token no longer used.
        guard self.inaba?.token == inaba.token else { return }
        switch res.result {
        case .success(let u): user = u
        case .failure(let e) where e.code == .unauthenticated: forget()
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
