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
}

/// This device's key, kept where the Live Activity's widget reads it too, which links no libinaba.
public typealias PushKey = InabaActivity.PushKey
