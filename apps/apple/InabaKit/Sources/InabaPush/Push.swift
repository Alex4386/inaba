import CryptoKit
import Foundation
import InabaActivity
import LibinabaYoke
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

    /// The category of a thread's notification, which the app gives a Reply action: set by the extension, registered by the app.
    public static let threadCategory = "thread"
}

/// Opens what the server sealed to this device's key, with libinaba's yoke subset (inaba_push_open), which
/// keeps the layout the server seals to (internal/pushseal).
public enum SealedPush {
    public enum Failure: Error { case notSealed }

    public static func open(_ sealed: Data, with key: Curve25519.KeyAgreement.PrivateKey) throws -> PushMessage {
        var out: UnsafeMutablePointer<UInt8>?
        var n = 0
        let code = key.rawRepresentation.withUnsafeBytes { k in
            sealed.withUnsafeBytes { inaba_push_open(k.bindMemory(to: UInt8.self).baseAddress, k.count, $0.bindMemory(to: UInt8.self).baseAddress, $0.count, &out, &n) }
        }
        defer { inaba_free(out) }
        // The error's message is libinaba's proto, which the extension does not carry: not sealed to this key is all it says.
        guard code == 0, let out else { throw Failure.notSealed }
        return try JSONDecoder().decode(PushMessage.self, from: Data(bytes: out, count: n))
    }

    /// Opens the "s" an APNs payload carries, base64url.
    public static func open(base64URL s: String, with key: Curve25519.KeyAgreement.PrivateKey) throws -> PushMessage {
        guard let data = Data(base64URL: s) else { throw Failure.notSealed }
        return try open(data, with: key)
    }
}

/// This device's key, kept where the Live Activity's widget reads it too, which links no libinaba.
public typealias PushKey = InabaActivity.PushKey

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
    /// Base64url without padding, as the server reads keys.
    public var base64URLEncoded: String {
        base64EncodedString().replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
    }
}
