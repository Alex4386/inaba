import CryptoKit
import Foundation
import Security
#if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
import ActivityKit
#endif

/// Where a turn is, as a Live Activity shows it: the server's live-activity push, and what the app sees itself.
public struct TurnState: Codable, Equatable, Sendable {
    public enum Phase: String, Codable, Sendable { case working, waiting, needsYou, done, failed }
    public var phase: Phase
    /// When this phase began, in seconds since 1970: the elapsed timer counts from it.
    public var at: Double

    public init(phase: Phase, at: Double) { (self.phase, self.at) = (phase, at) }

    /// done and failed end the activity; the rest keep it.
    public var ended: Bool { phase == .done || phase == .failed }
}

/// Opens a turn's state the server sealed to this device (internal/pushseal), in CryptoKit alone: the Live
/// Activity's widget links no libinaba. The layout is pushseal's:
/// 0x01 | ephemeral public key (32) | nonce (12) | AES-256-GCM, keyed by
/// HKDF-SHA256(X25519(ephemeral, recipient), salt = ephemeral | recipient, info = "inaba push v1").
public enum SealedTurn {
    public enum Failure: Error { case notSealed }

    public static func open(_ sealed: Data, with key: Curve25519.KeyAgreement.PrivateKey) throws -> TurnState {
        let b = [UInt8](sealed)
        guard b.count >= 1 + 32 + 12 + 16, b[0] == 1 else { throw Failure.notSealed }
        let eph = Data(b[1..<33])
        let shared = try key.sharedSecretFromKeyAgreement(with: Curve25519.KeyAgreement.PublicKey(rawRepresentation: eph))
        let aes = shared.hkdfDerivedSymmetricKey(using: SHA256.self, salt: eph + key.publicKey.rawRepresentation,
                                                 sharedInfo: Data("inaba push v1".utf8), outputByteCount: 32)
        let box = try AES.GCM.SealedBox(nonce: AES.GCM.Nonce(data: b[33..<45]), ciphertext: b[45..<(b.count - 16)], tag: b[(b.count - 16)...])
        return try JSONDecoder().decode(TurnState.self, from: AES.GCM.open(box, using: aes))
    }

    /// Opens the base64url (no padding) a live-activity push's content state carries.
    public static func open(base64URL s: String, with key: Curve25519.KeyAgreement.PrivateKey) throws -> TurnState {
        guard let data = Data(base64URL: s) else { throw Failure.notSealed }
        return try open(data, with: key)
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
}

#if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
/// A thread's turn on the Lock Screen and in the Dynamic Island, started by yoke when a message is sent from it.
/// What it is about stays on the device; the server's pushes carry the turn's state alone, sealed.
public struct ThreadActivity: ActivityAttributes {
    public var hostID: String
    public var threadID: String
    public var title: String
    public var hostName: String

    public init(hostID: String, threadID: String, title: String, hostName: String) {
        (self.hostID, self.threadID, self.title, self.hostName) = (hostID, threadID, title, hostName)
    }

    /// Either sealed, as the server pushes it, or phase and at in plain, as the app sets it on the device.
    public struct ContentState: Codable, Hashable {
        public var sealed: String?
        public var phase: String?
        public var at: Double?

        public init(_ state: TurnState) { (phase, at) = (state.phase.rawValue, state.at) }

        /// The state in plain, opened with the key when sealed; nil when it cannot be.
        public func turn(key: () -> Curve25519.KeyAgreement.PrivateKey?) -> TurnState? {
            if let sealed { return key().flatMap { try? SealedTurn.open(base64URL: sealed, with: $0) } }
            guard let phase = phase.flatMap(TurnState.Phase.init(rawValue:)), let at else { return nil }
            return TurnState(phase: phase, at: at)
        }
    }

    /// Opens the thread in yoke: the address yoke takes for a thread (WorkspaceRoute).
    public var url: URL? {
        var c = URLComponents()
        (c.scheme, c.host, c.path) = ("me.alex4386.inaba", "hosts", "/\(hostID)/threads/\(threadID)")
        return c.url
    }
}
#endif
