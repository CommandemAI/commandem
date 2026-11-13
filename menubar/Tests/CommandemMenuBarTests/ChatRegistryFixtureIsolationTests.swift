import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatRegistryFixtureIsolationTests: XCTestCase {
    private enum Expected: Error { case body }
    private var previousDefaults: UserDefaults?
    private var defaults: UserDefaults!
    private var suite = ""

    override func setUpWithError() throws {
        try super.setUpWithError()
        previousDefaults = TestPrefsOverride.active
        suite = "registry-isolation-" + UUID().uuidString
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        TestPrefsOverride.active = defaults
    }
    override func tearDownWithError() throws {
        TestPrefsOverride.active = previousDefaults
        defaults.removePersistentDomain(forName: suite)
        defaults = nil
        try super.tearDownWithError()
    }

    func testScopeRestoresRegistryAndNonemptyIdleCohortsOnSuccessAndThrow() async throws {
        // Force the prior lazy registry into existence BEFORE the snapshot. This test seeds synthetic
        // cohort metadata only to prove complete restoration, not actual native-work observation.
        let previous = ChatRegistry.shared
        try await RelaunchChatInventory.withRestoredStateForTesting {
            for shouldThrow in [false, true] {
                let project = "registry-scope-retained-" + UUID().uuidString
                let foreignKey = ChatRegistry.chatTabKey(paneKey: project, tab: 1)
                let retained = previous.chat(project: project, key: foreignKey, agent: "codex")
                retained.testSetMessages([.init(role: "assistant", text: "Retained synthetic history.")])
                defer { previous.closeChatTab(namespace: foreignKey) }
                let before = Set(previous.allChats().map { ObjectIdentifier($0.chat) })
                let proxy = RelaunchProcessCensus.Identity(pid: 100, startSeconds: 1, startMicroseconds: 2)
                let primary = RelaunchProcessCensus.Identity(pid: 101, startSeconds: 3, startMicroseconds: 4)
                let cohort = RelaunchIdleBaseline.Baseline(proxy: proxy, primary: primary, descendants: [primary])
                RelaunchChatInventory.publish([(key: "synthetic-retained-owner", chat: .init(
                    id: "synthetic-retained-lifetime", label: "", agent: "codex", busy: false,
                    live: true, pid: 100, willDetach: false))])
                XCTAssertTrue(RelaunchChatInventory.recordIdleBaseline(chatID: "synthetic-retained-lifetime", baseline: cohort))
                let inventory = RelaunchChatInventory.snapshotForTesting()
                let ownedKey = ChatRegistry.chatTabKey(paneKey: "registry-scope-owned-" + UUID().uuidString, tab: 1)
                var allocatedRegistry: ChatRegistry?
                defer { allocatedRegistry?.closeChatTab(namespace: ownedKey) }
                var returned = false
                do {
                    try await ChatRegistry.withIsolatedRegistryForTesting { owned in
                        allocatedRegistry = owned
                        XCTAssertFalse(owned === previous)
                        XCTAssertTrue(ChatRegistry.shared === owned)
                        XCTAssertTrue(owned.allChats().isEmpty, "an owned registry must start positively empty")
                        _ = owned.chat(project: "synthetic-owned", key: ownedKey, agent: "codex")
                        if shouldThrow { throw Expected.body }
                    }
                    returned = true
                } catch Expected.body {
                    XCTAssertTrue(shouldThrow)
                }
                XCTAssertEqual(returned, !shouldThrow)
                XCTAssertTrue(ChatRegistry.shared === previous)
                XCTAssertEqual(Set(previous.allChats().map { ObjectIdentifier($0.chat) }), before)
                XCTAssertTrue(previous.existingChat(project: project, key: foreignKey, agent: "codex") === retained)
                XCTAssertEqual(retained.messages.map(\.text), ["Retained synthetic history."])
                XCTAssertEqual(RelaunchChatInventory.snapshotForTesting(), inventory,
                               "restoring rows alone loses nonempty idle baselines through membership pruning")
                XCTAssertEqual(RelaunchChatInventory.idleBaseline(chatID: "synthetic-retained-lifetime"), cohort)
            }
        }
    }

    func testNestedRegistryScopeRefusesWithoutReplacingTheCurrentOwner() async throws {
        try await ChatRegistry.withIsolatedRegistryForTesting { outer in
            var entered = false
            do {
                try await ChatRegistry.withIsolatedRegistryForTesting { _ in entered = true }
                XCTFail("a second fixture cannot replace the current worker's registry owner")
            } catch {
                let error = error as NSError
                XCTAssertEqual(error.domain, "ChatRegistryFixture")
                XCTAssertEqual(error.code, 1)
            }
            XCTAssertFalse(entered)
            XCTAssertTrue(ChatRegistry.shared === outer)
        }
    }

    func testSharedOwnershipCheckNamesTheAllocatingTestAndPreservesExistingRows() async throws {
        try await ChatRegistry.withIsolatedRegistryForTesting { owned in
            let project = "registry-owner-check-" + UUID().uuidString
            let oldKey = ChatRegistry.chatTabKey(paneKey: project, tab: 1)
            let newKey = ChatRegistry.chatTabKey(paneKey: project, tab: 2)
            let existing = owned.chat(project: project, key: oldKey, agent: "codex")
            var scope = ChatRegistryFixtureOwnership(owner: "synthetic-test-method", registry: owned)
            XCTAssertNil(scope.failureDescription(), "intentional retained rows precede this fixture")
            let laterKey = ChatRegistry.chatTabKey(paneKey: project, tab: 3)
            let laterUnrelated = owned.chat(project: project, key: laterKey, agent: "codex")
            XCTAssertNil(scope.failureDescription(), "a later unrelated allocation must not be blamed on this fixture")
            let created = owned.chat(project: project, key: newKey, agent: "claude")
            scope.record(created)
            XCTAssertEqual(scope.failureDescription(),
                           "REGISTRY_FIXTURE_LEAK test=synthetic-test-method new_controllers_remaining=1",
                           "the known leaking opposite must be attributed here, not to a later relaunch test")
            owned.closeChatTab(namespace: newKey)
            XCTAssertNil(scope.failureDescription())
            XCTAssertTrue(owned.existingChat(project: project, key: oldKey, agent: "codex") === existing)
            XCTAssertTrue(owned.existingChat(project: project, key: laterKey, agent: "codex") === laterUnrelated)
            owned.closeChatTab(namespace: oldKey)
            owned.closeChatTab(namespace: laterKey)
        }
    }
}
