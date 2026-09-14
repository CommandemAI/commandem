import XCTest

@testable import CommandemMenuBar

final class SecondaryPaneRestoreDecisionTests: XCTestCase {
    private func decide(pinned: String = "alpha", primary: String? = "alpha",
                        exists: Bool = true, defaultPane: String = "roadmap",
                        chat: Bool = false) -> SecondaryPaneRestoreDecision.Action {
        SecondaryPaneRestoreDecision.decide(
            pinnedProject: pinned, primaryProject: primary,
            projectExists: exists, defaultSecondPane: defaultPane,
            savedSecondaryIsChat: chat)
    }

    func testSameProjectChatRestoresFollowingSelection() {
        XCTAssertEqual(decide(chat: true), .restoreFollowingSelection)
    }

    func testSameProjectNonChatIsDiscardedOutsideManualMode() {
        XCTAssertEqual(decide(), .discard)
        XCTAssertEqual(decide(chat: false), .discard)
    }

    func testCrossProjectPaneRestoresPinnedRegardlessOfTab() {
        XCTAssertEqual(decide(pinned: "beta", chat: false), .restorePinned)
        XCTAssertEqual(decide(pinned: "beta", chat: true), .restorePinned)
    }

    func testManualModePreservesSameProjectNonChatPane() {
        XCTAssertEqual(decide(defaultPane: "none"), .restoreFollowingSelection)
    }

    func testRemovedProjectIsAlwaysDiscarded() {
        XCTAssertEqual(decide(pinned: "beta", exists: false, chat: true), .discard)
    }
}
