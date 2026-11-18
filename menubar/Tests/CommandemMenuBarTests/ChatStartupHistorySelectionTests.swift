import XCTest
@testable import CommandemMenuBar

/// The owner's "blank tab after relaunch": a tab selected later, with a
/// recorded session but nothing loaded and no turn of its own, must load history
/// whether or not its proxy has started.
final class ChatStartupHistorySelectionTests: XCTestCase {
    private let session = "460b93dd-0000-4000-8000-000000000003"
    private func decide(messages: Bool = false, saved: Bool = false, session: String? = "460b93dd-0000-4000-8000-000000000003",
                        attempted: Bool = false, observed: Bool = false) -> ChatStartupHistory.SelectionDecision {
        ChatStartupHistory.selectionDecision(hasMessages: messages, hasSavedHistory: saved, recordedSession: session,
                                             alreadyAttempted: attempted, observedTurn: observed)
    }

    func testSelectedLaterTabWithARecordedSessionLoads() {
        let d = decide()
        XCTAssertEqual(d.action, .load(session: session))
        XCTAssertEqual(d.reason, "empty_with_recorded_session")
    }

    /// Started on selection, or reattached at relaunch, with "no observed turn yet": the
    /// proxy's state does not matter, only that nothing shows and no turn was observed.
    func testAStartedOrReattachedProxyWithNoObservedTurnStillLoads() {
        XCTAssertEqual(ChatStartupHistory.selectionAction(hasMessages: false, hasSavedHistory: false,
            recordedSession: session, alreadyAttempted: false, observedTurn: false), .load(session: session))
    }

    func testAChatThatObservedATurnDoesNotLoad() {
        XCTAssertEqual(decide(observed: true).action, .none)
        XCTAssertEqual(decide(observed: true).reason, "observed_turn")
    }

    func testEverySkipNamesItsReason() {
        XCTAssertEqual(decide(messages: true).reason, "has_messages")
        XCTAssertEqual(decide(saved: true).reason, "has_saved_history")
        XCTAssertEqual(decide(attempted: true).reason, "already_attempted")
        XCTAssertEqual(decide(session: nil).reason, "no_recorded_session")
        XCTAssertEqual(decide(session: "").reason, "no_recorded_session")
        XCTAssertEqual(decide(session: "@latest").reason, "pointer_not_session")
        XCTAssertEqual(decide(session: "bad\0id").reason, "invalid_session")
        for d in [decide(messages: true), decide(saved: true), decide(attempted: true), decide(session: nil),
                  decide(session: "@latest")] { XCTAssertEqual(d.action, .none) }
    }

    // MARK: appearing the same tab many times (render-path rule)

    func testRepeatedAppearsReadThePreferenceOnceAndTraceOnce() {
        var gate = SelectionHistoryGate()
        var reads = 0, traces = 0
        for _ in 0..<25 {
            let out = gate.evaluate(hasMessages: false, hasSavedHistory: false, observedTurn: true,
                                    readRecorded: { reads += 1; return self.session })
            if out.shouldTrace { traces += 1 }
        }
        XCTAssertLessThanOrEqual(reads, 1, "no preference read after the first appear")
        XCTAssertEqual(traces, 1, "one skip trace per tab, not one per appear")
    }

    func testAFiredLoadTracesOnceAndNeverFiresTwice() {
        var gate = SelectionHistoryGate()
        var reads = 0, traces = 0, fired = 0
        for _ in 0..<25 {
            let out = gate.evaluate(hasMessages: false, hasSavedHistory: false, observedTurn: false,
                                    readRecorded: { reads += 1; return self.session })
            if out.shouldTrace { traces += 1 }
            if case .load = out.decision.action { fired += 1 }
        }
        XCTAssertEqual(fired, 1)
        XCTAssertEqual(traces, 1)
        XCTAssertLessThanOrEqual(reads, 1)
    }

    func testATabThatAlreadyShowsRowsNeverReadsPreferencesOrTraces() {
        var gate = SelectionHistoryGate()
        var reads = 0, traces = 0
        for _ in 0..<25 {
            if gate.evaluate(hasMessages: true, hasSavedHistory: false, observedTurn: false,
                             readRecorded: { reads += 1; return self.session }).shouldTrace { traces += 1 }
        }
        XCTAssertEqual(reads, 0)
        XCTAssertEqual(traces, 0)
    }

    func testANewObservedTurnAfterASkipStillDoesNotLoadOrRetrace() {
        var gate = SelectionHistoryGate()
        var reads = 0
        _ = gate.evaluate(hasMessages: false, hasSavedHistory: false, observedTurn: true, readRecorded: { reads += 1; return self.session })
        let later = gate.evaluate(hasMessages: false, hasSavedHistory: false, observedTurn: false, readRecorded: { reads += 1; return self.session })
        XCTAssertLessThanOrEqual(reads, 1)
        XCTAssertFalse(later.shouldTrace)
    }
}
