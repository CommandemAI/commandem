import XCTest
@testable import CommandemMenuBar

/// Run Reports, Replay and Context as main-window panes: the read-honesty and
/// load-ordering rules that do not need a window.
final class RunPanesTests: XCTestCase {
    private func result(_ output: String, stderr: String = "", code: Int32 = 0) -> CommandemExec.Result {
        CommandemExec.Result(ok: code == 0, output: output, stderr: stderr, exitCode: code)
    }

    private let goodReceipts = #"{"receipts":[],"economics":{"runs":0,"cost_usd":0,"cost_reported_runs":0,"cost_unknown_runs":0,"turns":0,"input_tokens":0,"output_tokens":0,"token_reported_runs":0,"token_unknown_runs":0,"duration_s":0,"completed":0,"verify_fails":0,"quota_exhausted":0}}"#

    func testAnEmptyButSuccessfulReadIsNotAnError() {
        let p = ReceiptsLoad.parse(receipts: result(goodReceipts), groups: result("garbage"))
        XCTAssertEqual(p.receipts?.count, 0)
        XCTAssertNil(p.error)
        XCTAssertNil(p.groups, "a failed breakdown read alone is not fatal")
    }

    func testAFailedReadSaysSoInsteadOfReadingEmpty() {
        let timeout = ReceiptsLoad.parse(
            receipts: result("", stderr: "Subprocess exceeded its capture timeout.", code: -1),
            groups: result(""))
        XCTAssertNil(timeout.receipts, "no receipts value: the view must not show 'No receipts yet.'")
        XCTAssertEqual(timeout.error, "The read timed out after 30 seconds.")

        let crash = ReceiptsLoad.parse(receipts: result("", stderr: "commandem: boom\nsecond line", code: 1),
                                       groups: result(""))
        XCTAssertNil(crash.receipts)
        XCTAssertEqual(crash.error, "commandem: boom")

        let silent = ReceiptsLoad.parse(receipts: result("", code: 3), groups: result(""))
        XCTAssertEqual(silent.error, "The reader returned nothing (exit 3).")
    }

    func testFixtureReadsDecodeToTheShapeTheViewConsumes() {
        let p = RunPaneFixture.parsed
        XCTAssertEqual(p.receipts?.count, 12)
        XCTAssertNil(p.error)
        XCTAssertNotNil(RunPaneFixture.failed.error)
        XCTAssertNil(RunPaneFixture.failed.receipts)
    }

    @MainActor
    func testOnlyTheNewestLoadMayWriteAndClosingInvalidatesAll() {
        let gate = PaneLoadGate()
        let first = gate.begin()
        let second = gate.begin()
        XCTAssertFalse(gate.isCurrent(first), "an older load finishing late must not write")
        XCTAssertTrue(gate.isCurrent(second))
        gate.invalidate()
        XCTAssertFalse(gate.isCurrent(second), "closing the pane invalidates in-flight loads")
    }

    func testEmptyStateWordingForAFocusedRunIsUnchanged() {
        let e = ReceiptsView.emptyState(filter: "r-1", focusedRun: true, anyReceipts: false)
        XCTAssertEqual(e.title, "No receipt for run r-1 yet.")
        XCTAssertEqual(ReceiptsView.emptyState(filter: "", focusedRun: false, anyReceipts: false).title, "No receipts yet.")
    }
}
