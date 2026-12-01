import Connect
import CryptoKit
import Foundation
import Security
import InabaProto

/// An inaba server, as one user: its own services, and any host's through the server's relay at
/// /hosts/{id}, as the web UI reaches them. Signed in by an API token sent as a Bearer token.
public struct Inaba: Sendable {
    public let server: URL
    /// The API token calls are signed in by; the caller keeps it (yoke: in the Keychain).
    public let token: String?
    /// The token's id when signing in made it, so signing out can revoke it; nil for one made in the web UI.
    public let tokenID: String?
    let http: HTTPClientInterface

    /// - parameter server: the address the web UI opens at, without /ui.
    /// - parameter token: an API token's secret; nil before signing in.
    public init(server: URL, token: String?, tokenID: String? = nil) {
        // Ephemeral: no cookie is kept on disk; the token is the only credential, and the caller keeps it.
        self.init(server: server, token: token, tokenID: tokenID, http: URLSessionHTTPClient(configuration: .ephemeral))
    }

    init(server: URL, token: String?, tokenID: String? = nil, http: HTTPClientInterface) {
        (self.server, self.token, self.tokenID, self.http) = (server, token, tokenID, http)
    }

    /// The server's address from what was typed or pasted: https:// when no scheme is given, and only
    /// what is before the web UI's /ui (a page's whole address works), without a query or fragment.
    /// nil when it is not an http(s) address.
    public static func serverURL(_ typed: String) -> URL? {
        var s = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        if !s.contains("://") { s = "https://" + s }
        guard var u = URLComponents(string: s), u.scheme == "https" || u.scheme == "http", u.host?.isEmpty == false else { return nil }
        (u.query, u.fragment) = (nil, nil)
        var path = u.path
        if let ui = path.range(of: "/ui/") { path = String(path[..<ui.lowerBound]) }
        if path.hasSuffix("/ui") { path.removeLast(3) }
        while path.hasSuffix("/") { path.removeLast() }
        u.path = path
        return u.url
    }

    /// Revokes the token signing in made, if it did; the caller forgets it either way.
    public func revoke() async {
        guard let tokenID else { return }
        var req = Inaba_V1_RevokeTokenRequest()
        req.id = tokenID
        _ = await auth.revokeToken(request: req)
    }

    /// The services at base: binary, as the web UI calls hosts, with the token on every call.
    func client(_ base: URL) -> ProtocolClient {
        var interceptors: [InterceptorFactory] = []
        if let token { interceptors.append(.init { _ in Bearer(token: token) }) }
        return ProtocolClient(httpClient: http, config: ProtocolClientConfig(
            host: base.absoluteString, networkProtocol: .connect, codec: ProtoCodec(), interceptors: interceptors))
    }

    // MARK: The server's services

    public var auth: Inaba_V1_AuthServiceClient { .init(client: client(server)) }
    public var hosts: Inaba_V1_HostServiceClient { .init(client: client(server)) }
    public var presence: Inaba_V1_PresenceServiceClient { .init(client: client(server)) }
    public var notifications: Inaba_V1_NotificationServiceClient { .init(client: client(server)) }
    public var admin: Inaba_V1_AdminServiceClient { .init(client: client(server)) }

    /// One host's services, through the server.
    public func host(_ id: String) -> InabaHost {
        InabaHost(id: id, client: client(hostURL(id)))
    }

    /// Where the server relays a host's services.
    func hostURL(_ id: String) -> URL { server.appending(path: "hosts").appending(path: id) }

    // MARK: Signing in

    /// Signs in with a name and password, and makes an API token named for this device, which is
    /// what is kept: it is listed, and revoked, with the user's other tokens in the web UI. The
    /// password's own session is ended once the token is made. totp is the authenticator's code, for an
    /// account with two-step sign-in, which is refused without it with `.failedPrecondition`.
    public static func signIn(server: URL, username: String, password: String, totp: String = "", device: String) async throws -> (Inaba, Inaba_V1_User) {
        // One session for the three calls, so the cookie Login sets carries the other two.
        let session = Inaba(server: server, token: nil)
        var login = Inaba_V1_LoginRequest()
        (login.username, login.password, login.totpCode) = (username, password, totp)
        _ = try await session.auth.login(request: login).value()
        var create = Inaba_V1_CreateTokenRequest()
        create.name = device
        let made: Inaba_V1_CreateTokenResponse
        do {
            made = try await session.auth.createToken(request: create).value()
        } catch {
            // The password's session ends whether the token was made or not.
            _ = await session.auth.logout(request: Inaba_V1_LogoutRequest())
            throw error
        }
        _ = await session.auth.logout(request: Inaba_V1_LogoutRequest())
        return try await signIn(server: server, token: made.secret, tokenID: made.token.id)
    }

    /// What a server's sign-in offers: single sign-on (and its name), before anyone is signed in.
    public static func config(server: URL) async throws -> Inaba_V1_GetConfigResponse {
        try await Inaba(server: server, token: nil).auth.getConfig(request: Inaba_V1_GetConfigRequest()).value()
    }

    /// Signs in with an API token made in the web UI: for a server that signs in by passkey.
    public static func signIn(server: URL, token: String) async throws -> (Inaba, Inaba_V1_User) {
        try await signIn(server: server, token: token, tokenID: nil)
    }

    static func signIn(server: URL, token: String, tokenID: String?) async throws -> (Inaba, Inaba_V1_User) {
        let inaba = Inaba(server: server, token: token, tokenID: tokenID)
        return (inaba, try await inaba.auth.whoAmI(request: Inaba_V1_WhoAmIRequest()).value())
    }
}

/// A single sign-on for an app, as RFC 8252 has one: open `url` in the system's sign-in browser
/// (ASWebAuthenticationSession), which comes back to `callbackScheme`; `finish` turns that into a
/// signed-in Inaba. The verifier never leaves the app, so a code caught on its way is worth nothing.
public struct SingleSignOn: Sendable {
    public static let callbackScheme = "me.alex4386.inaba"
    public let server: URL
    public let url: URL
    let verifier: String

    public init(server: URL) {
        var bytes = [UInt8](repeating: 0, count: 32)
        _ = SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes)
        let verifier = Data(bytes).base64URL
        var u = URLComponents(url: server.appending(path: "auth/oidc/login"), resolvingAgainstBaseURL: false)!
        u.queryItems = [URLQueryItem(name: "app", value: Data(SHA256.hash(data: Data(verifier.utf8))).base64URL)]
        (self.server, self.url, self.verifier) = (server, u.url!, verifier)
    }

    /// The browser's last address, me.alex4386.inaba://oidc-callback?code=… or ?error=…, as a signed-in Inaba.
    public func finish(_ callback: URL, device: String) async throws -> (Inaba, Inaba_V1_User) {
        let q = URLComponents(url: callback, resolvingAgainstBaseURL: false)?.queryItems ?? []
        guard let code = q.first(where: { $0.name == "code" })?.value else {
            throw SingleSignOnError(reason: q.first { $0.name == "error" }?.value ?? "")
        }
        var req = Inaba_V1_ExchangeAppCodeRequest()
        (req.code, req.verifier, req.name) = (code, verifier, device)
        let made = try await Inaba(server: server, token: nil).auth.exchangeAppCode(request: req).value()
        return try await Inaba.signIn(server: server, token: made.secret, tokenID: made.token.id)
    }
}

/// Why the server ended a single sign-on, as it tells the web UI (sso_error).
public struct SingleSignOnError: LocalizedError {
    public let reason: String
    public var errorDescription: String? {
        switch reason {
        case "refused": "This account may not sign in to this server."
        case "expired": "The sign-in took too long. Try again."
        case "provider": "The sign-in provider did not answer as expected. Try again."
        default: "The sign-in did not finish. Try again."
        }
    }
}

extension Data {
    /// Base64url without padding, as PKCE has it.
    var base64URL: String {
        base64EncodedString().replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
    }
}

/// One host's services, as its threads, projects and terminals are reached.
public struct InabaHost: Sendable {
    public let id: String
    let client: ProtocolClient

    public var threads: Inaba_V1_ThreadServiceClient { .init(client: client) }
    public var projects: Inaba_V1_ProjectServiceClient { .init(client: client) }
    public var git: Inaba_V1_GitServiceClient { .init(client: client) }
    public var files: Inaba_V1_FileServiceClient { .init(client: client) }
    public var terminals: Inaba_V1_TerminalServiceClient { .init(client: client) }
    public var modules: Inaba_V1_ModuleServiceClient { .init(client: client) }
    public var providers: Inaba_V1_ProviderConfigServiceClient { .init(client: client) }
    public var system: Inaba_V1_SystemServiceClient { .init(client: client) }
    public var desktop: Inaba_V1_DesktopServiceClient { .init(client: client) }
    public var browser: Inaba_V1_BrowserServiceClient { .init(client: client) }
    public var devices: Inaba_V1_DevicesServiceClient { .init(client: client) }
    public var shells: Inaba_V1_ShellServiceClient { .init(client: client) }
    public var hostTerminals: Inaba_V1_HostTerminalServiceClient { .init(client: client) }
    public var automation: Inaba_V1_AutomationServiceClient { .init(client: client) }
    public var mcp: Inaba_V1_McpServiceClient { .init(client: client) }
    public var usage: Inaba_V1_UsageServiceClient { .init(client: client) }
    public var alerts: Inaba_V1_AlertServiceClient { .init(client: client) }
    public var housekeeping: Inaba_V1_HousekeepingServiceClient { .init(client: client) }
}

/// The API token on every call, unary or streamed.
final class Bearer: UnaryInterceptor, StreamInterceptor, @unchecked Sendable {
    let token: String
    init(token: String) { self.token = token }

    func authorized<T>(_ r: HTTPRequest<T>) -> HTTPRequest<T> {
        var headers = r.headers
        headers["Authorization"] = ["Bearer \(token)"]
        return HTTPRequest(url: r.url, headers: headers, message: r.message, method: r.method, trailers: r.trailers, idempotencyLevel: r.idempotencyLevel)
    }

    @Sendable func handleUnaryRawRequest(_ request: HTTPRequest<Data?>, proceed: @escaping @Sendable (Result<HTTPRequest<Data?>, ConnectError>) -> Void) {
        proceed(.success(authorized(request)))
    }

    @Sendable func handleStreamStart(_ request: HTTPRequest<Void>, proceed: @escaping @Sendable (Result<HTTPRequest<Void>, ConnectError>) -> Void) {
        proceed(.success(authorized(request)))
    }
}

extension ResponseMessage {
    /// The answer, or the error the call ended with, to be thrown.
    public func value() throws -> Output { try result.get() }
}
