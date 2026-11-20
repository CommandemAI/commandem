import XCTest
@testable import CommandemMenuBar

final class ReviewDocTests: XCTestCase {
    private let now = BridgeFixtures.now
    private func sections(_ input: ReviewInput, _ scope: BridgeScope = .all) -> [ReviewSectionPlan] {
        ReviewPlan.plan(input: input, scope: scope, now: now)
    }
    private func text(_ input: ReviewInput) -> String {
        String(ReviewDoc.build(sections: sections(input), now: now).text.characters)
    }

    func testToDecideShowsOpenBranchesAndUnknownStatesSeparately() {
        // Fable spec (2026-11-19): only an open branch is to decide; a branch
        // whose state Go could not read is its own section, without Merge.
        let s = sections(BridgeFixtures.review)
        let toDecide = s.first { $0.section == .toDecide }
        XCTAssertEqual(toDecide?.rows.map(\.id), ["run-b1"])
        XCTAssertFalse(toDecide?.rows.contains { $0.id == "run-m1" } == true, "a merged branch is decided, not to decide")
        XCTAssertEqual(toDecide?.rows.first?.detail, "branch open")
        let unknown = s.first { $0.section == .branchUnknown }?.rows.first { $0.id == "run-b2" }
        XCTAssertNil(unknown?.branchState)
        XCTAssertEqual(unknown?.detail, "branch state unknown", "an absent branch_state is never shown as open")
        XCTAssertEqual(unknown?.actions.map(\.verb), [.diff, .reject, .debrief, .retry])
    }

    func testFailedWindowIsFortyEightHours() {
        var input = BridgeFixtures.review
        input.receipts.append(BridgeFixtures.receipt(id: "old", project: "Pathem", task: "old failure", reason: "error",
                                                     minutesAgo: 49 * 60)!)
        let failed = sections(input).first { $0.section == .failedOrStopped }
        XCTAssertEqual(failed?.rows.map(\.id), ["run-f1"])
        XCTAssertTrue(text(input).contains(ReviewPlan.windowNote))
    }

    func testMergeRejectAreLinkRunsAndKeepTheirConfirmFlag() {
        let row = sections(BridgeFixtures.review).first { $0.section == .toDecide }!.rows.first { $0.id == "run-b1" }!
        XCTAssertEqual(row.actions.map(\.verb), [.diff, .merge, .reject, .debrief, .retry])
        XCTAssertTrue(row.actions.first { $0.verb == .merge }!.confirm)
        XCTAssertTrue(row.actions.first { $0.verb == .reject }!.confirm)
        XCTAssertFalse(row.actions.first { $0.verb == .diff }!.confirm)
    }

    func testEmptyStateSentenceAndDecidedLine() {
        let t = text(BridgeFixtures.reviewEmpty)
        XCTAssertTrue(t.hasPrefix("Nothing to review."))
        XCTAssertTrue(t.contains("Runs from 7 days: 6 merged, 2 rejected, by run finish time"))
        XCTAssertEqual(ReviewPlan.emptyLine(lastDecided: "Pathem, merged yesterday"), "Nothing to review. Last decided: Pathem, merged yesterday.")
    }

    func testUnknownDecidedFactsReadUnknown() {
        XCTAssertEqual(ReviewPlan.decidedLine(ReviewDecided(period: "7 days", count: 5, merged: nil, rejected: nil, estimatedCostUSD: nil)),
                       "Runs from 7 days: merged unknown, rejected unknown, by run finish time")
        XCTAssertEqual(ReviewPlan.decidedLine(nil), "Runs from 7 days: not read yet.")
    }

    func testUnreadPullRequestsAreOneSentenceNotAnEmptyList() {
        var input = BridgeFixtures.review
        input.pullRequests = nil
        XCTAssertEqual(sections(input).first { $0.section == .pullRequests }?.line, "Pull requests: not read yet.")
    }

    func testProjectScopeKeepsOnlyThatProject() {
        for section in sections(BridgeFixtures.review, .project("Pathem")) {
            for row in section.rows { XCTAssertEqual(row.project, "Pathem") }
        }
    }

    func testFiftyKilobyteTaskAndByteBudgetStayCapped() {
        var input = BridgeFixtures.review
        input.receipts = input.receipts.map {
            BridgeFixtures.receipt(id: $0.run_id ?? "x", project: $0.project, task: String(repeating: "z", count: 50 * 1024),
                                   reason: $0.reason, branch: $0.branch, branchState: $0.branch_state)!
        }
        let d = ReviewDoc.build(sections: sections(input), now: now)
        XCTAssertLessThan(d.bytes, 8 * 1024)
        let big = ReviewDoc.build(sections: sections(BridgeFixtures.scaledReview(receipts: 5000)), now: now,
                                  expanded: [.toDecide])
        XCTAssertLessThanOrEqual(big.bytes, ReviewDoc.maxBytes)
        XCTAssertLessThanOrEqual(big.rowsShown, ReviewDoc.expandedRowCap)
    }

    func testReceiptDecodesBranchStateAndOrigin() throws {
        let r = BridgeFixtures.receipt(id: "r", project: "P", task: "t", reason: "done", branch: "b", branchState: "gone", origin: "service:x")
        XCTAssertEqual(r?.branch_state, "gone")
        XCTAssertEqual(r?.origin_signal, "service:x")
        let old = try JSONDecoder().decode(ReceiptJSON.self, from: Data(#"{"project":"P","task":"t","kind":"k","model":null,"reason":"done","turns":null,"cost_usd":null,"duration_s":null,"verify_fails":null,"run_id":null,"branch":null,"diff_stat":null,"finished_at":"2026-11-12T00:00:00Z"}"#.utf8))
        XCTAssertNil(old.branch_state, "an older CLI's receipt degrades to unknown")
    }

    func testRunAndSnapshotDecodeNewFields() throws {
        let run = try JSONDecoder().decode(AgentRunJSON.self, from: Data(#"{"run_id":"r","project":"P","task":"t","phase":"queued","model":null,"out_tokens":null,"started_at":null,"live":null,"node":"studio","origin_signal":"service:x"}"#.utf8))
        XCTAssertEqual(run.node, "studio"); XCTAssertEqual(run.origin_signal, "service:x")
        let old = try JSONDecoder().decode(AgentRunJSON.self, from: Data(#"{"run_id":"r","project":"P","task":"t","phase":"queued","model":null,"out_tokens":null,"started_at":null,"live":null}"#.utf8))
        XCTAssertNil(old.node)
        let snap = try JSONDecoder().decode(CommandemMonitor.Snapshot.self, from: Data(#"{"schema_version":1,"generation":"g","generated_at":"2026-11-12T00:00:00Z","bridge_schema":1,"signals":[],"sources":{}}"#.utf8))
        XCTAssertEqual(snap.bridgeSchema, 1)
        let oldSnap = try JSONDecoder().decode(CommandemMonitor.Snapshot.self, from: Data(#"{"schema_version":1,"generation":"g","generated_at":"2026-11-12T00:00:00Z","signals":[],"sources":{}}"#.utf8))
        XCTAssertNil(oldSnap.bridgeSchema)
    }
}
