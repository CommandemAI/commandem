import XCTest
@testable import CommandemMenuBar

/// The owner's "blank tab after relaunch": a tab selected later, with a
/// recorded session but nothing loaded, must produce a load action.
final class ChatStartupHistorySelectionTests: XCTestCase {
    private func action(messages: Bool = false, started: Bool = false, running: Bool = false,
                        saved: Bool = false, session: String? = "460b93dd-0000-4000-8000-000000000003",
                        attempted: Bool = false) -> ChatStartupHistory.SelectionAction {
        ChatStartupHistory.selectionAction(hasMessages: messages, everStarted: started, isRunning: running,
                                           hasSavedHistory: saved, recordedSession: session, alreadyAttempted: attempted)
    }

    func testSelectedLaterTabWithARecordedSessionLoads() {
        XCTAssertEqual(action(), .load(session: "460b93dd-0000-4000-8000-000000000003"))
    }

    func testNothingToLoadWhenHistoryOrSessionStateRules() {
        XCTAssertEqual(action(messages: true), .none, "already has rows")
        XCTAssertEqual(action(started: true), .none, "the live start owns history")
        XCTAssertEqual(action(running: true), .none)
        XCTAssertEqual(action(saved: true), .none, "launch already loaded it")
        XCTAssertEqual(action(attempted: true), .none, "one attempt per chat")
        XCTAssertEqual(action(session: nil), .none, "no recorded session")
        XCTAssertEqual(action(session: ""), .none)
        XCTAssertEqual(action(session: "@latest"), .none, "a pointer, not a session")
    }
}
