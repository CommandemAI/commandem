import XCTest
@testable import CommandemMenuBar

/// The Review dashboard (Mission m-fd46e6ce, Fable's spec 2026-11-19): tiles
/// from the receipts Review already loads, Verified only from Go's
/// trust_state, open branches as cards, everything else in one document.
final class ReviewDashboardTests: XCTestCase {
    private let now = BridgeFixtures.now

    private func receipt(_ id: String, reason: String = "done", branch: String? = "agent/x", state: String? = "open",
                         trustState: String? = "declared_done", outcome: String? = nil, minutesAgo: Int = 60) -> ReceiptJSON {
        var r = BridgeFixtures.receipt(id: id, project: "P", task: "task \(id)", reason: reason, branch: branch, branchState: state,
                                       minutesAgo: minutesAgo, trust: trustState == "verified" ? "verified" : "unverified",
                                       trustState: trustState, trustLabel: trustState)!
        if let outcome { r.verdict?.outcome = outcome }
        return r
    }

    private func derive(_ receipts: [ReceiptJSON], prs: [CommandemReviews.PR]? = [], prError: String? = nil) -> ReviewDerived {
        var input = ReviewInput(receipts: receipts, pullRequests: prs, decided: nil)
        input.pullRequestError = prError
        return ReviewDashboard.derive(input: input, scope: .all, now: now)
    }

    func testAGateRejectedRunWithoutABranchCountsAsFailed() {
        let d = derive([receipt("g1", reason: "gate-rejected", branch: nil, state: nil)])
        XCTAssertEqual(d.counts.failed, 1)
        XCTAssertEqual(BridgeDashboardTestsSupport.value("failed", ReviewDashboard.tiles(d.counts, now: now)), "1")
    }

    func testAnUnreadableBranchIsNotToDecideAndHasNoMerge() {
        let d = derive([receipt("u1", state: nil), receipt("o1")])
        XCTAssertEqual(d.counts.toDecide, 1)
        XCTAssertEqual(d.counts.unreadable, 1)
        XCTAssertEqual(d.cards.map(\.id), ["o1"])
        let unknown = d.sections.first { $0.section == .branchUnknown }
        XCTAssertEqual(unknown?.rows.map(\.id), ["u1"])
        XCTAssertFalse(unknown?.rows.first?.actions.contains { $0.verb == .merge } ?? true, "no Merge on an unread branch")
        XCTAssertTrue(unknown?.rows.first?.actions.contains { $0.verb == .reject } ?? false)
    }

    func testVerifiedComesOnlyFromTrustState() {
        let d = derive([receipt("a", reason: "verified", trustState: "check_passed_unproven"),
                        receipt("b", reason: "done", trustState: "declared_done", outcome: "verified")])
        XCTAssertEqual(d.counts.verified, 0, "reason verified and outcome verified never count")
        XCTAssertEqual(d.counts.passedUnproven, 1)
        XCTAssertEqual(d.counts.notChecked, 1)
        XCTAssertEqual(BridgeDashboardTestsSupport.value("verified", ReviewDashboard.tiles(d.counts, now: now)), "0 of 2")
        let real = derive([receipt("v", trustState: "verified")])
        XCTAssertEqual(real.counts.verified, 1)
        XCTAssertEqual(ReviewDashboard.tiles(real.counts, now: now).first { $0.id == "verified" }?.tone, .good)
    }

    func testAPullRequestFailureReadsCouldNotRead() {
        let d = derive([], prs: nil, prError: "gh: authentication required")
        XCTAssertNil(d.counts.pullRequests)
        let tile = ReviewDashboard.tiles(d.counts, now: now).first { $0.id == "pullRequests" }
        XCTAssertEqual(tile?.value, "Could not read")
        XCTAssertTrue(String(d.document.text.characters).contains("could not read"))
        XCTAssertEqual(BridgeDashboardTestsSupport.value("pullRequests", ReviewDashboard.tiles(derive([], prs: nil).counts, now: now)),
                       "Not read")
    }

    func testAMissingGHCLIIsNamedNotCalledUnreadable() {
        let d = derive([], prs: nil, prError: "commandem: GitHub CLI (gh) is not installed. Install it: https://cli.github.com/")
        let tile = ReviewDashboard.tiles(d.counts, now: now).first { $0.id == "pullRequests" }
        XCTAssertEqual(tile?.value, "Not set up")
        XCTAssertEqual(tile?.detail, "GitHub CLI (gh) is not installed")
        XCTAssertTrue(tile?.help?.contains("brew install gh") == true)
        let text = String(d.document.text.characters)
        XCTAssertTrue(text.contains("GitHub CLI (gh) is not installed"))
        XCTAssertTrue(text.contains("brew install gh"))
        XCTAssertFalse(text.contains("could not read"))
    }

    func testCardsAreCappedAtSixAndTheRestContinueInTheDocument() {
        let d = ReviewDashboard.derive(input: BridgeFixtures.reviewDashboardCrowded, scope: .all, now: now)
        XCTAssertEqual(d.cards.count, ReviewDashboard.cardCap)
        XCTAssertEqual(d.hiddenCards, 34)
        XCTAssertEqual(d.sections.first { $0.section == .toDecide }?.total, 34)
        XCTAssertTrue(String(d.document.text.characters).contains("To decide (34)"))
    }

    func testCardOrderIsByTrustTierThenNewest() {
        let d = derive([receipt("rest-old", trustState: "declared_done", minutesAgo: 300),
                        receipt("failed", trustState: "failed", minutesAgo: 5),
                        receipt("unproven", trustState: "check_passed_unproven", minutesAgo: 200),
                        receipt("verified", trustState: "verified", minutesAgo: 400),
                        receipt("rest-new", trustState: "declared_done", minutesAgo: 10)])
        XCTAssertEqual(d.cards.map(\.id), ["verified", "unproven", "rest-new", "rest-old", "failed"])
    }

    func testEmptyStateNamesTheLastDecisionWithoutATime() {
        let d = ReviewDashboard.derive(input: BridgeFixtures.reviewDashboardEmpty, scope: .all, now: now)
        XCTAssertEqual(d.emptyLine, "Nothing to decide. Last decided: Commandem (merged).")
        XCTAssertTrue(d.cards.isEmpty)
    }

    func testTileFilterNarrowsTheDocument() {
        XCTAssertEqual(ReviewDashboard.toggled(nil, tile: "failed"), .failed)
        XCTAssertNil(ReviewDashboard.toggled(.failed, tile: "failed"))
        XCTAssertEqual(ReviewDashboard.toggled(.failed, tile: "verified"), .failed, "Verified does not filter")
        let input = BridgeFixtures.reviewUnknownBranches
        let d = ReviewDashboard.derive(input: input, scope: .all, now: now, filter: .failed)
        XCTAssertEqual(d.sections.map(\.section), [.failedOrStopped])
    }

    /// Audit 2026-12-02 (Mac Review): a tile filter whose section is empty left a
    /// blank pane under the tiles. Each such filter now says why it is empty.
    func testAFilterWithNothingToShowSaysSoInsteadOfGoingBlank() {
        let input = ReviewInput(receipts: [receipt("o1")], pullRequests: [], decided: nil)
        let failed = ReviewDashboard.derive(input: input, scope: .all, now: now, filter: .failed)
        XCTAssertTrue(failed.document.text.characters.isEmpty)
        XCTAssertEqual(failed.filteredEmptyLine, "Nothing failed or stopped in the last 48 hours.")
        let prs = ReviewDashboard.derive(input: input, scope: .all, now: now, filter: .pullRequests)
        XCTAssertEqual(prs.filteredEmptyLine, "No open pull requests.")
        // Unfiltered, or a filter that has content, adds no extra line.
        XCTAssertNil(ReviewDashboard.derive(input: input, scope: .all, now: now).filteredEmptyLine)
        let withFailure = ReviewInput(receipts: [receipt("g1", reason: "gate-rejected", branch: nil, state: nil)],
                                      pullRequests: [], decided: nil)
        XCTAssertNil(ReviewDashboard.derive(input: withFailure, scope: .all, now: now, filter: .failed).filteredEmptyLine)
    }

    /// The same blank-pane trap on the to-decide list: open none but unreadable
    /// branches exist, and "Nothing to decide." alone reads as zero (unknown is never zero).
    func testNothingToDecideNamesUnreadableBranches() {
        let d = derive([receipt("u1", state: nil), receipt("u2", state: nil)])
        XCTAssertEqual(d.emptyLine, "Nothing to decide. 2 branches could not be read; they are listed below without Merge.")
        XCTAssertEqual(derive([receipt("u1", state: nil)]).emptyLine,
                       "Nothing to decide. 1 branch could not be read; it is listed below without Merge.")
    }

    func testCardCarriesEndedWordKnownByAndAgentNote() {
        let d = ReviewDashboard.derive(input: BridgeFixtures.reviewDashboard, scope: .all, now: now)
        let blocked = d.cards.first { $0.id == "rv-3" }
        XCTAssertEqual(blocked?.ended, "agent stopped, blocked")
        XCTAssertEqual(blocked?.agentSays, "the signing secret is not configured here, so the check cannot run")
        let done = d.cards.first { $0.id == "rv-1" }
        XCTAssertEqual(done?.ended, "agent reported done")
        XCTAssertEqual(done?.knownBy, "the agent reported done; no check ran on this receipt")
        XCTAssertEqual(done?.row.actions.map(\.verb), [.diff, .merge, .reject, .debrief, .retry])
    }
}

enum BridgeDashboardTestsSupport {
    static func value(_ id: String, _ tiles: [OverviewTile]) -> String? { tiles.first { $0.id == id }?.value }
}
