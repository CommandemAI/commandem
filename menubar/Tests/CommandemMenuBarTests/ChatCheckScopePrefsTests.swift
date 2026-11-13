import Foundation
import XCTest
@testable import CommandemMenuBar

/// Pure private-preference controls. No Process, provider, owner defaults or UI.
@MainActor
final class ChatCheckScopePrefsTests: XCTestCase {
    typealias Prefs = ChatCheckScopePrefs
    private let context = Prefs.Context(project: "Fixture", namespace: "Fixture", agent: "codex", account: "default")
    private let scope = "0123456789abcdef01234567"
    private let otherScope = "abcdef0123456789abcdef01"

    private func withDefaults(_ body: (UserDefaults) throws -> Void) throws {
        let name = "commandem.tests.chat-check-scope." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: name)
        }
        try body(defaults)
    }
    private func assertRefused(_ resolution: Prefs.Resolution,
                               file: StaticString = #filePath, line: UInt = #line) {
        guard case .refused(let reason) = resolution else {
            XCTFail("Expected explicit routing refusal", file: file, line: line); return
        }
        XCTAssertFalse(reason.isEmpty, file: file, line: line)
    }

    func testExactSessionArchiveRetainsOlderCheckedSessionAndOrdinaryOpposite() throws {
        try withDefaults { _ in
            XCTAssertEqual(Prefs.resolve(context: context, sessionID: "ordinary"), .ordinary)
            XCTAssertTrue(Prefs.record(scopeID: scope, sessionID: "older", context: context))
            XCTAssertTrue(Prefs.record(scopeID: otherScope, sessionID: "newer", context: context))
            XCTAssertEqual(Prefs.resolve(context: context, sessionID: "older"), .scope(scope))
            XCTAssertEqual(Prefs.resolve(context: context, sessionID: "newer"), .scope(otherScope))
            XCTAssertEqual(Prefs.resolve(context: context, sessionID: "unrelated"), .ordinary)
            XCTAssertTrue(Prefs.record(scopeID: scope, sessionID: "older", context: context))
            XCTAssertEqual(Prefs.resolve(context: context, sessionID: "newer"), .scope(otherScope))
        }
    }

    func testFreshDoesNotReadBrokenHintAndLatestNeverGuessesCheckedSession() throws {
        try withDefaults { defaults in
            XCTAssertEqual(Prefs.resolve(context: context, sessionID: nil), .ordinary)
            XCTAssertEqual(Prefs.resolve(context: context, sessionID: "@latest"), .ordinary)
            XCTAssertTrue(Prefs.record(scopeID: scope, sessionID: "exact", context: context))
            assertRefused(Prefs.resolve(context: context, sessionID: "@latest"))
            defaults.set("malformed", forKey: Prefs.storageKey(context))
            XCTAssertEqual(Prefs.resolve(context: context, sessionID: nil), .ordinary)
            assertRefused(Prefs.resolve(context: context, sessionID: "exact"))
            assertRefused(Prefs.resolve(context: context, sessionID: "@latest"))
        }
    }

    func testProjectTabProviderAndAccountCannotBorrowClonedScope() throws {
        try withDefaults { defaults in
            XCTAssertTrue(Prefs.record(scopeID: scope, sessionID: "same-sid", context: context))
            let original = try XCTUnwrap(defaults.data(forKey: Prefs.storageKey(context)))
            let alternatives = [
                Prefs.Context(project: "Other", namespace: "Other", agent: "codex", account: "default"),
                Prefs.Context(project: "Fixture", namespace: "Fixture#chat-tab:1", agent: "codex", account: "default"),
                Prefs.Context(project: "Fixture", namespace: "Fixture", agent: "claude", account: "default"),
                Prefs.Context(project: "Fixture", namespace: "Fixture", agent: "codex", account: "work")
            ]
            for alternate in alternatives {
                XCTAssertEqual(Prefs.resolve(context: alternate, sessionID: "same-sid"), .ordinary)
                defaults.set(original, forKey: Prefs.storageKey(alternate))
                assertRefused(Prefs.resolve(context: alternate, sessionID: "same-sid"))
                XCTAssertFalse(Prefs.record(scopeID: otherScope, sessionID: "another", context: alternate))
                XCTAssertEqual(defaults.data(forKey: Prefs.storageKey(alternate)), original)
                XCTAssertNil(defaults.object(forKey: Prefs.refusedKey(alternate)))
                defaults.removeObject(forKey: Prefs.storageKey(alternate))
            }
            XCTAssertEqual(Prefs.resolve(context: context, sessionID: "same-sid"), .scope(scope))
        }
    }

    func testMalformedFutureOversizedAndWrongTypedMarkersRefuseWithoutOverwrite() throws {
        try withDefaults { defaults in
            let key = Prefs.storageKey(context)
            let invalid: [Any] = ["not-data", Data("{bad".utf8),
                Data("{\"version\":999,\"sessions\":{}}".utf8),
                Data(repeating: 32, count: Prefs.maximumBytes + 1),
                Data("{\"version\":1,\"sessions\":{}}".utf8)]
            for marker in invalid {
                defaults.set(marker, forKey: key)
                let before = defaults.object(forKey: key) as? NSObject
                assertRefused(Prefs.resolve(context: context, sessionID: "exact"))
                XCTAssertFalse(Prefs.record(scopeID: scope, sessionID: "exact", context: context))
                XCTAssertEqual(defaults.object(forKey: key) as? NSObject, before)
                XCTAssertNil(defaults.object(forKey: Prefs.refusedKey(context)))
            }
        }
    }

    func testInvalidScopeSessionAndChangedScopeCannotBecomeOrdinary() throws {
        let invalidPairs = [(String(repeating: "A", count: 24), "exact"),
                            ("abc", "exact"), (scope, ""), (scope, "@latest")]
        for (invalidScope, invalidSID) in invalidPairs {
            try withDefaults { defaults in
                XCTAssertTrue(Prefs.record(scopeID: scope, sessionID: "older", context: context))
                let before = defaults.data(forKey: Prefs.storageKey(context))
                XCTAssertFalse(Prefs.record(scopeID: invalidScope, sessionID: invalidSID, context: context))
                XCTAssertEqual(defaults.data(forKey: Prefs.storageKey(context)), before)
                XCTAssertNotNil(defaults.object(forKey: Prefs.refusedKey(context)))
                assertRefused(Prefs.resolve(context: context, sessionID: "older"))
                assertRefused(Prefs.resolve(context: context, sessionID: "new-provider-sid"))
            }
        }
        try withDefaults { defaults in
            XCTAssertTrue(Prefs.record(scopeID: scope, sessionID: "exact", context: context))
            let before = defaults.data(forKey: Prefs.storageKey(context))
            XCTAssertFalse(Prefs.record(scopeID: otherScope, sessionID: "exact", context: context))
            XCTAssertEqual(defaults.data(forKey: Prefs.storageKey(context)), before)
            assertRefused(Prefs.resolve(context: context, sessionID: "exact"))
        }
    }

    func testRecordLimitPoisonsSlotWithoutEvictingArchive() throws {
        try withDefaults { defaults in
            for index in 0..<Prefs.maximumRecords {
                XCTAssertTrue(Prefs.record(scopeID: scope, sessionID: "sid-\(index)", context: context))
            }
            XCTAssertEqual(Prefs.resolve(context: context, sessionID: "sid-0"), .scope(scope))
            let before = try XCTUnwrap(defaults.data(forKey: Prefs.storageKey(context)))
            XCTAssertFalse(Prefs.record(scopeID: scope, sessionID: "overflow", context: context))
            XCTAssertEqual(defaults.data(forKey: Prefs.storageKey(context)), before)
            assertRefused(Prefs.resolve(context: context, sessionID: "sid-0"))
            assertRefused(Prefs.resolve(context: context, sessionID: "overflow"))
            XCTAssertEqual(Prefs.resolve(context: context, sessionID: nil), .ordinary)
        }
    }

    func testEncodedByteLimitPoisonsSlotWithoutEvictingArchive() throws {
        try withDefaults { defaults in
            let large = Prefs.Context(project: String(repeating: "p", count: 4096),
                namespace: String(repeating: "n", count: 4096), agent: "codex", account: "default")
            var lastAccepted: Data?
            var rejected = false
            for index in 0..<12 {
                let before = defaults.data(forKey: Prefs.storageKey(large))
                let sid = "\(index)-" + String(repeating: "s", count: 4090)
                if !Prefs.record(scopeID: scope, sessionID: sid, context: large) {
                    rejected = true
                    XCTAssertNotNil(before, "healthy accepted archive must precede byte-limit rejection")
                    XCTAssertEqual(defaults.data(forKey: Prefs.storageKey(large)), before)
                    assertRefused(Prefs.resolve(context: large, sessionID: sid))
                    break
                }
                lastAccepted = defaults.data(forKey: Prefs.storageKey(large))
            }
            XCTAssertNotNil(lastAccepted)
            XCTAssertTrue(rejected, "bounded fixture must reach the encoded-byte cap")
        }
    }

    private final class DroppingDefaults: UserDefaults {
        var dropScopeWrites = false
        override func set(_ value: Any?, forKey defaultName: String) {
            if dropScopeWrites && defaultName.hasPrefix(ChatCheckScopePrefs.prefix) { return }
            super.set(value, forKey: defaultName)
        }
    }
    func testUnacknowledgedMapWritePoisonsSlotAndRetainsPreviousArchive() throws {
        let name = "commandem.tests.chat-check-scope-drop." + UUID().uuidString
        let defaults = try XCTUnwrap(DroppingDefaults(suiteName: name))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: name)
        }
        XCTAssertTrue(Prefs.record(scopeID: scope, sessionID: "older", context: context))
        let before = defaults.data(forKey: Prefs.storageKey(context))
        defaults.dropScopeWrites = true
        XCTAssertFalse(Prefs.record(scopeID: otherScope, sessionID: "newer", context: context))
        XCTAssertEqual(defaults.data(forKey: Prefs.storageKey(context)), before)
        XCTAssertNotNil(defaults.object(forKey: Prefs.refusedKey(context)))
        assertRefused(Prefs.resolve(context: context, sessionID: "older"))
        assertRefused(Prefs.resolve(context: context, sessionID: "newer"))
    }

    func testRootTabCloseAndUndoUseExactBindingAndRefusalLifetime() throws {
        try withDefaults { defaults in
            ChatTabStore.resetForTesting()
            defer { ChatTabStore.resetForTesting() }
            let project = "checked-root-fixture-" + UUID().uuidString
            let sibling = ChatTabStore.addTab(to: project).selected
            let siblingNamespace = ChatTabStore.resolvedNamespace(forLocalID: sibling, inPane: project)
            let root = Prefs.Context(project: project, namespace: project, agent: "codex", account: "default")
            let other = Prefs.Context(project: project, namespace: siblingNamespace, agent: "codex", account: "default")
            XCTAssertTrue(Prefs.record(scopeID: scope, sessionID: "root", context: root))
            XCTAssertTrue(Prefs.record(scopeID: otherScope, sessionID: "sibling", context: other))
            // An actual conflicting write creates a refusal marker too.
            XCTAssertFalse(Prefs.record(scopeID: otherScope, sessionID: "root", context: root))
            let archive = defaults.data(forKey: Prefs.storageKey(root))
            let refusal = defaults.data(forKey: Prefs.refusedKey(root))
            XCTAssertNotNil(archive)
            XCTAssertNotNil(refusal)
            ChatTabStore.closeTab(0, in: project)
            XCTAssertNil(defaults.object(forKey: Prefs.storageKey(root)))
            XCTAssertNil(defaults.object(forKey: Prefs.refusedKey(root)))
            XCTAssertEqual(Prefs.resolve(context: other, sessionID: "sibling"), .scope(otherScope))
            XCTAssertNotNil(ChatTabStore.undoClose(in: project))
            XCTAssertEqual(defaults.data(forKey: Prefs.storageKey(root)), archive)
            XCTAssertEqual(defaults.data(forKey: Prefs.refusedKey(root)), refusal)
            assertRefused(Prefs.resolve(context: root, sessionID: "root"))
            XCTAssertEqual(Prefs.resolve(context: other, sessionID: "sibling"), .scope(otherScope))
        }
    }
    func testFreshOrdinaryRecoveryIsContextExactAndSharesRootCloseUndoLifetime() throws {
        try withDefaults { defaults in
            ChatTabStore.resetForTesting()
            defer { ChatTabStore.resetForTesting() }
            let project = "fresh-recovery-root-" + UUID().uuidString
            _ = ChatTabStore.addTab(to: project)
            let original = Prefs.Context(project: project, namespace: project, agent: "codex", account: "default")
            XCTAssertTrue(Prefs.record(scopeID: scope, sessionID: "checked", context: original))
            XCTAssertFalse(Prefs.record(scopeID: otherScope, sessionID: "checked", context: original))
            XCTAssertTrue(Prefs.recordFreshOrdinary(sessionID: "accepted-fresh", context: original))
            XCTAssertEqual(Prefs.resolve(context: original, sessionID: "accepted-fresh"), .ordinary)
            assertRefused(Prefs.resolve(context: original, sessionID: "checked"))
            assertRefused(Prefs.resolve(context: original, sessionID: "@latest"))
            let recovery = try XCTUnwrap(defaults.data(forKey: Prefs.ordinaryKey(original)))
            let refusal = try XCTUnwrap(defaults.data(forKey: Prefs.refusedKey(original)))
            let alternatives = [
                Prefs.Context(project: "Other", namespace: "Other", agent: "codex", account: "default"),
                Prefs.Context(project: project, namespace: project + "#chat-tab:1", agent: "codex", account: "default"),
                Prefs.Context(project: project, namespace: project, agent: "claude", account: "default"),
                Prefs.Context(project: project, namespace: project, agent: "codex", account: "work")
            ]
            for alternate in alternatives {
                defaults.set(recovery, forKey: Prefs.ordinaryKey(alternate))
                defaults.set(refusal, forKey: Prefs.refusedKey(alternate))
                assertRefused(Prefs.resolve(context: alternate, sessionID: "accepted-fresh"))
            }
            ChatTabStore.closeTab(0, in: project)
            XCTAssertNil(defaults.object(forKey: Prefs.ordinaryKey(original)))
            XCTAssertNil(defaults.object(forKey: Prefs.storageKey(original)))
            XCTAssertNil(defaults.object(forKey: Prefs.refusedKey(original)))
            XCTAssertNotNil(ChatTabStore.undoClose(in: project))
            XCTAssertEqual(defaults.data(forKey: Prefs.ordinaryKey(original)), recovery)
            XCTAssertEqual(Prefs.resolve(context: original, sessionID: "accepted-fresh"), .ordinary)
            assertRefused(Prefs.resolve(context: original, sessionID: "checked"))
        }
    }

}
