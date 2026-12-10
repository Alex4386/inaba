import Connect
import CryptoKit
import Foundation
import Security
import InabaProto
#if canImport(LibinabaYoke)
import LibinabaYoke
import Network
#endif

/// An inaba server, as one user: its own services, and any host's through the server's relay at
/// /hosts/{id}, as the web UI reaches them. Signed in by an API token sent as a Bearer token.
public struct Inaba: Sendable {
    public let server: URL
    /// The API token calls are signed in by; the caller keeps it (yoke: in the Keychain).
    public let token: String?
    /// The token's id when signing in made it, so signing out can revoke it; nil for one made in the web UI.
    public let tokenID: String?
    /// Called when any call, unary or streamed, is answered `unauthenticated`: the token may be gone.
    public let onUnauthenticated: (@Sendable () -> Void)?
    let http: HTTPClientInterface

    /// - parameter server: the address the web UI opens at, without /ui.
    /// - parameter token: an API token's secret; nil before signing in.
    /// - parameter onUnauthenticated: told each time the server refuses the token, from any call.
    public init(server: URL, token: String?, tokenID: String? = nil, onUnauthenticated: (@Sendable () -> Void)? = nil) {
        self.init(server: server, token: token, tokenID: tokenID, onUnauthenticated: onUnauthenticated, http: URLSessionHTTPClient(configuration: Self.configuration))
    }

    init(server: URL, token: String?, tokenID: String? = nil, onUnauthenticated: (@Sendable () -> Void)? = nil, http: HTTPClientInterface) {
        (self.server, self.token, self.tokenID, self.onUnauthenticated, self.http) = (server, token, tokenID, onUnauthenticated, http)
    }

    /// The same sign-in, telling onUnauthenticated when the server refuses its token.
    public func onUnauthenticated(_ f: @escaping @Sendable () -> Void) -> Inaba {
        Inaba(server: server, token: token, tokenID: tokenID, onUnauthenticated: f, http: http)
    }

    /// The server's address from what was typed or pasted, as the CLI and the Mac app sign in with it
    /// (libinaba's inaba_server_url): a page's whole address works. nil when it is not an http(s) address.
    #if canImport(LibinabaYoke)
    public static func serverURL(_ typed: String) -> URL? {
        guard let s = try? libinaba(Data(typed.utf8), inaba_server_url) else { return nil }
        return URL(string: String(decoding: s, as: UTF8.self))
    }
    #endif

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
        if let token { interceptors.append(.init { [onUnauthenticated] _ in Bearer(token: token, onUnauthenticated: onUnauthenticated) }) }
        return ProtocolClient(httpClient: http, config: ProtocolClientConfig(
            host: base.absoluteString, networkProtocol: .connect, codec: ProtoCodec(), interceptors: interceptors))
    }

    // MARK: The server's services

    public var auth: Inaba_V1_AuthServiceClient { .init(client: client(server)) }
    public var hosts: Inaba_V1_HostServiceClient { .init(client: client(server)) }
    public var presence: Inaba_V1_PresenceServiceClient { .init(client: client(server)) }
    public var notifications: Inaba_V1_NotificationServiceClient { .init(client: client(server)) }
    public var admin: Inaba_V1_AdminServiceClient { .init(client: client(server)) }
    /// Where a host's agents may reach through inaba's agent tools; kept on the server.
    public var agentReach: Inaba_V1_AgentReachServiceClient { .init(client: client(server)) }

    /// One host's services: straight to the host when a direct connection to it is up, through the server otherwise.
    public func host(_ id: String) -> InabaHost {
        let root = peerBase() ?? server
        return InabaHost(id: id, client: client(root.appending(path: "hosts").appending(path: id)), root: root, token: token)
    }

    /// Where libinaba's proxy serves the hosts (internal/peerlink): it takes the direct connection when there is one
    /// and the relay otherwise, the call the same either way. nil where libinaba is not, as on Apple Watch.
    func peerBase() -> URL? {
        #if canImport(LibinabaYoke)
        _ = Self.networkWatch
        guard let base = try? libinaba(Data(server.absoluteString.utf8), inaba_peer_base) else { return nil }
        return URL(string: String(decoding: base, as: UTF8.self))
        #else
        return nil
        #endif
    }

    /// Whether calls to the host go straight to it now, rather than through the server.
    public func isDirect(_ host: String) -> Bool {
        #if canImport(LibinabaYoke)
        Array(host.utf8).withUnsafeBufferPointer { inaba_peer_direct($0.baseAddress, $0.count) } == 1
        #else
        false
        #endif
    }

    /// Drops the direct connections, so calls go through the server at once while they are made again, and has the
    /// proxy listen again: for coming back from the background, when iOS has taken its socket and a connection may be
    /// gone without having said so.
    public static func resetDirect() {
        #if canImport(LibinabaYoke)
        inaba_peer_reset()
        #endif
    }

    #if canImport(LibinabaYoke)
    /// Resets the direct connections when the network changes, as from Wi-Fi to cellular: they are bound to the old
    /// one's addresses, and would otherwise hang until WebRTC gives up on them.
    private static let networkWatch: NWPathMonitor = {
        let monitor = NWPathMonitor()
        // Only the monitor's queue, a serial one, touches it.
        nonisolated(unsafe) var last: String?
        monitor.pathUpdateHandler = { path in
            // The network calls go out on, as Android's default network: not its coming up, nor another appearing beside
            // it, as cellular's does while the radio wakes with yoke, which would cut the first calls for nothing.
            // A drop in between is a change though the same interface comes back, as Wi-Fi to another Wi-Fi or cellular
            // regained with a new address, as Android's new Network is; before any network was seen, it is only coming up.
            guard path.status == .satisfied, let now = path.availableInterfaces.first?.name else {
                if last != nil { last = "" }
                return
            }
            // The first is the network as it was when watching began.
            if let before = last, before != now { inaba_peer_reset() }
            last = now
        }
        monitor.start(queue: DispatchQueue(label: "inaba.network"))
        return monitor
    }()
    #endif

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

    /// Whether the server signs apps in on its own page (AppSignIn). Neither GetConfig nor its version says,
    /// so it is asked: a server from before ExchangeAppCode answers unimplemented, a newer one turns the empty code down.
    public static func signsInApps(server: URL) async -> Bool {
        await Inaba(server: server, token: nil).auth.exchangeAppCode(request: Inaba_V1_ExchangeAppCodeRequest()).code != .unimplemented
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

/// An app's sign-in, as RFC 8252 has a native app sign in: open `url`, the server's own sign-in page,
/// in the system's sign-in browser (ASWebAuthenticationSession), where the person signs in any way the
/// server offers; it comes back to `callbackScheme` with a code, and `finish` turns that into a signed-in
/// Inaba. The verifier never leaves the app, so a code caught on its way is worth nothing.
public struct AppSignIn: Sendable {
    public static let callbackScheme = "me.alex4386.inaba"
    public let server: URL
    public let url: URL
    let verifier: String

    public init(server: URL) {
        var bytes = [UInt8](repeating: 0, count: 32)
        _ = SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes)
        let verifier = Data(bytes).base64URL
        var u = URLComponents(url: server.appending(path: "ui/"), resolvingAgainstBaseURL: false)!
        u.queryItems = [URLQueryItem(name: "app", value: Data(SHA256.hash(data: Data(verifier.utf8))).base64URL)]
        (self.server, self.url, self.verifier) = (server, u.url!, verifier)
    }

    /// The browser's last address, me.alex4386.inaba://auth-callback?code=…, as a signed-in Inaba.
    public func finish(_ callback: URL, device: String) async throws -> (Inaba, Inaba_V1_User) {
        let q = URLComponents(url: callback, resolvingAgainstBaseURL: false)?.queryItems ?? []
        guard let code = q.first(where: { $0.name == "code" })?.value else { throw AppSignInError() }
        var req = Inaba_V1_ExchangeAppCodeRequest()
        (req.code, req.verifier, req.name) = (code, verifier, device)
        let made = try await Inaba(server: server, token: nil).auth.exchangeAppCode(request: req).value()
        return try await Inaba.signIn(server: server, token: made.secret, tokenID: made.token.id)
    }
}

/// The browser came back without a code.
public struct AppSignInError: Error {}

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
    /// The server, or libinaba's proxy for it, and the token calls are signed in by: for the host's own paths.
    let root: URL
    let token: String?

    /// A request to one of the host's own paths (/v1/..., with its query), as the web's HostLink.fetch: the relay
    /// serves the host's /v1/x at /v1/hosts/{id}/x, and libinaba's proxy takes it over the direct connection when
    /// there is one. A ws or wss address for a WebSocket.
    public func request(_ path: String, socket: Bool = false) -> URLRequest {
        let rest = path.hasPrefix("/v1/") ? String(path.dropFirst(4)) : String(path.drop { $0 == "/" })
        var base = root.absoluteString
        if base.hasSuffix("/") { base.removeLast() }
        if socket { base = base.replacingOccurrences(of: #"^http"#, with: "ws", options: .regularExpression) }
        var req = URLRequest(url: URL(string: "\(base)/v1/hosts/\(id)/\(rest)")!)
        if let token { req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        return req
    }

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
    public var instructions: Inaba_V1_InstructionServiceClient { .init(client: client) }
    public var usage: Inaba_V1_UsageServiceClient { .init(client: client) }
    public var alerts: Inaba_V1_AlertServiceClient { .init(client: client) }
    public var housekeeping: Inaba_V1_HousekeepingServiceClient { .init(client: client) }

    /// Whether the host is older than SubscribeLog, asked once its stream failed before any message: an older host
    /// refuses the stream with HTTP 505, which comes out as .unknown as a host away does, while it refuses the same
    /// name called unary as unimplemented. One that has it refuses that call otherwise (415).
    public func lacksSubscribeLog() async -> Bool {
        let res: ResponseMessage<Inaba_V1_SubscribeLogResponse> = await client.unary(
            path: "/inaba.v1.ThreadService/SubscribeLog", idempotencyLevel: .unknown, request: Inaba_V1_SubscribeLogRequest(), headers: [:])
        // The error's code, from the body: res.code goes by the HTTP status, and a 404 (no such host) is unimplemented there.
        return res.error?.code == .unimplemented
    }
}

/// The API token on every call, unary or streamed, and a word to onUnauthenticated when the server refuses it.
final class Bearer: UnaryInterceptor, StreamInterceptor, @unchecked Sendable {
    let token: String
    let onUnauthenticated: (@Sendable () -> Void)?
    init(token: String, onUnauthenticated: (@Sendable () -> Void)? = nil) { (self.token, self.onUnauthenticated) = (token, onUnauthenticated) }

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

    @Sendable func handleUnaryResponse<Message: ProtobufMessage>(_ response: ResponseMessage<Message>, proceed: @escaping @Sendable (ResponseMessage<Message>) -> Void) {
        if response.code == .unauthenticated { onUnauthenticated?() }
        proceed(response)
    }

    @Sendable func handleStreamResult<Message: ProtobufMessage>(_ result: StreamResult<Message>, proceed: @escaping @Sendable (StreamResult<Message>) -> Void) {
        if case .complete(.unauthenticated, _, _) = result { onUnauthenticated?() }
        proceed(result)
    }
}

extension ResponseMessage {
    /// The answer, or the error the call ended with, to be thrown.
    public func value() throws -> Output { try result.get() }
}
