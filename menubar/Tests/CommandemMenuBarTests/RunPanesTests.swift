import XCTest
@testable import CommandemMenuBar

/// Run Reports, Replay and Context as main-window panes: the read-honesty and
/// load-ordering rules that do not need a window.
final class RunPanesTests: XCTestCase {
    private func result(_ output: String, stderr: String = "", code: Int32 = 0) -> CommandemExec.Result {
        CommandemExec.Result(ok: code == 0, output: output, stderr: stderr, exitCode: code)
    }

    private let goodReceipts = #"{"receipts":[],"economics":{"runs":0,"cost_usd":0,"cost_reported_runs":0,"cost_unknown_runs":0,"turns":0,"input_tokens":0,"output_tokens":0,"token_reported_runs":0,"token_unknown_runs":0,"duration_s":0,"completed":0,"verify_fails":0,"quota_exhausted":0}}"#

    func testEmptyReportSearchNamesTheQueryEvenWhenThereAreNoReports() {
        for anyReceipts in [false, true] {
            let state = ReceiptsView.emptyState(filter: "no-match", focusedRun: false, anyReceipts: anyReceipts)
            XCTAssertEqual(state.title, #"No run reports match "no-match"."#)
        }
    }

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
        let gate = LoadGate()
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

    // MARK: review fixes (commit after 0a840f0db)

    func testABareReplayOrContextCommandNeverBlanksAnOpenPane() {
        // Replay open on r1, a bare command arrives: keep r1 (was: assigned nil, blank pane).
        XCTAssertEqual(WorkPane.resolveRunInput(pending: nil, current: "r1", alreadyOpen: true), "r1")
        // Closed pane, nothing named: nothing to open (the window says so).
        XCTAssertNil(WorkPane.resolveRunInput(pending: nil, current: "stale", alreadyOpen: false))
        // A named run always wins; an empty name is not a run.
        XCTAssertEqual(WorkPane.resolveRunInput(pending: "r2", current: "r1", alreadyOpen: true), "r2")
        XCTAssertEqual(WorkPane.resolveRunInput(pending: "", current: "r1", alreadyOpen: true), "r1")
        XCTAssertNil(WorkPane.resolveRunInput(pending: "", current: nil, alreadyOpen: true))
    }

    func testACommandWithNoRunSaysSo() {
        XCTAssertEqual(WorkPane.replay.missingInputMessage, "Name a run to replay.")
        XCTAssertFalse(WorkPane.context.missingInputMessage.isEmpty)
        let w = try? String(contentsOf: URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/CommandemWindow.swift"), encoding: .utf8)
        XCTAssertTrue(w?.contains("model.flash(pane.missingInputMessage); return false") == true)
    }

    func testAPeriodChangeClearsRowsSoAFailedReadCannotShowTheOldPeriod() {
        var data = ReceiptsPaneData()
        data.apply(RunPaneFixture.parsed)
        XCTAssertEqual(data.receipts.count, 12)
        // Same period, failed refresh: old rows stay, with the reason.
        var stale = data
        stale.apply(RunPaneFixture.failed)
        XCTAssertEqual(stale.receipts.count, 12)
        XCTAssertNotNil(stale.error)
        // New period, then a failed read: nothing from the previous period.
        data.periodChanged()
        data.apply(RunPaneFixture.failed)
        XCTAssertTrue(data.receipts.isEmpty)
        XCTAssertNil(data.economics)
        XCTAssertTrue(data.groups.isEmpty)
        XCTAssertNotNil(data.error)
    }

    func testTheDebriefOpensOnlyWhenTheWindowIsUpAndNoOtherSheetIs() {
        typealias P = DebriefOpenPlan
        XCTAssertEqual(P.step(windowReady: true, sheetUp: false, waited: 0), .present, "no fixed delay")
        XCTAssertEqual(P.step(windowReady: false, sheetUp: false, waited: 0), .wait(announce: false))
        XCTAssertEqual(P.step(windowReady: true, sheetUp: true, waited: 0.1), .wait(announce: false))
        XCTAssertEqual(P.step(windowReady: true, sheetUp: true, waited: 0.6), .wait(announce: true),
                       "a sheet that stays up is announced, not silently waited on")
        XCTAssertEqual(P.step(windowReady: true, sheetUp: true, waited: 120), .giveUp)
        XCTAssertEqual(P.step(windowReady: true, sheetUp: false, waited: 120), .giveUp)
    }

    func testRunReportsHoldsItsPaneWhileADebriefIsPendingThroughTheHelperGuard() throws {
        let t = try String(contentsOf: URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/ReceiptsView.swift"), encoding: .utf8)
        XCTAssertTrue(t.contains("paneHost?.hasUnsavedWork = { debriefPending || debriefRunID != nil }"))
        XCTAssertFalse(t.contains("250_000_000"), "the fixed 250 ms sleep is gone")
        XCTAssertFalse(t.contains("PaneLoadGate"))
    }

    func testAllIsLabelledForWhatItReturns() {
        XCTAssertEqual(ReceiptReportPeriod.all.title, "Recent 20")
        XCTAssertNil(ReceiptReportPeriod.all.cliValue)
        XCTAssertEqual(ReceiptReportPeriod.all.summaryTitle, "All-time")
        XCTAssertEqual(ReceiptReportPeriod.sevenDays.summaryTitle, "7d")
    }
}
