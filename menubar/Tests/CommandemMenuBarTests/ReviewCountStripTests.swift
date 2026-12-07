import XCTest
@testable import CommandemMenuBar

/// Lane B of the Review redesign (spec 5B): a zero count is omitted, an unknown or failed source never is.
final class ReviewCountStripTests: XCTestCase {
    private func counts(toDecide: Int = 0, unreadable: Int = 0, verified: Int = 0, passedUnproven: Int = 0, failed: Int = 0,
                        pullRequests: Int? = 0, pullRequestError: String? = nil) -> ReviewTileCounts {
        ReviewTileCounts(toDecide: toDecide, unreadable: unreadable, oldest: nil, verified: verified,
                         passedUnproven: passedUnproven, notChecked: 0, failed: failed, pullRequests: pullRequests,
                         pullRequestError: pullRequestError, merged: nil, rejected: nil)
    }

    func testZeroCountsAreOmitted() {
        let line = ReviewCountStrip.line(counts(toDecide: 3, verified: 2)).string
        XCTAssertEqual(line, "3 to decide \u{00B7} 2 verified")
        XCTAssertFalse(line.contains("failed"))
        XCTAssertFalse(line.contains("0 "))
    }

    func testAllZeroIsAnEmptyLine() {
        XCTAssertEqual(ReviewCountStrip.line(counts()).string, "")
    }

    func testCouldNotReadIsKeptEvenWhenEverythingElseIsZero() {
        let line = ReviewCountStrip.line(counts(pullRequests: nil, pullRequestError: "commandem: `gh` is not on PATH\nsecond line")).string
        XCTAssertEqual(line, "Pull requests: could not read (commandem: `gh` is not on PATH)")
    }

    func testNotReadIsKept() {
        XCTAssertEqual(ReviewCountStrip.line(counts(pullRequests: nil)).string, "Pull requests: not read")
    }

    func testUnreadableBranchesAreKept() {
        XCTAssertEqual(ReviewCountStrip.line(counts(unreadable: 1)).string, "1 unreadable")
    }

    func testOrderAndSeparators() {
        let line = ReviewCountStrip.line(counts(toDecide: 3, verified: 2, failed: 1, pullRequests: nil, pullRequestError: "gh missing")).string
        XCTAssertEqual(line, "3 to decide \u{00B7} 2 verified \u{00B7} 1 failed \u{00B7} Pull requests: could not read (gh missing)")
    }

    func testToDecideAndFailedAreFilterLinks() {
        let s = ReviewCountStrip.line(counts(toDecide: 3, failed: 1))
        var links: [String] = []
        s.enumerateAttribute(.link, in: NSRange(location: 0, length: s.length)) { v, _, _ in if let u = v as? URL { links.append(u.absoluteString) } }
        XCTAssertEqual(links, ["commandem-review://filter/toDecide", "commandem-review://filter/failed"])
    }
}
