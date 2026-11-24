import Foundation
import Security
import XCTest
@testable import Commandem

// The bearer token must stay on this device: never in an iCloud or encrypted
// computer backup that restores to another phone. These tests drive the
// attribute and migration logic through a fake backend, never a real keychain.
final class KeychainTests: XCTestCase {
    private let deviceOnly = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly as String

    func testNewItemIsStoredDeviceOnly() {
        let backend = FakeKeychainBackend()
        XCTAssertTrue(Keychain.save("token-a", account: "commandem.profile.one", backend: backend))
        XCTAssertEqual(backend.items["commandem.profile.one"]?.accessible, deviceOnly)
        XCTAssertEqual(backend.items["commandem.profile.one"]?.value, Data("token-a".utf8))
    }

    func testOverwritingAnExistingItemAlsoMakesItDeviceOnly() {
        let backend = FakeKeychainBackend()
        backend.items["commandem.profile.one"] = .init(
            value: Data("old".utf8), accessible: kSecAttrAccessibleWhenUnlocked as String)
        XCTAssertTrue(Keychain.save("new", account: "commandem.profile.one", backend: backend))
        XCTAssertEqual(backend.items["commandem.profile.one"]?.accessible, deviceOnly)
        XCTAssertEqual(backend.items["commandem.profile.one"]?.value, Data("new".utf8))
    }

    func testLoadingAnItemSavedBeforeTheRuleMigratesItInPlace() {
        let backend = FakeKeychainBackend()
        backend.items["commandem.profile.one"] = .init(
            value: Data("kept".utf8), accessible: kSecAttrAccessibleWhenUnlocked as String)
        XCTAssertEqual(Keychain.load(account: "commandem.profile.one", backend: backend), "kept")
        XCTAssertEqual(backend.items["commandem.profile.one"]?.accessible, deviceOnly)
        XCTAssertEqual(backend.items["commandem.profile.one"]?.value, Data("kept".utf8),
                       "migration must not change the token")
        XCTAssertEqual(backend.updateCount, 1)
    }

    func testLoadingADeviceOnlyItemDoesNotRewriteIt() {
        let backend = FakeKeychainBackend()
        backend.items["commandem.profile.one"] = .init(value: Data("kept".utf8), accessible: deviceOnly)
        XCTAssertEqual(Keychain.load(account: "commandem.profile.one", backend: backend), "kept")
        XCTAssertEqual(backend.updateCount, 0)
    }

    func testLoadStillReturnsTheTokenWhenMigrationFails() {
        let backend = FakeKeychainBackend()
        backend.failUpdates = true
        backend.items["commandem.profile.one"] = .init(
            value: Data("kept".utf8), accessible: kSecAttrAccessibleWhenUnlocked as String)
        XCTAssertEqual(Keychain.load(account: "commandem.profile.one", backend: backend), "kept")
    }

    func testMissingItemLoadsAsNil() {
        XCTAssertNil(Keychain.load(account: "commandem.profile.none", backend: FakeKeychainBackend()))
    }
}

final class FakeKeychainBackend: KeychainBackend {
    struct Item {
        var value: Data
        var accessible: String?
    }

    var items: [String: Item] = [:]
    var updateCount = 0
    var failUpdates = false

    private func account(_ query: [String: Any]) -> String {
        query[kSecAttrAccount as String] as? String ?? ""
    }

    func copyMatching(_ query: [String: Any]) -> (OSStatus, Any?) {
        guard let item = items[account(query)] else { return (errSecItemNotFound, nil) }
        if query[kSecReturnAttributes as String] as? Bool == true {
            var out: [String: Any] = [kSecValueData as String: item.value]
            if let accessible = item.accessible { out[kSecAttrAccessible as String] = accessible }
            return (errSecSuccess, out)
        }
        return (errSecSuccess, item.value)
    }

    func add(_ attributes: [String: Any]) -> OSStatus {
        let name = account(attributes)
        guard items[name] == nil, let value = attributes[kSecValueData as String] as? Data else {
            return errSecDuplicateItem
        }
        items[name] = Item(value: value, accessible: attributes[kSecAttrAccessible as String] as? String)
        return errSecSuccess
    }

    func update(_ query: [String: Any], _ attributes: [String: Any]) -> OSStatus {
        let name = account(query)
        guard var item = items[name] else { return errSecItemNotFound }
        if failUpdates { return errSecInteractionNotAllowed }
        updateCount += 1
        if let value = attributes[kSecValueData as String] as? Data { item.value = value }
        if let accessible = attributes[kSecAttrAccessible as String] as? String { item.accessible = accessible }
        items[name] = item
        return errSecSuccess
    }

    func delete(_ query: [String: Any]) -> OSStatus {
        items.removeValue(forKey: account(query)) == nil ? errSecItemNotFound : errSecSuccess
    }
}
