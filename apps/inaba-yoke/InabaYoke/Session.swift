import Foundation
import InabaClient
import Security
import UIKit

/// Who is signed in, to which server: the server's address in the defaults, the API token in the
/// Keychain, kept on this device only. Signing out revokes nothing on the server; the token stays
/// listed under the user's API tokens in the web UI until revoked there.
@MainActor @Observable
final class Session {
    private(set) var inaba: Inaba?
    private(set) var user: Inaba_V1_User?

    /// The last server signed in to, offered again at sign-in.
    var lastServer: String {
        get { UserDefaults.standard.string(forKey: "server") ?? "" }
        set { UserDefaults.standard.set(newValue, forKey: "server") }
    }

    init() {
        if let url = URL(string: lastServer), let token = Keychain.token(for: lastServer) {
            // Shown signed in at once; who it is comes when the server answers.
            inaba = Inaba(server: url, token: token)
            Task { await refreshUser() }
        }
    }

    func signIn(server: String, username: String, password: String, totp: String) async throws {
        let url = try Self.serverURL(server)
        let (inaba, user) = try await Inaba.signIn(server: url, username: username, password: password, totp: totp, device: Self.device)
        keep(inaba, user, server: url.absoluteString)
    }

    func signIn(server: String, token: String) async throws {
        let url = try Self.serverURL(server)
        let (inaba, user) = try await Inaba.signIn(server: url, token: token.trimmingCharacters(in: .whitespacesAndNewlines))
        keep(inaba, user, server: url.absoluteString)
    }

    /// Single sign-on: `browse` shows the sign-in page (ASWebAuthenticationSession) and answers its last address.
    func signIn(server: String, browse: (URL, String) async throws -> URL) async throws {
        let url = try Self.serverURL(server)
        let sso = SingleSignOn(server: url)
        let callback = try await browse(sso.url, SingleSignOn.callbackScheme)
        let (inaba, user) = try await sso.finish(callback, device: Self.device)
        keep(inaba, user, server: url.absoluteString)
    }

    /// What the server's sign-in offers; nil when it cannot be reached yet.
    func config(server: String) async -> Inaba_V1_GetConfigResponse? {
        guard let url = try? Self.serverURL(server) else { return nil }
        return try? await Inaba.config(server: url)
    }

    /// The name this device's API token is listed by in the web UI.
    static var device: String { "yoke on \(UIDevice.current.name)" }

    func signOut() {
        Keychain.setToken(nil, for: lastServer)
        (inaba, user) = (nil, nil)
    }

    private func keep(_ inaba: Inaba, _ user: Inaba_V1_User, server: String) {
        guard let token = inaba.token else { return }
        Keychain.setToken(token, for: server)
        lastServer = server
        (self.inaba, self.user) = (inaba, user)
    }

    /// Who the token is; one the server no longer knows (revoked in the web UI) signs out.
    func refreshUser() async {
        guard let inaba else { return }
        let res = await inaba.auth.whoAmI(request: Inaba_V1_WhoAmIRequest())
        switch res.result {
        case .success(let u): user = u
        case .failure(let e) where e.code == .unauthenticated: signOut()
        case .failure: break
        }
    }

    /// The address as typed: https:// when no scheme is given, and no /ui or trailing slash.
    static func serverURL(_ typed: String) throws -> URL {
        var s = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        if !s.contains("://") { s = "https://" + s }
        while s.hasSuffix("/") { s.removeLast() }
        if s.hasSuffix("/ui") { s.removeLast(3) }
        guard let url = URL(string: s), url.scheme == "https" || url.scheme == "http", url.host() != nil else {
            throw SignInError.badAddress
        }
        return url
    }
}

enum SignInError: LocalizedError {
    case badAddress
    var errorDescription: String? { "That is not a server address. It is the one inaba opens at in the browser." }
}

/// The API token, per server, in the Keychain: this device only, readable once it has been unlocked.
enum Keychain {
    private static let service = "me.alex4386.inaba.yoke"

    static func token(for server: String) -> String? {
        var out: AnyObject?
        let q: [CFString: Any] = [kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecAttrAccount: server, kSecReturnData: true]
        guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let data = out as? Data else { return nil }
        return String(data: data, encoding: .utf8)
    }

    static func setToken(_ token: String?, for server: String) {
        let q: [CFString: Any] = [kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecAttrAccount: server]
        SecItemDelete(q as CFDictionary)
        guard let token else { return }
        var add = q
        add[kSecValueData] = Data(token.utf8)
        add[kSecAttrAccessible] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        SecItemAdd(add as CFDictionary, nil)
    }
}
