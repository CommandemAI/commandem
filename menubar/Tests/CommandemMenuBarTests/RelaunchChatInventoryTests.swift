import XCTest
@testable import CommandemMenuBar

final class RelaunchChatInventoryTests: XCTestCase {
    private func chat(_ id: String = "chat-object/process-object", busy: Bool = false,
                      agent: String = "codex", live: Bool = true, pid: Int32? = 41) -> RelaunchGuardChat {
        .init(id: id, label: "CAPTION_CANARY /private/fixture", agent: agent, busy: busy,
              live: live, pid: pid, willDetach: false)
    }
    func testUninitializedInventoryIsUnknownAndEarlyUpdateDoesNotInitializeIt() {
        let store = RelaunchChatInventory.Store()
        XCTAssertNil(store.observedSnapshot())
        store.update(key: "unregistered", chat: chat())
        XCTAssertNil(store.observedSnapshot())
    }
    func testPublishedEmptyInventoryIsPositiveEmptyOpposite() {
        let store = RelaunchChatInventory.Store()
        store.publish([])
        XCTAssertEqual(store.observedSnapshot(), [])
    }
    func testRegisteredEdgesReplaceFactsWithoutCarryingCaption() throws {
        let store = RelaunchChatInventory.Store()
        store.publish([(key: "stable-chat-object", chat: chat())])
        let first = try XCTUnwrap(store.observedSnapshot())
        XCTAssertEqual(first.count, 1)
        XCTAssertEqual(first[0].label, "")
        store.update(key: "stable-chat-object", chat: chat("same-chat/new-process", busy: true, agent: "claude", pid: 42))
        let next = try XCTUnwrap(store.observedSnapshot())
        XCTAssertEqual(next[0].id, "same-chat/new-process")
        XCTAssertTrue(next[0].busy)
        XCTAssertEqual(next[0].agent, "claude")
        XCTAssertEqual(next[0].pid, 42)
        XCTAssertEqual(next[0].label, "")
        XCTAssertFalse(first[0].busy, "prior snapshots remain immutable")
        XCTAssertEqual(first[0].pid, 41)
    }
    func testUnknownAndRetiredMembershipUpdatesCannotReappear() {
        let store = RelaunchChatInventory.Store()
        store.publish([(key: "current", chat: chat())])
        store.update(key: "foreign", chat: chat("foreign", busy: true))
        XCTAssertEqual(store.observedSnapshot()?.map(\.id), ["chat-object/process-object"])
        store.publish([])
        store.update(key: "current", chat: chat(busy: true))
        XCTAssertEqual(store.observedSnapshot(), [])
    }
    func testDuplicateOrOversizeMembershipIsUnknownUntilFreshPublish() {
        let store = RelaunchChatInventory.Store()
        store.publish([(key: "same", chat: chat()), (key: "same", chat: chat("other"))])
        XCTAssertNil(store.observedSnapshot())
        store.update(key: "same", chat: chat())
        XCTAssertNil(store.observedSnapshot())
        store.publish((0..<4097).map { (key: String($0), chat: chat(String($0))) })
        XCTAssertNil(store.observedSnapshot())
        store.publish([])
        XCTAssertEqual(store.observedSnapshot(), [])
    }
    func testManyRetainedIdleTabsDoNotMakeMembershipUnknown() {
        let store = RelaunchChatInventory.Store()
        store.publish((0..<4096).map { (key: String($0), chat: chat(String($0), live: false, pid: nil)) })
        XCTAssertEqual(store.observedSnapshot()?.count, 4096)
    }
    func testStableMembershipKeyIsSeparateFromProcessSpecificRowID() {
        let store = RelaunchChatInventory.Store()
        store.publish([(key: "chat-object", chat: chat("chat-object/old-process"))])
        store.update(key: "chat-object", chat: chat("chat-object/new-process"))
        XCTAssertEqual(store.observedSnapshot()?.map(\.id), ["chat-object/new-process"])
    }
}
