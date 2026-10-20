import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatTabRootLaunchTests: XCTestCase {
    private var panes: [String] = []
    private func pane() -> String {
        let p = "root-launch-fixture-" + UUID().uuidString
        panes.append(p)
        return p
    }
    override func tearDown() {
        for p in panes { ChatRegistry.shared.existingChat(for: p)?.stop() }
        for key in UserDefaults.standard.dictionaryRepresentation().keys
        where panes.contains(where: { key.contains($0) }) {
            UserDefaults.standard.removeObject(forKey: key)
        }
        let raw = UserDefaults.standard.string(forKey: ChatTabStore.defaultsKey) ?? "{}"
        var states = (try? JSONDecoder().decode([String: ChatTabState].self, from: Data(raw.utf8))) ?? [:]
        panes.forEach { states.removeValue(forKey: $0) }
        if let data = try? JSONEncoder().encode(states) {
            UserDefaults.standard.set(String(decoding: data, as: UTF8.self), forKey: ChatTabStore.defaultsKey)
        }
        ChatTabStore.reloadForTesting()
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
