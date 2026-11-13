import Darwin
import XCTest
@testable import CommandemMenuBar

final class RelaunchIdleInventoryTests: XCTestCase {
    private func baseline(pid: Int32 = 100, birth: Int64 = 1) -> RelaunchIdleBaseline.Baseline {
        let proxy = RelaunchProcessCensus.Identity(pid: pid, startSeconds: birth, startMicroseconds: 7)
        let primary = RelaunchProcessCensus.Identity(pid: pid + 1, startSeconds: birth, startMicroseconds: 8)
        return .init(proxy: proxy, primary: primary, descendants: [primary])
    }
    private func chat(id: String = "owner-process-A", busy: Bool = false, live: Bool = true) -> RelaunchGuardChat {
        .init(id: id, label: "discarded caption", agent: "codex", busy: busy, live: live, pid: 100, willDetach: false)
    }
    func testRecordedBaselineHasAProductionReaderForRegisteredIdleOwner() {
        let store = RelaunchChatInventory.Store()
        store.publish([("stable-object", chat())])
        XCTAssertTrue(store.recordIdleBaseline(chatID: "owner-process-A", baseline: baseline()))
        XCTAssertEqual(store.idleBaseline(chatID: "owner-process-A"), baseline())
    }
    func testBusyUnregisteredOrChangedProcessCannotPublishOldBaseline() {
        let store = RelaunchChatInventory.Store()
        store.publish([("stable-object", chat(busy: true))])
        XCTAssertFalse(store.recordIdleBaseline(chatID: "owner-process-A", baseline: baseline()))
        store.update(key: "stable-object", chat: chat(id: "owner-process-B"))
        XCTAssertFalse(store.recordIdleBaseline(chatID: "owner-process-A", baseline: baseline()))
        XCTAssertFalse(store.recordIdleBaseline(chatID: "absent", baseline: baseline()))
        XCTAssertNil(store.idleBaseline(chatID: "owner-process-A"))
    }
    func testMembershipAndProcessLifetimeChangesPrunePriorCohort() {
        let store = RelaunchChatInventory.Store()
        store.publish([("stable-object", chat())])
        XCTAssertTrue(store.recordIdleBaseline(chatID: "owner-process-A", baseline: baseline()))
        store.update(key: "stable-object", chat: chat(id: "owner-process-B"))
        XCTAssertNil(store.idleBaseline(chatID: "owner-process-A"))
        XCTAssertTrue(store.recordIdleBaseline(chatID: "owner-process-B", baseline: baseline(birth: 2)))
        store.publish([])
        XCTAssertNil(store.idleBaseline(chatID: "owner-process-B"))
    }
}
