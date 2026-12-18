import Foundation
import OSLog
import Security

/// The API token, per server, in the Keychain: this device only, readable once it has been unlocked. Inaba Yoke's,
/// and its Apple Watch app's, which keeps the one the iPhone hands it.
public enum Keychain {
    private static let service = "me.alex4386.inaba.yoke"
    private static let log = Logger(subsystem: "me.alex4386.inaba.yoke", category: "keychain")

    public static func token(for server: String) -> String? {
        var out: AnyObject?
        let q: [CFString: Any] = [kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecAttrAccount: server, kSecReturnData: true]
        let status = SecItemCopyMatching(q as CFDictionary, &out)
        // Said in the device's log, so a sign-in found gone tells a token deleted from one the Keychain would not read.
        log.notice("token read: \(status, privacy: .public)")
        guard status == errSecSuccess, let data = out as? Data else { return nil }
        return String(data: data, encoding: .utf8)
    }

    /// The servers a token is kept for.
    public static func servers() -> [String] {
        var out: AnyObject?
        let q: [CFString: Any] = [kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecReturnAttributes: true, kSecMatchLimit: kSecMatchLimitAll]
        guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let items = out as? [[String: Any]] else { return [] }
        return items.compactMap { $0[kSecAttrAccount as String] as? String }
    }

    /// Every token yoke kept: what deleting the app leaves behind in the Keychain, cleared on its next first launch.
    /// True when there was one to clear.
    @discardableResult
    public static func removeAll() -> Bool {
        log.notice("all tokens removed")
        return SecItemDelete([kSecClass: kSecClassGenericPassword, kSecAttrService: service] as CFDictionary) == errSecSuccess
    }

    /// Keeps the token (nil forgets it); false when the Keychain would not take it.
    @discardableResult
    public static func setToken(_ token: String?, for server: String) -> Bool {
        let q: [CFString: Any] = [kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecAttrAccount: server]
        log.notice("token \(token == nil ? "removed" : "set", privacy: .public)")
        SecItemDelete(q as CFDictionary)
        guard let token else { return true }
        var add = q
        add[kSecValueData] = Data(token.utf8)
        add[kSecAttrAccessible] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        return SecItemAdd(add as CFDictionary, nil) == errSecSuccess
    }
}
