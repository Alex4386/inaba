import CryptoKit
import Foundation
import InabaActivity
import LibinabaYoke
import Security

/// Shared with the watch, which links no libinaba: kept in InabaActivity.
public typealias PushMessage = InabaActivity.PushMessage
public typealias PushRelay = InabaActivity.PushRelay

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

    /// Opens what was sealed to either of the device's keys: to its X25519 key through libinaba, to the Secure Enclave's
    /// in Swift (InabaActivity's Sealed), as only CryptoKit can ask the enclave.
    public static func open(base64URL s: String, with keys: PushKeys) throws -> PushMessage {
        guard let data = Data(base64URL: s) else { throw Failure.notSealed }
        if data.first == 1, let key = keys.x25519 { return try open(data, with: key) }
        return try Sealed.open(PushMessage.self, data, with: keys)
    }
}

/// Which shown notifications withdrawals remove, by libinaba (inaba_push_withdrawn, internal/rules.Withdrawn).
public enum Withdrawals {
    /// A notification shown: its tag, and when the server sent it (0 when not known, shown by an older version).
    public struct Shown: Encodable {
        let tag: String, at: Int64
        public init(tag: String, at: Int64) { (self.tag, self.at) = (tag, at) }
    }

    private struct Request: Encodable {
        let shown: [Shown], withdraw: [PushMessage.Withdrawal]
    }

    /// The indexes of those in shown that ws remove.
    public static func removed(_ shown: [Shown], by ws: [PushMessage.Withdrawal]) -> [Int] {
        guard let body = try? JSONEncoder().encode(Request(shown: shown, withdraw: ws)) else { return [] }
        var out: UnsafeMutablePointer<UInt8>?
        var n = 0
        let code = body.withUnsafeBytes { inaba_push_withdrawn($0.bindMemory(to: UInt8.self).baseAddress, $0.count, &out, &n) }
        defer { inaba_free(out) }
        guard code == 0, let out else { return [] }
        return (try? JSONDecoder().decode([Int].self, from: Data(bytes: out, count: n))) ?? []
    }
}

/// This device's key, kept where the Live Activity's widget reads it too, which links no libinaba.
public typealias PushKey = InabaActivity.PushKey
public typealias PushKeys = InabaActivity.PushKeys
