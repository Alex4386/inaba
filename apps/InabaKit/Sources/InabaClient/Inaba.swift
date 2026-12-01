import Connect
import Foundation
import InabaProto

/// An inaba server, as one user: its own services, and any host's through the server's relay at
/// /hosts/{id}, as the web UI reaches them. Signed in by an API token sent as a Bearer token.
public struct Inaba: Sendable {
    public let server: URL
    /// The API token calls are signed in by; the caller keeps it (yoke: in the Keychain).
    public let token: String?
    let http: HTTPClientInterface

    /// - parameter server: the address the web UI opens at, without /ui.
    /// - parameter token: an API token's secret; nil before signing in.
    public init(server: URL, token: String?) {
        // Ephemeral: no cookie is kept on disk; the token is the only credential, and the caller keeps it.
        self.init(server: server, token: token, http: URLSessionHTTPClient(configuration: .ephemeral))
    }

    init(server: URL, token: String?, http: HTTPClientInterface) {
        (self.server, self.token, self.http) = (server, token, http)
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
        let made = try await session.auth.createToken(request: create).value()
        _ = await session.auth.logout(request: Inaba_V1_LogoutRequest())
        return try await signIn(server: server, token: made.secret)
    }

    /// Signs in with an API token made in the web UI: for a server that signs in by passkey or single sign-on.
    public static func signIn(server: URL, token: String) async throws -> (Inaba, Inaba_V1_User) {
        let inaba = Inaba(server: server, token: token)
        return (inaba, try await inaba.auth.whoAmI(request: Inaba_V1_WhoAmIRequest()).value())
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
