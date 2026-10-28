import XCTest
@testable import CommandemMenuBar

/// Candidate-only pure harness policy controls; no App/window/CLI/file/provider.
@MainActor
final class LiveSnapshotOperationPolicyTests: XCTestCase {
    private enum Synthetic: Error { case failed }
    func testFailedStateReturnsAndLaterStateRunsButFinalVerdictStillFails() async {
        var ledger = LiveSnapshotStateLedger()
        var events: [String] = []
        await ledger.runState(.operationPlan) { events.append("first"); throw Synthetic.failed }
        await ledger.runState(.operationPlan) { events.append("later") }
        XCTAssertEqual(events, ["first", "later"])
        XCTAssertEqual(ledger.failedStates.map(\.rawValue), ["operation-plan"])
        XCTAssertTrue(ledger.mustFail(incompleteCount: 0, allowIncomplete: true),
                      "An opt-out for incomplete pixels must never erase a failed state")
    }
    func testHealthyStatesAndIncompleteOptOutHaveDistinctFinalVerdicts() async {
        var ledger = LiveSnapshotStateLedger()
        await ledger.runState(.operationPlan) { }
        XCTAssertFalse(ledger.mustFail(incompleteCount: 0, allowIncomplete: false))
        XCTAssertTrue(ledger.mustFail(incompleteCount: 1, allowIncomplete: false))
        XCTAssertFalse(ledger.mustFail(incompleteCount: 1, allowIncomplete: true))
    }
    func testPlannedAndReportedRefusalAreBothKnownPreviewStates() {
        XCTAssertEqual(LiveSnapshotOperationResponse.classify(
            status: ["Preview only. No draft has been saved."], issue: []), .planned)
        XCTAssertEqual(LiveSnapshotOperationResponse.classify(
            status: ["The preview is unavailable. Review the cause before trying again."],
            issue: ["Preview could not be confirmed. Commandem reported:\nSynthetic stale-gate refusal. No Save draft was requested."]), .refused)
    }
    func testTransportTimeoutTakesPriorityOverReportedDiagnosticPrefix() {
        XCTAssertEqual(LiveSnapshotOperationResponse.classify(
            status: ["The preview is unavailable. Review the cause before trying again."],
            issue: ["Preview could not be confirmed. Commandem reported:\nSubprocess exceeded its capture timeout. No Save draft was requested."]), .transportFailure)
    }
    func testMissingOrUnknownDiagnosticCannotBecomeReportedRefusal() {
        let status = ["The preview is unavailable. Review the cause before trying again."]
        for issue in [[], ["The CLI preview reply is unavailable or incompatible."],
                      ["Preview was interrupted."],
                      ["Preview could not be confirmed. Commandem reported:"],
                      ["Preview could not be confirmed. Commandem reported: No Save draft was requested."]] {
            XCTAssertEqual(LiveSnapshotOperationResponse.classify(status: status, issue: issue), .unknown)
        }
        XCTAssertEqual(LiveSnapshotOperationResponse.classify(status: ["Reading a fresh preview. Nothing is being saved."], issue: []), .waiting)
    }
}
