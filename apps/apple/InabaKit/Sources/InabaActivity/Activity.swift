import CryptoKit
import Foundation
import Security
#if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
import ActivityKit
import AppIntents
#endif

/// Where a turn is, as a Live Activity shows it: the server's live-activity push, and what the app sees itself.
public struct TurnState: Codable, Equatable, Sendable {
    public enum Phase: String, Codable, Sendable { case working, waiting, needsYou, done, failed }
    public var phase: Phase
    /// When this phase began, in seconds since 1970, as the host says (Thread's phase_since): the elapsed timer counts
    /// from it. nil when the host does not say, and the timer shows -:--, never the device's own clock.
    public var at: Double?
    /// How many of the thread's background agents run, and its still-running workflows have in all (Thread's
    /// background_agents and background_agents_total); nil at none, and from a server that sends no counts.
    public var agentsRunning: Int?
    public var agentsTotal: Int?
    /// What the agent is doing while working, as its tool call in progress, or what it waits on while waiting; nil when
    /// it does not say, and from a server that sends none.
    public var activity: String?
    /// The thread's title, and the host's name, as they are now, so a rename while the turn goes on shows; nil from an
    /// older server, and the activity's own (ThreadActivity's) then.
    public var title: String?
    public var hostName: String?

    public init(phase: Phase, at: Double?, agentsRunning: Int = 0, agentsTotal: Int = 0, activity: String = "", title: String = "", hostName: String? = nil) {
        (self.phase, self.at, self.hostName) = (phase, at, hostName)
        (self.agentsRunning, self.agentsTotal) = agentsRunning > 0 ? (agentsRunning, agentsTotal) : (nil, nil)
        (self.activity, self.title) = (Self.short(activity), Self.short(title))
    }

    /// On one line and short, as the server pushes it: ActivityKit refuses a state past 4 KB, and a command can be longer.
    static func short(_ s: String) -> String? {
        let line = s.split(whereSeparator: \.isWhitespace).joined(separator: " ")
        return line.isEmpty ? nil : line.count > maxActivity ? String(line.prefix(maxActivity - 1)) + "…" : line
    }

    /// How many characters of what the agent is doing, or of the title, are kept.
    static let maxActivity = 100

    /// done and failed end the activity; the rest keep it.
    public var ended: Bool { phase == .done || phase == .failed }

    /// How far its background agents are, while some run: finished of all.
    public var agents: (finished: Int, total: Int)? {
        guard let running = agentsRunning, let total = agentsTotal, running > 0, running <= total else { return nil }
        return (total - running, total)
    }
}

/// Opens what the server sealed to this device (internal/pushseal), in CryptoKit alone: the Live Activity's widget
/// and the watch link no libinaba. A turn's state (TurnState) or a notification (PushMessage). The layout is pushseal's:
/// 0x01 | ephemeral public key (32) | nonce (12) | AES-256-GCM, keyed by
/// HKDF-SHA256(X25519(ephemeral, recipient), salt = ephemeral | recipient, info = "inaba push v1").
public enum Sealed {
    public enum Failure: Error { case notSealed }

    public static func open<T: Decodable>(_ type: T.Type, _ sealed: Data, with key: Curve25519.KeyAgreement.PrivateKey) throws -> T {
        let b = [UInt8](sealed)
        guard b.count >= 1 + 32 + 12 + 16, b[0] == 1 else { throw Failure.notSealed }
        let eph = Data(b[1..<33])
        let shared = try key.sharedSecretFromKeyAgreement(with: Curve25519.KeyAgreement.PublicKey(rawRepresentation: eph))
        let aes = shared.hkdfDerivedSymmetricKey(using: SHA256.self, salt: eph + key.publicKey.rawRepresentation,
                                                 sharedInfo: Data("inaba push v1".utf8), outputByteCount: 32)
        let box = try AES.GCM.SealedBox(nonce: AES.GCM.Nonce(data: b[33..<45]), ciphertext: b[45..<(b.count - 16)], tag: b[(b.count - 16)...])
        return try JSONDecoder().decode(type, from: AES.GCM.open(box, using: aes))
    }

    /// Opens the base64url (no padding) a push carries: a notification's "s", a live-activity push's content state.
    public static func open<T: Decodable>(_ type: T.Type, base64URL s: String, with key: Curve25519.KeyAgreement.PrivateKey) throws -> T {
        guard let data = Data(base64URL: s) else { throw Failure.notSealed }
        return try open(type, data, with: key)
    }
}

/// A notification as the server sealed it (internal/push.Message): opened by the notification extensions, which
/// show it, with no network and no InabaAPI.
public struct PushMessage: Codable, Equatable, Sendable {
    public var title: String
    public var body: String
    /// The web UI's page for it, such as …/hosts/{host}/threads/{thread}.
    public var url: String?
    /// Folds repeats: the notifications of one thread show as one stack.
    public var tag: String?
    public var high: Bool?
    /// When the server sent it, its Unix milliseconds: what a withdrawal's before is compared with.
    public var at: Int64?
    /// Set on one with no title or body: notifications to remove where they are still shown, not one to show.
    public var withdraw: [Withdrawal]?
    /// Set on one with no title or body: the server restarted and forgot the Live Activities it followed (internal/server
    /// WakeApps), which the app gives again.
    public var restarted: Bool?

    public init(title: String, body: String, url: String? = nil, tag: String? = nil, high: Bool? = nil, at: Int64? = nil, withdraw: [Withdrawal]? = nil) {
        (self.title, self.body, self.url, self.tag, self.high, self.at, self.withdraw) = (title, body, url, tag, high, at, withdraw)
    }

    /// A notification the server took back (internal/rules.Withdrawal): its tag, and when, in the server's Unix milliseconds.
    public struct Withdrawal: Codable, Equatable, Sendable {
        public var tag: String
        public var before: Int64
        public init(tag: String, before: Int64) { (self.tag, self.before) = (tag, before) }
    }

    /// The category of a thread's notification, which the app gives a Reply action: set by the extension, registered by the app.
    public static let threadCategory = "thread"
}

/// The app's push relay (internal/pushrelay): it turns a device's push token into a handle bound to
/// one server's key, which that server alone can send through.
public struct PushRelay: Sendable {
    public let url: URL
    public init(url: URL) { self.url = url }

    public struct Handle: Decodable, Sendable {
        public let handle: String
        public let expires: Date
    }

    public enum Failure: LocalizedError {
        case refused(Int, String)
        public var errorDescription: String? {
            if case .refused(let status, let why) = self { return "The push relay refused (\(status)): \(why)" }
            return nil
        }
    }

    /// The body of a registration: the token in hex, as APNs gives it, and the server's key as given.
    /// app names the app the token is for: nil the iOS app, "watch" the watch app, whose pushes go to its own topic.
    static func request(token: Data, sandbox: Bool, serverKey: String, app: String? = nil) -> Data {
        let hex = token.map { String(format: "%02x", $0) }.joined()
        var body: [String: Any] = ["platform": "apns", "token": hex, "sandbox": sandbox, "server_key": serverKey]
        body["app"] = app
        return try! JSONSerialization.data(withJSONObject: body)
    }

    /// Registers a device's APNs token for the server whose relay key is serverKey.
    public func register(token: Data, sandbox: Bool, serverKey: String, app: String? = nil) async throws -> Handle {
        var req = URLRequest(url: url.appending(path: "v1/register"))
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = Self.request(token: token, sandbox: sandbox, serverKey: serverKey, app: app)
        let (data, res) = try await URLSession.shared.data(for: req)
        let status = (res as? HTTPURLResponse)?.statusCode ?? 0
        guard status == 200 else { throw Failure.refused(status, String(decoding: data.prefix(200), as: UTF8.self)) }
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .secondsSince1970
        return try decoder.decode(Handle.self, from: data)
    }
}

/// This device's key for its notifications, kept in the Keychain group the app and its extensions
/// share: the app makes it and gives the server its public half; the extensions open with it.
public enum PushKey {
    public static let service = "me.alex4386.inaba.yoke.push"

    /// The key, or nil before the app made one (or before the device was first unlocked).
    public static func load(group: String) -> Curve25519.KeyAgreement.PrivateKey? {
        var out: AnyObject?
        let q: [CFString: Any] = [kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecAttrAccessGroup: group,
                                  kSecUseDataProtectionKeychain: true, kSecReturnData: true]
        guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let data = out as? Data else { return nil }
        return try? Curve25519.KeyAgreement.PrivateKey(rawRepresentation: data)
    }

    /// The key, made and kept on first use; nil when the Keychain would not keep it.
    public static func loadOrMake(group: String) -> Curve25519.KeyAgreement.PrivateKey? {
        if let key = load(group: group) { return key }
        let key = Curve25519.KeyAgreement.PrivateKey()
        let add: [CFString: Any] = [kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecAttrAccessGroup: group,
                                    kSecUseDataProtectionKeychain: true, kSecValueData: key.rawRepresentation,
                                    // The extensions open notifications while the device is locked.
                                    kSecAttrAccessible: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly]
        return SecItemAdd(add as CFDictionary, nil) == errSecSuccess ? key : nil
    }

    public static func remove(group: String) {
        SecItemDelete([kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecAttrAccessGroup: group,
                       kSecUseDataProtectionKeychain: true] as CFDictionary)
    }
}

extension Data {
    public init?(base64URL s: String) {
        var b = s.replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
        b += String(repeating: "=", count: (4 - b.count % 4) % 4)
        self.init(base64Encoded: b)
    }

    /// Base64url without padding, as the server reads keys.
    public var base64URLEncoded: String {
        base64EncodedString().replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
    }
}

#if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
/// A thread's turn on the Lock Screen and in the Dynamic Island, started by yoke when a message is sent from it.
/// What it is about stays on the device; the server's pushes carry the turn's state alone, sealed.
public struct ThreadActivity: ActivityAttributes {
    public var hostID: String
    public var threadID: String
    public var title: String
    public var hostName: String
    /// When the turn was sent, in seconds since 1970: the timer counts from it while the state cannot be opened.
    /// Optional, as an activity started before it has none.
    public var started: Double?

    public init(hostID: String, threadID: String, title: String, hostName: String, started: Double? = nil) {
        (self.hostID, self.threadID, self.title, self.hostName, self.started) = (hostID, threadID, title, hostName, started)
    }

    /// Either sealed, as the server pushes it, or the state in plain, as the app sets it on the device.
    public struct ContentState: Codable, Hashable {
        public var sealed: String?
        public var phase: String?
        public var at: Double?
        public var agentsRunning: Int?
        public var agentsTotal: Int?
        public var activity: String?
        public var title: String?
        public var hostName: String?

        public init(_ state: TurnState) {
            (phase, at, agentsRunning, agentsTotal, activity) = (state.phase.rawValue, state.at, state.agentsRunning, state.agentsTotal, state.activity)
            (title, hostName) = (state.title, state.hostName)
        }

        /// The state in plain, opened with the key when sealed; nil when it cannot be.
        public func turn(key: () -> Curve25519.KeyAgreement.PrivateKey?) -> TurnState? {
            if let sealed { return key().flatMap { try? Sealed.open(TurnState.self, base64URL: sealed, with: $0) } }
            guard let phase = phase.flatMap(TurnState.Phase.init(rawValue:)) else { return nil }
            return TurnState(phase: phase, at: at, agentsRunning: agentsRunning ?? 0, agentsTotal: agentsTotal ?? 0, activity: activity ?? "",
                             title: title ?? "", hostName: hostName)
        }
    }

    /// Opens the thread in yoke: the address yoke takes for a thread (WorkspaceRoute).
    public var url: URL? {
        var c = URLComponents()
        (c.scheme, c.host, c.path) = ("me.alex4386.inaba", "hosts", "/\(hostID)/threads/\(threadID)")
        return c.url
    }
}

/// The Live Activity's Stop: stops the thread's turn, as the composer's stop button does. Shown by the widget and
/// run in yoke's own process, which has the sign-in; yoke sets what it does as it launches.
public struct StopTurnIntent: LiveActivityIntent {
    public static let title: LocalizedStringResource = "Stop"
    public static let isDiscoverable = false

    @Parameter(title: "Host") public var hostID: String
    @Parameter(title: "Thread") public var threadID: String

    public init() {}
    public init(hostID: String, threadID: String) {
        self.hostID = hostID
        self.threadID = threadID
    }

    /// Set by yoke at launch; the widget's process never runs the intent.
    @MainActor public static var stop: ((_ hostID: String, _ threadID: String) async throws -> Void)?

    @MainActor public func perform() async throws -> some IntentResult {
        try await Self.stop?(hostID, threadID)
        return .result()
    }
}
#endif
