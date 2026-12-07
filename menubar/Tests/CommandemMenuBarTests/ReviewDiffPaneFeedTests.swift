import XCTest
@testable import CommandemMenuBar

/// Review lane D: the pure feed between the Review derivation and the diff pane, and the per-project
/// dialog's switch from the tip-only `git show` to the whole-branch verb.
final class ReviewDiffPaneFeedTests: XCTestCase {
    private let now = BridgeFixtures.now
    private var derived: ReviewDerived {
        ReviewDashboard.derive(input: BridgeFixtures.reviewDashboard, scope: .all, now: now)
    }

    func testTheVerbArgvIsTheWholeBranchJSONRead() {
        XCTAssertEqual(ReviewDiffPaneFeed.fetchArguments(project: "Harbor API", branch: "agent/fix-retry"),
                       ["diff", "Harbor API", "--branch", "agent/fix-retry", "--json"])
    }

    func testOpenBranchesAreItemsInCardOrderWithMergeOn() {
        let items = ReviewDiffPaneFeed.items(derived, now: now)
        XCTAssertEqual(Array(items.prefix(derived.cards.count)).map(\.id), derived.cards.map(\.id))
        XCTAssertTrue(items.prefix(derived.cards.count).allSatisfy(\.canMerge))
        XCTAssertLessThanOrEqual(items.count, ReviewDiffPaneFeed.itemCap)
    }

    func testUnreadableBranchesAreListedWithoutMerge() {
        let d = ReviewDashboard.derive(input: BridgeFixtures.reviewUnknownBranches, scope: .all, now: now)
        let items = ReviewDiffPaneFeed.items(d, now: now)
        let unknown = items.filter { !$0.canMerge && $0.missingHalf?.contains("could not be read") == true }
        XCTAssertFalse(unknown.isEmpty, "branches whose state could not be read must stay listed, without Merge")
    }

    func testMissingHalfNamesWhatIsNotYetKnown() {
        XCTAssertNil(ReviewDiffPaneFeed.missingHalf("verified"))
        XCTAssertTrue(ReviewDiffPaneFeed.missingHalf("check_passed_unproven")?.contains("fail on the unchanged base") == true)
        XCTAssertNotNil(ReviewDiffPaneFeed.missingHalf("declared_done"))
    }

    func testContentNeverTurnsAFailedReadIntoAnEmptyDiff() {
        XCTAssertEqual(ReviewDiffPaneFeed.content(ok: false, output: "", detail: "commandem: branch \"x\" was not found in P"),
                       .branchGone)
        if case .error(let why) = ReviewDiffPaneFeed.content(ok: false, output: "", detail: "commandem: boom") {
            XCTAssertTrue(why.contains("boom"))
        } else { XCTFail("a failed run must be an error") }
        if case .error = ReviewDiffPaneFeed.content(ok: true, output: "not json", detail: "") {} else { XCTFail("bad JSON must be an error") }
        let json = #"{"branch_diff":{"project":"P","branch":"b","files":[{"path":"a.txt","patch":"+x","binary":false}],"total_files":1}}"#
        if case .ready(let diff) = ReviewDiffPaneFeed.content(ok: true, output: json, detail: "") {
            XCTAssertEqual(diff.files.map(\.path), ["a.txt"])
        } else { XCTFail("valid output must be ready") }
    }

    func testDialogTextCarriesEveryFileNotJustTheTip() {
        let diff = BranchDiff(project: "P", branch: "b", stat: "2 files changed", files: [
            BranchDiffFile(path: "first.txt", patch: "+first commit file"),
            BranchDiffFile(path: "second.txt", patch: "+second commit file"),
            BranchDiffFile(path: "logo.png", binary: true)])
        let text = ReviewDiffPaneFeed.plainText(.ready(diff))
        XCTAssertTrue(text.contains("+first commit file") && text.contains("+second commit file"))
        XCTAssertTrue(text.contains("logo.png: binary file"))
        XCTAssertTrue(text.hasPrefix("2 files changed"))
        XCTAssertTrue(ReviewDiffPaneFeed.plainText(.error("fatal: bad\nmore")).contains("Diff could not be read: fatal: bad"))
        XCTAssertFalse(ReviewDiffPaneFeed.plainText(.error("x")).contains("(no diff)"))
    }

    func testTheDialogNoLongerShowsOnlyTheTipCommit() throws {
        let dialog = try String(contentsOfFile: #filePath.replacingOccurrences(
            of: "Tests/CommandemMenuBarTests/ReviewDiffPaneFeedTests.swift",
            with: "Sources/CommandemMenuBar/BranchReviewDialog.swift"), encoding: .utf8)
        let start = try XCTUnwrap(dialog.range(of: "private func toggleDiff"))
        let end = try XCTUnwrap(dialog.range(of: "expanded = row.id", range: start.upperBound..<dialog.endIndex))
        XCTAssertFalse(dialog[start.lowerBound..<end.upperBound].contains("\"show\""),
                       "toggleDiff must read the whole branch through the verb, not `git show` (tip only)")
        XCTAssertTrue(dialog.contains("ReviewDiffPaneFeed.fetchArguments"))
        // Merge's argv is untouched.
        XCTAssertEqual(BranchReviewView.mergeArguments(branch: "b"), ["merge", "--no-edit", "b"])
    }
}
