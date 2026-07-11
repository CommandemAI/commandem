import Foundation
import Security

// Keychain stores the bearer token securely (not UserDefaults). Tiny wrapper
// over the Security framework -- the token is the only secret the app holds.
enum Keychain {
    private static let account = "commandem.bearer"
    // Pre-rename account key. load() falls back to it (and re-saves under the
    // new key) so a token saved before the Polaris->Commandem rename survives --
    // no forced re-login.
    private static let legacyAccount = "polaris.bearer"

    static func save(_ token: String) {
        let base: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrAccount as String: account,
        ]
        SecItemDelete(base as CFDictionary)
        var add = base
        add[kSecValueData as String] = Data(token.utf8)
        SecItemAdd(add as CFDictionary, nil)
    }

    static func load() -> String? {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrAccount as String: account,
            kSecReturnData as String: true,
            kSecMatchLimit as String: kSecMatchLimitOne,
        ]
        var out: CFTypeRef?
        if SecItemCopyMatching(query as CFDictionary, &out) == errSecSuccess,
           let data = out as? Data {
            return String(data: data, encoding: .utf8)
        }
        // Migrate a token saved under the pre-rename key: read it, re-save under
        // the new account, and return it. One-time, transparent.
        var legacyQuery = query
        legacyQuery[kSecAttrAccount as String] = legacyAccount
        var legacyOut: CFTypeRef?
        guard SecItemCopyMatching(legacyQuery as CFDictionary, &legacyOut) == errSecSuccess,
              let data = legacyOut as? Data,
              let token = String(data: data, encoding: .utf8) else { return nil }
        save(token)
        return token
    }

    static func clear() {
        SecItemDelete([
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrAccount as String: account,
        ] as CFDictionary)
    }
}
