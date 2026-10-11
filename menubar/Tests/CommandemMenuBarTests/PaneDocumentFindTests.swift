import Foundation
import XCTest
@testable import CommandemMenuBar

final class PaneDocumentFindTests: XCTestCase {
    func testCanonicalEquivalenceMustNotReuseUTF16Offsets() {
        let memo = PaneDocumentFind.Memo()
        let composed = "é alpha", decomposed = "e\u{301} alpha"
        XCTAssertEqual(composed, decomposed, "calibration: Swift canonical equality")
        XCTAssertEqual(memo.matches(in: composed, query: "alpha"), [NSRange(location: 2, length: 5)])
        XCTAssertEqual(memo.matches(in: decomposed, query: "alpha"), [NSRange(location: 3, length: 5)])
        XCTAssertEqual(memo.matches(in: composed, query: "alpha"), [NSRange(location: 2, length: 5)])
        let reverse = PaneDocumentFind.Memo()
        _ = reverse.matches(in: decomposed, query: "alpha")
        XCTAssertEqual(reverse.matches(in: composed, query: "alpha"), [NSRange(location: 2, length: 5)])
    }
    func testMemoInvalidatesSameLengthSourceAndChangedQuery() {
        let memo = PaneDocumentFind.Memo()
        XCTAssertEqual(memo.matches(in: "alpha", query: "alpha"), [NSRange(location: 0, length: 5)])
        XCTAssertEqual(memo.matches(in: "bravo", query: "alpha"), [])
        XCTAssertEqual(memo.matches(in: "bravo", query: "bravo"), [NSRange(location: 0, length: 5)])
    }
    func testCaseInsensitiveUTF16RangesAfterEmojiAndKnownOpposites() {
        XCTAssertEqual(PaneDocumentFind.ranges(in: "🙂 BETA beta", query: "beta"),
                       [NSRange(location: 3, length: 4), NSRange(location: 8, length: 4)])
        XCTAssertEqual(PaneDocumentFind.ranges(in: "🙂 BETA beta", query: "missing"), [])
        XCTAssertEqual(PaneDocumentFind.ranges(in: "🙂 BETA beta", query: ""), [])
        XCTAssertEqual(PaneDocumentFind.ranges(in: "aaa", query: "aa"), [NSRange(location: 0, length: 2)])
        XCTAssertEqual(PaneDocumentFind.step(0, by: -1, count: 2), 1)
        XCTAssertEqual(PaneDocumentFind.step(1, by: 1, count: 2), 0)
        XCTAssertEqual(PaneDocumentFind.step(0, by: 1, count: 0), 0)
    }
    func testBothEarlierAndDeepLoadedMatchesAreReachableThroughBoundedWindows() {
        let text = "target " + String(repeating: "x", count: 300_000) + " target"
        let hits = PaneDocumentFind.ranges(in: text, query: "TARGET")
        XCTAssertEqual(hits, [NSRange(location: 0, length: 6), NSRange(location: 300_008, length: 6)])
        for hit in hits {
            let window = PaneDocumentFind.window(in: text, around: hit, cap: 16)
            XCTAssertLessThanOrEqual(window.length, 16)
            XCTAssertTrue((text as NSString).substring(with: window).contains("target"))
            XCTAssertEqual(NSIntersectionRange(window, hit), hit)
        }
    }
    func testWindowBoundsCombiningScalarsAndDoesNotSplitSurrogatePairs() {
        let combining = "e" + String(repeating: "\u{301}", count: 100_000)
        let range = PaneDocumentFind.window(in: combining, around: nil, cap: 16)
        let excerpt = (combining as NSString).substring(with: range)
        XCTAssertLessThanOrEqual(range.length, 16)
        XCTAssertLessThanOrEqual(excerpt.utf8.count, 48)
        for cap in 0...10 {
            let text = String(repeating: "🙂", count: 30)
            let r = PaneDocumentFind.window(in: text, around: nil, cap: cap)
            let shown = (text as NSString).substring(with: r)
            XCTAssertLessThanOrEqual(r.length, cap)
            XCTAssertFalse(shown.unicodeScalars.contains { $0.value == 0xFFFD })
        }
    }
}
