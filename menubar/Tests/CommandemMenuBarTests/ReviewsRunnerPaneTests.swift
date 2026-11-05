import XCTest
@testable import CommandemMenuBar

/// Honesty and survival rules for the Reviews and Runner work panes.
final class ReviewsRunnerPaneTests: XCTestCase {
    private func source(_ name: String) throws -> String {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/\(name)")
        return try String(contentsOf: url, encoding: .utf8)
    }

    // MARK: Reviews list honesty

    func testAFailedLoadIsFailedNeverAnEmptyList() {
        let failed = CommandemReviews.outcome(ok: false, output: "", detail: "gh: not logged in")
        XCTAssertEqual(failed, .failed("gh: not logged in"))
        if case .loaded = CommandemReviews.outcome(ok: false, output: "{\"reviews\":[]}", detail: "") {
            XCTFail("a non-zero exit must not read as an empty list")
        }
        XCTAssertEqual(CommandemReviews.outcome(ok: false, output: "", detail: "  "),
                       .failed("The review list command failed."))
    }

    func testMalformedOrKeylessOutputFailsAndEmptyIsLoaded() {
        func isFailed(_ o: CommandemReviews.ListOutcome) -> Bool { if case .failed = o { return true }; return false }
        XCTAssertTrue(isFailed(CommandemReviews.outcome(ok: true, output: "not json", detail: "")))
        XCTAssertTrue(isFailed(CommandemReviews.outcome(ok: true, output: "{}", detail: "")), "missing key is a contract error")
        XCTAssertEqual(CommandemReviews.outcome(ok: true, output: "{\"reviews\":[],\"total\":0}", detail: ""), .loaded([]))
        XCTAssertEqual(CommandemReviews.outcome(ok: true, output: "{\"reviews\":null}", detail: ""), .loaded([]))
        let one = #"{"reviews":[{"project":"api","working_dir":"/x","number":7,"title":"t","url":"u","author":"a","age":"1d","base_ref_name":"main","head_ref_name":"f"}],"total":1}"#
        guard case .loaded(let prs) = CommandemReviews.outcome(ok: true, output: one, detail: "") else { return XCTFail("decodes") }
        XCTAssertEqual(prs.map(\.id), ["api#7"])
    }

    func testOnlyTheNewestLoadGenerationMayPublish() {
        let c = LoadCounter()
        let first = c.next(), second = c.next()
        XCTAssertFalse(c.isCurrent(first), "a slow older load must not overwrite a newer one")
        XCTAssertTrue(c.isCurrent(second))
    }

    func testListTimeoutIsBoundedAndPassedToCapture() throws {
        XCTAssertGreaterThan(CommandemReviews.listTimeout, 0)
        XCTAssertLessThanOrEqual(CommandemReviews.listTimeout, 180)
        let t = try source("CommandemReviews.swift")
        XCTAssertTrue(t.contains(#"["reviews", "--json"], timeout: timeout)"#))
    }

    // MARK: Reviews state survives the pane

    @MainActor
    func testCommentAndPaidResultSurviveAPaneClose() async {
        let s = ReviewsSession()
        s.setComment("needs a test", for: "api#7")
        s.startAIReview(id: "api#7") { ["finding one", "finding two"] }
        XCTAssertTrue(s.loadingIDs.contains("api#7"), "loading is visible immediately")
        s.startAIReview(id: "api#7") { XCTFail("a second paid run must not start while one is running"); return [] }
        for _ in 0..<200 where s.loadingIDs.contains("api#7") { await Task.yield() }
        // A re-opened pane builds new rows that read the same session.
        XCTAssertEqual(s.comment(for: "api#7"), "needs a test")
        XCTAssertEqual(s.results["api#7"]?.findings, ["finding one", "finding two"])
        XCTAssertTrue(s.loadingIDs.isEmpty)
        s.setComment("", for: "api#7")
        XCTAssertEqual(s.comment(for: "api#7"), "")
    }

    @MainActor
    func testPruneKeepsTypedCommentsAndPaidResultsWhenAPRIsAbsentFromOneList() async {
        let s = ReviewsSession()
        s.setComment("c", for: "gone#1")
        s.startAIReview(id: "gone#1") { ["paid"] }
        for _ in 0..<200 where s.loadingIDs.contains("gone#1") { await Task.yield() }
        // A short (partial but successful) list from the CLI's per-project fan-out
        // must not destroy typed work: absence is not proof the PR closed.
        s.prune(keeping: ["other#2"])
        XCTAssertEqual(s.comment(for: "gone#1"), "c", "a typed comment survives one short list")
        XCTAssertNotNil(s.results["gone#1"], "a short list from the CLI must not discard paid work")
        // A PR that stays absent past the retention window is expired, comment and result.
        let later = Date().addingTimeInterval(14 * 86400 + 60)
        s.prune(keeping: ["other#2"], now: later)
        XCTAssertEqual(s.comment(for: "gone#1"), "", "expired by rule after two weeks absent")
        XCTAssertNil(s.results["gone#1"])
    }

    @MainActor
    func testAPRThatReappearsKeepsItsCommentAndTheOwnerCanStillDiscardIt() {
        let s = ReviewsSession()
        s.setComment("draft", for: "api#7")
        s.prune(keeping: ["other#2"])
        s.prune(keeping: ["api#7"])
        XCTAssertEqual(s.comment(for: "api#7"), "draft")
        s.setComment("", for: "api#7")
        XCTAssertEqual(s.comment(for: "api#7"), "", "clearing the field is the owner's discard")
    }

    // MARK: Reviews focus without a remount

    func testReviewsFocusExpandsInPlaceAndNeverReKeys() throws {
        let d = try source("ReviewsDialog.swift")
        XCTAssertTrue(d.contains(".onChange(of: initialReviewID)"))
        let w = try source("CommandemWindow.swift")
        XCTAssertFalse(w.contains(".id(initialReviewID"), "re-keying remounts the pane and restarts the gh fan-out")
        XCTAssertFalse(d.contains(".id(initialReviewID"))
        // The focus is cleared once applied so the 20s poll cannot re-expand a collapsed row.
        XCTAssertTrue(d.contains("wantedFocus = nil"))
        XCTAssertTrue(d.contains("Couldn't load PRs"))
        XCTAssertTrue(d.contains("CommandemReviews.listOutcome"))
    }

    func testReviewsHasNoDiscardPromptButFlagsARunningReviewOnItsRowAndRebuildsOnFocus() throws {
        let d = try source("ReviewsDialog.swift")
        XCTAssertFalse(d.contains("hasUnsavedWork ="), "work survives a close, so a discard prompt would be false")
        XCTAssertTrue(d.contains("AI review running") && d.contains("AI review ready"),
                      "a review still running (or finished) after a close is visible on the collapsed row")
        let w = try source("CommandemWindow.swift")
        XCTAssertTrue(w.contains(#"case .reviews: return "\(pane.rawValue)|\(initialReviewID ?? "")""#),
                      "a new focus must change the chrome's contentKey or the pane would not rebuild")
    }

    // MARK: Runner

    func testAutoExecuteStartAndInstallConfirmButPlanOnlyDoesNot() throws {
        XCTAssertNil(RunnerPanelView.confirmation(for: .start, autoExecute: false))
        XCTAssertNil(RunnerPanelView.confirmation(for: .install, autoExecute: false))
        let start = try XCTUnwrap(RunnerPanelView.confirmation(for: .start, autoExecute: true))
        let install = try XCTUnwrap(RunnerPanelView.confirmation(for: .install, autoExecute: true))
        XCTAssertTrue(start.message.contains("write permission"))
        XCTAssertTrue(install.message.contains("launchd") && install.message.contains("--uninstall"))
        XCTAssertNotEqual(start, install)
    }

    func testConfirmationDoesNotChangeTheArgv() {
        let start = RunnerPanelView.startArguments(workers: 3, autoExecute: true, budgetRuns: "10",
                                                   maxBudget: "", detached: true)
        XCTAssertEqual(start, ["runner", "--workers", "3", "--auto-execute", "--budget-runs", "10", "--detach", "--yes"])
        XCTAssertEqual(RunnerPanelView.installArguments(workers: 3, autoExecute: true),
                       ["runner", "--install", "--workers", "3", "--auto-execute"])
    }

    func testRunnerObservationNeverClaimsALoopItCannotSee() {
        let json = #"{"runs":[{"phase":"executing","pid":111},{"phase":"planning","pid":222},{"phase":"executing"},{"phase":"queued"},{"phase":"awaiting-approval"},{"phase":"done","pid":111}]}"#
        let o = RunnerPanelView.observe(ok: true, output: json, detail: "", pidAlive: { $0 == 111 })
        XCTAssertEqual(o.liveWorkers, 1)
        XCTAssertEqual(o.staleInFlight, 2)
        XCTAssertEqual(o.queued, 1)
        XCTAssertEqual(o.awaiting, 1)
        XCTAssertTrue(o.lines.joined().contains("not recorded by queue or status"))
        XCTAssertFalse(o.lines.joined().lowercased().contains("runner is running"))
        let bad = RunnerPanelView.observe(ok: false, output: "", detail: "boom")
        XCTAssertEqual(bad.unreadable, "boom")
        XCTAssertEqual(bad.lines, ["Queue unreadable: boom"])
        XCTAssertNotNil(RunnerPanelView.observe(ok: true, output: "garbage", detail: "").unreadable)
    }

    // MARK: Automations probe

    func testAutomationsPaneUsesANarrowerListAndKeepsButtonLabelsWhole() throws {
        let a = try source("AutomationsView.swift")
        XCTAssertTrue(a.contains(".frame(width: inPane ? 200 : 250)"))
        XCTAssertTrue(a.contains("}.fixedSize()"), "the action buttons must not truncate")
        XCTAssertTrue(a.contains("VStack(alignment: .leading, spacing: 8) { titleBlock; actionButtons }"))
    }

    func testAutomationsScrollsSidewaysOnlyOnTheToolbarRow() throws {
        let a = try source("AutomationsView.swift")
        XCTAssertFalse(a.contains("automationsRow(index).paneHorizontallyScrollable"), "no nested scroll around the body")
        XCTAssertTrue(a.contains(".paneHorizontallyScrollable(minWidth: 520, enabled: inPane, showsIndicators: false)"))
    }
}
