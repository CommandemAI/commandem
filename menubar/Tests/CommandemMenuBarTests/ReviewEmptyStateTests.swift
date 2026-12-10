import XCTest
@testable import CommandemMenuBar

/// The Review pane's empty state: says why the list is empty and offers the
/// next action. Decided by a pure function, so it can fail without a window.
final class ReviewEmptyStateTests: XCTestCase {
    private let now = BridgeFixtures.now

    private func itemCount(_ input: ReviewInput, filter: ReviewFilter? = nil) -> Int {
        ReviewDiffPaneFeed.items(ReviewDashboard.derive(input: input, scope: .all, now: now, filter: filter), now: now).count
    }

    func testNoReceiptsAndNoPullRequestsSaysNothingToReview() {
        let input = BridgeFixtures.reviewEmpty
        let s = ReviewDashboard.emptyState(itemCount: itemCount(input), filter: nil)
        XCTAssertEqual(s?.kind, .nothingToReview)
        XCTAssertEqual(s?.actionLabel, "Open Run Reports")
        XCTAssertFalse(s?.line.contains("\u{2014}") ?? true)
    }

    func testAFilterThatHidesEverythingSaysSoAndOffersToClearIt() {
        let s = ReviewDashboard.emptyState(itemCount: itemCount(BridgeFixtures.reviewEmpty, filter: .failed), filter: .failed)
        XCTAssertEqual(s?.kind, .filterHidesAll)
        XCTAssertEqual(s?.line, "Nothing matches this filter.")
        XCTAssertEqual(s?.actionLabel, "Clear filter")
    }

    func testOnePendingItemIsNotEmpty() {
        let n = itemCount(BridgeFixtures.review)
        XCTAssertGreaterThan(n, 0)
        XCTAssertNil(ReviewDashboard.emptyState(itemCount: n, filter: nil))
        XCTAssertNil(ReviewDashboard.emptyState(itemCount: 1, filter: .toDecide))
    }
}
