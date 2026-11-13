import XCTest
@testable import CommandemMenuBar

// ISOLATION: ChatTabStore.defaultsKey is ONE GLOBAL key holding every pane's
// tab state, with no injectable `defaults` parameter -- redirected through
// TestPrefsOverride into a per-test isolated suite so this file's reads/
// writes never race another `swift test` process on the real, shared
// UserDefaults.standard domain. `ChatTabModel.shared` is an in-process
// singleton seeded from whichever store was active at its first touch, so
// `resetForTesting()` in setUp re-syncs it against THIS test's isolated
// suite before any test body runs.
@MainActor
final class ChatTabRootLaunchTests: XCTestCase {
    private var panes: [String] = []
    private var suiteName: String!
    private var defaults: UserDefaults!
    private func pane() -> String {
        let p = "root-launch-fixture-" + UUID().uuidString
        panes.append(p)
        return p
    }
    override func setUp() {
        super.setUp()
        suiteName = "commandem-chat-tab-root-launch-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
        ChatTabStore.resetForTesting()
    }
    override func tearDown() {
        for p in panes { ChatRegistry.shared.existingChat(for: p)?.stop() }
        for key in defaults.dictionaryRepresentation().keys
        where panes.contains(where: { key.contains($0) }) {
            defaults.removeObject(forKey: key)
        }
        let raw = defaults.string(forKey: ChatTabStore.defaultsKey) ?? "{}"
        var states = (try? JSONDecoder().decode([String: ChatTabState].self, from: Data(raw.utf8))) ?? [:]
        panes.forEach { states.removeValue(forKey: $0) }
        if let data = try? JSONEncoder().encode(states) {
            defaults.set(String(decoding: data, as: UTF8.self), forKey: ChatTabStore.defaultsKey)
        }
        ChatTabStore.reloadForTesting()
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }
    func testArmedLaunchRefusesRetiredRootWithoutDisarmingSharedPreference() {
        let p = pane()
        ChatAutoContinuePrefs.setArmed(true, for: p)
        ChatTabStore.addTab(to: p)
        ChatTabStore.closeTab(0, in: p)
        ChatTabStore.reloadForTesting()
        XCTAssertTrue(ChatAutoContinuePrefs.isArmed(for: p), "siblings retain the shared configuration")
        XCTAssertFalse(ChatTabStore.isOpen(namespace: p))
        XCTAssertNil(ChatRegistry.shared.armedLaunchChat(for: p),
                     "the actual delayed dispatch boundary must refuse before allocating a retired conversation")
    }
    func testArmedLaunchKeepsOriginalIdentityForOpenAndMovedRoot() throws {
        let p = pane(), other = pane()
        let root = try XCTUnwrap(ChatRegistry.shared.armedLaunchChat(for: p))
        XCTAssertFalse(root.isRunning, "lookup must not itself launch any process")
        XCTAssertTrue(ChatTabStore.moveRoot(from: p, to: other, before: nil))
        ChatTabStore.reloadForTesting()
        XCTAssertTrue(ChatRegistry.shared.armedLaunchChat(for: p) === root)
        XCTAssertTrue(ChatTabStore.isOpen(namespace: p))
        XCTAssertFalse(root.isRunning)
    }
}
