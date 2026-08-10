import XCTest
@testable import CommandemMenuBar

// Probe tests for the branch-review row card (the PaneRowBoundaryTests
// pattern): the Review & Merge sheet holds live state (per-row summarize
// tasks landing, the busy set), so its rows are Equatable child structs --
// == over value data, closures excluded by design -- and the row-skip
// contract is what keeps a summary landing on row A from re-laying-out
// row B's expanded diff (the 2026-08-10 wedge's amplifier).
@MainActor
final class BranchRowCardTests: XCTestCase {

    private func row(_ branch: String = "polaris/fix-1") -> BranchReviewView.BranchRow {
        BranchReviewView.BranchRow(project: "demo", dir: "/tmp/demo", branch: branch,
                                   diffStat: "3 files changed", reason: "done")
    }

    func testEqualityIsOverValueDataOnly() {
        let a = BranchReviewView.BranchRowCard(row: row(), busy: false, gloss: "g", diff: "+x")
        // Fresh (different) closures must NOT defeat equality.
        let b = BranchReviewView.BranchRowCard(row: row(), busy: false, gloss: "g", diff: "+x",
                                               onDiff: { _ = 1 }, onMerge: { _ = 2 })
        XCTAssertEqual(a, b, "closures are excluded from == by design")
    }

    func testValueChangesPublish() {
        let base = BranchReviewView.BranchRowCard(row: row(), busy: false, gloss: nil, diff: nil)
        XCTAssertNotEqual(base, BranchReviewView.BranchRowCard(row: row(), busy: true, gloss: nil, diff: nil))
        XCTAssertNotEqual(base, BranchReviewView.BranchRowCard(row: row(), busy: false, gloss: "new", diff: nil))
        XCTAssertNotEqual(base, BranchReviewView.BranchRowCard(row: row(), busy: false, gloss: nil, diff: "+x"))
        XCTAssertNotEqual(base, BranchReviewView.BranchRowCard(row: row("other"), busy: false, gloss: nil, diff: nil))
    }

    func testExpandedDiffCollapsePublishes() {
        // Collapsing (diff nil) vs expanded must differ -- the card's diff
        // block renders FLAT (no nested ScrollView; the captured wedge), so
        // the collapse transition is a real layout change.
        let open = BranchReviewView.BranchRowCard(row: row(), busy: false, gloss: nil, diff: "+x\n-y")
        let closed = BranchReviewView.BranchRowCard(row: row(), busy: false, gloss: nil, diff: nil)
        XCTAssertNotEqual(open, closed)
    }
}
