import Foundation
import Security

// Keychain stores the bearer token securely (not UserDefaults). Tiny wrapper
// over the Security framework -- the token is the only secret the app holds.
enum Keychain {
    // Readable after the first unlock (so a background wake can still reach
    // the Mac) and never copied off this device: not in iCloud Keychain, and
    // not restored from a backup onto another phone. A pairing token names
    // one device on the Mac's revocation list, so it must not travel.
    static let accessibility = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly as String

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
        if let token = load(account: account) { return token }
        // Migrate a token saved under the pre-rename key: read it, re-save under
        // the new account, and return it. One-time, transparent.
        guard let token = load(account: legacyAccount) else { return nil }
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

    // Seam over the Security framework so tests exercise the attribute and
    // migration logic without touching a real keychain.
    static func save(_ token: String, account: String,
                     backend: KeychainBackend = SystemKeychainBackend()) -> Bool {
        let base: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrAccount as String: account,
        ]
        let value = Data(token.utf8)
        // Updating the protection class with the value also migrates an item
        // saved before the device-only rule.
        let update = backend.update(base, [
            kSecValueData as String: value,
            kSecAttrAccessible as String: accessibility,
        ])
        if update == errSecSuccess { return true }
        guard update == errSecItemNotFound else { return false }
        var add = base
        add[kSecValueData as String] = value
        add[kSecAttrAccessible as String] = accessibility
        return backend.add(add) == errSecSuccess
    }

    static func load(account: String,
                     backend: KeychainBackend = SystemKeychainBackend()) -> String? {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrAccount as String: account,
            kSecReturnData as String: true,
            kSecReturnAttributes as String: true,
            kSecMatchLimit as String: kSecMatchLimitOne,
        ]
        let (status, out) = backend.copyMatching(query)
        guard status == errSecSuccess, let item = out as? [String: Any],
              let data = item[kSecValueData as String] as? Data else { return nil }
        // Items saved before the device-only rule carry the default class.
        // Tighten them in place on first read; the token itself is untouched,
        // and a failed update (for example while locked) retries next read.
        if item[kSecAttrAccessible as String] as? String != accessibility {
            _ = backend.update([
                kSecClass as String: kSecClassGenericPassword,
                kSecAttrAccount as String: account,
            ], [kSecAttrAccessible as String: accessibility])
        }
        return String(data: data, encoding: .utf8)
    }

    private static func clear(account: String) {
        _ = SystemKeychainBackend().delete([
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrAccount as String: account,
        ])
    }
}

protocol KeychainBackend {
    func copyMatching(_ query: [String: Any]) -> (OSStatus, Any?)
    func add(_ attributes: [String: Any]) -> OSStatus
    func update(_ query: [String: Any], _ attributes: [String: Any]) -> OSStatus
    func delete(_ query: [String: Any]) -> OSStatus
}

struct SystemKeychainBackend: KeychainBackend {
    func copyMatching(_ query: [String: Any]) -> (OSStatus, Any?) {
        var out: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &out)
        return (status, out)
    }

    func add(_ attributes: [String: Any]) -> OSStatus {
        SecItemAdd(attributes as CFDictionary, nil)
    }

    func update(_ query: [String: Any], _ attributes: [String: Any]) -> OSStatus {
        SecItemUpdate(query as CFDictionary, attributes as CFDictionary)
    }

    func delete(_ query: [String: Any]) -> OSStatus {
        SecItemDelete(query as CFDictionary)
    }
}
