import Foundation
import Security

/// Keeps small secrets, such as the account token, in the Keychain.
enum Keychain {
    private static let service = "net.0oq.anyremote.native"

    private static func query(_ key: String) -> [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: key,
        ]
    }

    static func contains(_ key: String) -> Bool {
        SecItemCopyMatching(query(key) as CFDictionary, nil) == errSecSuccess
    }

    static func get(_ key: String) -> String? {
        var q = query(key)
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        var out: AnyObject?
        guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let data = out as? Data else { return nil }
        return String(data: data, encoding: .utf8)
    }

    @discardableResult
    static func set(_ key: String, _ value: String?, deviceOnly: Bool = false) -> Bool {
        let q = query(key)
        guard let value, !value.isEmpty else {
            let result = SecItemDelete(q as CFDictionary)
            return result == errSecSuccess || result == errSecItemNotFound
        }
        let fields: [String: Any] = [
            kSecValueData as String: Data(value.utf8),
            kSecAttrAccessible as String: deviceOnly ? kSecAttrAccessibleWhenUnlockedThisDeviceOnly : kSecAttrAccessibleAfterFirstUnlock,
        ]
        let result = SecItemUpdate(q as CFDictionary, fields as CFDictionary)
        if result != errSecItemNotFound { return result == errSecSuccess }
        return SecItemAdd(q.merging(fields) { _, new in new } as CFDictionary, nil) == errSecSuccess
    }
}

extension SSHHost {
    /// Never send a saved desktop password to a different endpoint or login after an edit.
    /// The display name is intentionally independent of the credential.
    var desktopPasswordKey: String {
        let parts = [id, kind, addr, String(port), user]
        return "desktop." + parts.map { "\($0.utf8.count):\($0)" }.joined()
    }
}
