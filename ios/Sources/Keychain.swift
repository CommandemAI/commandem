import Foundation
import Security

// Keychain stores the bearer token securely (not UserDefaults). Tiny wrapper
// over the Security framework -- the token is the only secret the app holds.
enum Keychain {
    private static let account = "commandem.bearer"
    private static let profilePrefix = "commandem.profile."
    // Pre-rename account key. load() falls back to it (and re-saves under the
    // new key) so a token saved before the Polaris->Commandem rename survives --
    // no forced re-login.
    private static let legacyAccount = "polaris.bearer"

    @discardableResult
    static func save(_ token: String) -> Bool {
        save(token, account: account)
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
        _ = save(token)
        return token
    }

    static func clear() {
        clear(account: account)
    }

    // Every saved Mac has its own Keychain account. Profile metadata is safe
    // to keep in UserDefaults, but bearer credentials never leave Keychain and
    // can therefore be deleted independently without disturbing another Mac.
    @discardableResult
    static func save(_ token: String, profileID: String) -> Bool {
        save(token, account: profilePrefix + profileID)
    }

    static func load(profileID: String) -> String? {
        load(account: profilePrefix + profileID)
    }

    static func clear(profileID: String) {
        clear(account: profilePrefix + profileID)
    }

    // Called only after the single-host credential has been copied into a
    // profile-specific account. Clearing both names prevents a removed final
    // profile from being resurrected by the migration on next launch.
    static func clearLegacyBearerAccounts() {
        clear(account: account)
        clear(account: legacyAccount)
    }

    private static func save(_ token: String, account: String) -> Bool {
        let base: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrAccount as String: account,
        ]
        let value = Data(token.utf8)
        let update = SecItemUpdate(base as CFDictionary,
                                   [kSecValueData as String: value] as CFDictionary)
        if update == errSecSuccess { return true }
        guard update == errSecItemNotFound else { return false }
        var add = base
        add[kSecValueData as String] = value
        return SecItemAdd(add as CFDictionary, nil) == errSecSuccess
    }

    private static func load(account: String) -> String? {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrAccount as String: account,
            kSecReturnData as String: true,
            kSecMatchLimit as String: kSecMatchLimitOne,
        ]
        var out: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &out) == errSecSuccess,
              let data = out as? Data else { return nil }
        return String(data: data, encoding: .utf8)
    }

    private static func clear(account: String) {
        SecItemDelete([
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrAccount as String: account,
        ] as CFDictionary)
    }
}
