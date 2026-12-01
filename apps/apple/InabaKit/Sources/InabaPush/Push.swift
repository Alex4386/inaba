import CryptoKit
import Foundation
import Security

/// A notification as the server sealed it (internal/push.Message): opened by the app's notification
/// extension, which shows it, with no network and no InabaAPI.
public struct PushMessage: Codable, Equatable, Sendable {
    public var title: String
    public var body: String
    /// The web UI's page for it, such as …/hosts/{host}/threads/{thread}.
    public var url: String?
    /// Folds repeats: the notifications of one thread show as one stack.
    public var tag: String?
    public var high: Bool?
}

/// Opens what the server sealed to this device's key (internal/push.Seal):
/// 0x01 | ephemeral X25519 key (32) | nonce (12) | AES-256-GCM, its key HKDF-SHA256 of the shared
/// secret with the two public keys as salt and "inaba push v1" as info.
public enum SealedPush {
    public enum Failure: Error { case notSealed }

    public static func open(_ sealed: Data, with key: Curve25519.KeyAgreement.PrivateKey) throws -> PushMessage {
        let b = [UInt8](sealed)
        guard b.count >= 1 + 32 + 12 + 16, b[0] == 1 else { throw Failure.notSealed }
        let ephemeral = Data(b[1..<33])
        let shared = try key.sharedSecretFromKeyAgreement(with: Curve25519.KeyAgreement.PublicKey(rawRepresentation: ephemeral))
        let aes = shared.hkdfDerivedSymmetricKey(using: SHA256.self, salt: ephemeral + key.publicKey.rawRepresentation,
                                                 sharedInfo: Data("inaba push v1".utf8), outputByteCount: 32)
        let box = try AES.GCM.SealedBox(nonce: AES.GCM.Nonce(data: Data(b[33..<45])), ciphertext: Data(b[45..<(b.count - 16)]), tag: Data(b[(b.count - 16)...]))
        return try JSONDecoder().decode(PushMessage.self, from: AES.GCM.open(box, using: aes))
    }

    /// Opens the "s" an APNs payload carries, base64url.
    public static func open(base64URL s: String, with key: Curve25519.KeyAgreement.PrivateKey) throws -> PushMessage {
        guard let data = Data(base64URL: s) else { throw Failure.notSealed }
        return try open(data, with: key)
    }
}

/// This device's key for its notifications, kept in the Keychain group the app and its extension
/// share: the app makes it and gives the server its public half; the extension opens with it.
public enum PushKey {
    public static let service = "me.alex4386.inaba.yoke.push"

    /// The key, or nil before the app made one.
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
                                    // The extension opens notifications while the device is locked.
                                    kSecAttrAccessible: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly]
        return SecItemAdd(add as CFDictionary, nil) == errSecSuccess ? key : nil
    }

    public static func remove(group: String) {
        SecItemDelete([kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecAttrAccessGroup: group,
                       kSecUseDataProtectionKeychain: true] as CFDictionary)
    }
}

/// The app's push relay (internal/pushrelay): it turns the device's push token into a handle bound to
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
    static func request(token: Data, sandbox: Bool, serverKey: String) -> Data {
        let hex = token.map { String(format: "%02x", $0) }.joined()
        return try! JSONSerialization.data(withJSONObject: ["platform": "apns", "token": hex, "sandbox": sandbox, "server_key": serverKey] as [String: Any])
    }

    /// Registers this device's APNs token for the server whose relay key is serverKey.
    public func register(token: Data, sandbox: Bool, serverKey: String) async throws -> Handle {
        var req = URLRequest(url: url.appending(path: "v1/register"))
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = Self.request(token: token, sandbox: sandbox, serverKey: serverKey)
        let (data, res) = try await URLSession.shared.data(for: req)
        let status = (res as? HTTPURLResponse)?.statusCode ?? 0
        guard status == 200 else { throw Failure.refused(status, String(decoding: data.prefix(200), as: UTF8.self)) }
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .secondsSince1970
        return try decoder.decode(Handle.self, from: data)
    }
}

extension Data {
    init?(base64URL s: String) {
        var b = s.replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
        b += String(repeating: "=", count: (4 - b.count % 4) % 4)
        self.init(base64Encoded: b)
    }

    /// Base64url without padding, as the server reads keys.
    public var base64URLEncoded: String {
        base64EncodedString().replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
    }
}
