import Foundation
import XCTest
@testable import CommandemMenuBar

final class ProjectNewsTextTests: XCTestCase {
    func testZeroAndNegativeCapsDoNotVisitInputScalars() {
        for cap in [Int.min, -1, 0] {
            let value = ProjectNewsText.slice("recorded title", bytes: cap)
            XCTAssertEqual(value.value, "")
            XCTAssertTrue(value.truncated)
            XCTAssertEqual(value.scalarVisits, 0)
        }
    }

    func testEmptyInputIsNeverTruncatedEvenWithoutBudget() {
        for cap in [-1, 0, 1, 1024] {
            let value = ProjectNewsText.slice("", bytes: cap)
            XCTAssertEqual(value.value, "")
            XCTAssertFalse(value.truncated)
            XCTAssertEqual(value.scalarVisits, 0)
        }
    }

    func testASCIIExactCapAndOneExtraByteUsePhysicalBudgetIncludingEllipsis() {
        let exact = ProjectNewsText.slice("abcdefgh", bytes: 8)
        XCTAssertEqual(exact.value, "abcdefgh")
        XCTAssertFalse(exact.truncated)
        XCTAssertEqual(exact.scalarVisits, 8)
        let excess = ProjectNewsText.slice("abcdefghi", bytes: 8)
        XCTAssertEqual(excess.value, "abcde…")
        XCTAssertTrue(excess.truncated)
        XCTAssertEqual(excess.value.utf8.count, 8)
        XCTAssertEqual(excess.scalarVisits, 9)
    }

    func testSmallCapsNeverSplitMultibyteScalarsOrExceedPhysicalBudget() {
        let input = "Aé中😀tail"
        for cap in 1...12 {
            let value = ProjectNewsText.slice(input, bytes: cap)
            XCTAssertLessThanOrEqual(value.value.utf8.count, cap)
            XCTAssertFalse(value.value.unicodeScalars.contains("\u{FFFD}"))
            XCTAssertLessThanOrEqual(value.scalarVisits, cap + 1)
        }
        XCTAssertEqual(ProjectNewsText.slice("😀", bytes: 3).value, "…")
        XCTAssertEqual(ProjectNewsText.slice("😀", bytes: 4).value, "😀")
        XCTAssertFalse(ProjectNewsText.slice("😀", bytes: 4).truncated)
    }

    func testEmojiExactCapAndOneExtraByteAccountForEllipsisBytes() {
        let exact = ProjectNewsText.slice("😀😀", bytes: 8)
        XCTAssertEqual(exact.value, "😀😀")
        XCTAssertFalse(exact.truncated)
        let excess = ProjectNewsText.slice("😀😀x", bytes: 8)
        XCTAssertEqual(excess.value, "😀…")
        XCTAssertTrue(excess.truncated)
        XCTAssertLessThanOrEqual(excess.value.utf8.count, 8)
        let joined = ProjectNewsText.slice("👩‍💻", bytes: 8)
        XCTAssertEqual(joined.value, "👩…")
        XCTAssertEqual(joined.scalarVisits, 3)
    }

    func testHugeCombiningSequenceHasPhysicalUTF8CapAndBoundedScalarVisits() {
        let input = "e" + String(repeating: "\u{0301}", count: 100_000)
        XCTAssertEqual(input.count, 1, "Treatment depends on one grapheme containing many physical bytes")
        for cap in [64, 96, 1024] {
            let actual = ProjectNewsText.slice(input, bytes: cap)
            XCTAssertTrue(physicalViolations(value: actual.value, truncated: actual.truncated,
                                            visits: actual.scalarVisits, cap: cap).isEmpty,
                          "Actual scalar slice must satisfy the physical observer")
            // Character-prefix is the known-bad opposite: the very same
            // observer must reject it even though its Character count is one.
            let wrong = String(input.prefix(cap))
            XCTAssertFalse(physicalViolations(value: wrong, truncated: input.count > cap,
                                             visits: wrong.unicodeScalars.count, cap: cap).isEmpty,
                           "A Character cap cannot validate a physical byte bound")
        }
    }

    func testControlAndUnicodeNewlineScalarsBecomeSpaces() {
        let controls = ["\0", "\t", "\n", "\r", "\u{007F}", "\u{0085}", "\u{2028}", "\u{2029}"]
        for control in controls {
            let value = ProjectNewsText.slice("left" + control + "right", bytes: 64)
            XCTAssertEqual(value.value, "left right")
            XCTAssertFalse(value.truncated)
        }
        let value = ProjectNewsText.slice(String(repeating: "\u{2028}", count: 8), bytes: 8)
        XCTAssertEqual(value.value, String(repeating: " ", count: 8))
        XCTAssertFalse(value.truncated, "Budget applies to sanitized output bytes")
        XCTAssertEqual(value.scalarVisits, 8)
    }

    func testHostfulHTTPAndHTTPSURLsRemainAvailable() {
        for raw in ["https://example.invalid/path?record=1#detail", "http://example.invalid", "HTTPS://example.invalid/path"] {
            let value = ProjectNewsText.sourceURL(raw)
            XCTAssertNotNil(value)
            XCTAssertEqual(value?.host, "example.invalid")
            XCTAssertNil(value?.user)
            XCTAssertNil(value?.password)
        }
    }

    func testUnsupportedOrHostlessURLsAreNotExposed() {
        XCTAssertNil(ProjectNewsText.sourceURL(nil))
        for raw in ["", "relative/path", "//example.invalid/path", "https:relative", "https://",
                    "file:///private/fixture", "javascript:alert(1)", "data:text/plain,record",
                    "news-row://record/0"] {
            XCTAssertNil(ProjectNewsText.sourceURL(raw), raw)
        }
    }

    func testURLsWithCredentialsAreNotExposed() {
        for raw in ["https://user@example.invalid/path", "https://user:password@example.invalid/path",
                    "http://:password@example.invalid/path"] {
            XCTAssertNil(ProjectNewsText.sourceURL(raw))
        }
    }

    func testURLsChangedByControlOrNewlineSanitizationAreNotExposed() {
        for control in ["\0", "\t", "\n", "\r", "\u{0085}", "\u{2028}", "\u{2029}"] {
            XCTAssertNil(ProjectNewsText.sourceURL("https://example.invalid/a" + control + "b"))
        }
    }

    func testSourceURLExact2048ByteCapAndOneExtraByte() {
        let prefix = "https://example.invalid/"
        let exact = prefix + String(repeating: "a", count: 2048 - prefix.utf8.count)
        XCTAssertEqual(exact.utf8.count, 2048)
        XCTAssertEqual(ProjectNewsText.sourceURL(exact)?.absoluteString, exact)
        XCTAssertNil(ProjectNewsText.sourceURL(exact + "a"))
        let multibyte = prefix + String(repeating: "😀", count: 1024)
        XCTAssertGreaterThan(multibyte.utf8.count, 2048)
        XCTAssertNil(ProjectNewsText.sourceURL(multibyte))
    }

    // Owner request 2026-10-21: "the project news section is too small, it
    // should be half the size." Below the hidden floor (288) nothing shows;
    // in the compact band (288..<420) the small fixed strip is unchanged.
    // At and above 420, news claims exactly HALF the available height,
    // floored at `expandedFloor` (101, one above ProjectNewsCard's own
    // `height < 100` compact threshold) so the half rule can never
    // accidentally flip the card into compact mode.
    //
    // REVISED (coordinator review, same day): an earlier version also
    // reserved a `minimumRoadmapHeight` floor for the Roadmap content below
    // news (480pt, raised from 240pt after a mounted-fixture OCR probe
    // showed the "Add task..." field pushed below the fold). That floor
    // halved the box right back down at typical window sizes, defeating the
    // owner's actual ask -- the Roadmap content below news is a normal
    // scrolling document, not a fixed region that runs out of room, so a
    // control below the fold is reachable by scrolling. Dropped entirely;
    // the rule is now the simple one below.
    func testAllocationThresholdsClaimExactlyHalfAboveCompactFloor() {
        let cases: [(CGFloat, CGFloat)] = [
            (-1, 0), (0, 0), (CGFloat(288).nextDown, 0),
            (288, 48), (CGFloat(420).nextDown, 48),
            (420, 210),      // half: available/2.
            (500, 250),
            (800, 400),      // a typical primary/companionFull window.
            (1100, 550),     // a tall window.
            (2000, 1000),
        ]
        for (available, expected) in cases {
            let height = ProjectNewsAllocation.height(available: available)
            XCTAssertEqual(height, expected, "available \(available)")
            XCTAssertTrue(height.isFinite)
            XCTAssertGreaterThanOrEqual(height, 0)
        }
        // It must be exactly half everywhere the expanded rule applies --
        // not merely "bigger than before".
        for available: CGFloat in [420, 500, 800, 1100, 2000, 4000] {
            XCTAssertEqual(ProjectNewsAllocation.height(available: available), available / 2,
                            "available \(available) should get exactly half")
        }
        // Never compact (ProjectNewsCard's own `height < 100` threshold)
        // once `available` clears `compactFloor` -- the expandedFloor
        // regression guard from the earlier lane's `.companionGlance` find.
        // At `available == 420` half is already 210, well above the floor;
        // the floor only matters if a future change reintroduces a clamp
        // that can push the result back down.
        for available: CGFloat in [420, 500, 800, 1100, 2000] {
            XCTAssertGreaterThanOrEqual(ProjectNewsAllocation.height(available: available), 100)
        }
        XCTAssertEqual(ProjectNewsAllocation.height(available: .nan), 0)
        XCTAssertEqual(ProjectNewsAllocation.height(available: -.infinity), 0)
        XCTAssertEqual(ProjectNewsAllocation.height(available: .infinity), 0)
    }

    /// `height(available:reservingContentHeight:)` (2026-10-22 regression
    /// fix): the plain `height(available:)` formula above is intentionally
    /// unchanged (its own "exactly half everywhere" contract stays intact),
    /// but the two LIVE RoadmapView.swift call sites need the content below
    /// news to keep a minimum of its own room -- the regression this guards
    /// against is recorded on the new function's own doc comment.
    func testReservingContentHeightCapsOnlyTheExpandedAllocation() {
        // A typical primary/companionFull window: half-pane would be 400,
        // but reserving 480 for the content below leaves only 320 -- still
        // well above the compact threshold, and strictly less than the
        // uncapped half. (480 here is a plain example value for the
        // function's own general behavior, not RoadmapView.swift's actual
        // reservation -- see the next assertion for that one.)
        let capped = ProjectNewsAllocation.height(available: 800, reservingContentHeight: 480)
        XCTAssertEqual(capped, 320)
        XCTAssertLessThan(capped, ProjectNewsAllocation.height(available: 800))
        // RoadmapView.swift's actual two live call sites (2026-10-22
        // regression fix): 480 alone still left the "Add task…" target cut
        // off by one row at this exact window size (see
        // ProjectNewsAllocation.height's own doc comment); 600 is the
        // value both call sites pass and is what a future change to either
        // constant should be checked against.
        XCTAssertEqual(ProjectNewsAllocation.height(available: 800, reservingContentHeight: 600), 200)
        // A window tall enough to spare both keeps the FULL half -- the cap
        // must never apply when there's room for it to be a no-op.
        XCTAssertEqual(ProjectNewsAllocation.height(available: 2000, reservingContentHeight: 480), 1000)
        // Hidden (0) and the fixed compact strip (48) must NEVER be pushed
        // smaller -- a short window was never the case this regression
        // happened in, and over-reserving there would hide news entirely.
        XCTAssertEqual(ProjectNewsAllocation.height(available: 200, reservingContentHeight: 480), 0)
        XCTAssertEqual(ProjectNewsAllocation.height(available: 368, reservingContentHeight: 480), 48)
        // Never drops into the dead zone between compact (48) and
        // ProjectNewsCard's own `compact: height < 100` threshold --
        // floored at expandedFloor (101) exactly like the plain formula.
        for available: CGFloat in [420, 500, 700, 800, 900] {
            let capped = ProjectNewsAllocation.height(available: available, reservingContentHeight: 480)
            XCTAssertTrue(capped == 0 || capped >= 100, "available \(available) capped \(capped)")
        }
        XCTAssertEqual(ProjectNewsAllocation.height(available: .nan, reservingContentHeight: 480), 0)
        XCTAssertEqual(ProjectNewsAllocation.height(available: -.infinity, reservingContentHeight: 480), 0)
        XCTAssertEqual(ProjectNewsAllocation.height(available: .infinity, reservingContentHeight: 480), 0)
    }

    private func physicalViolations(value: String, truncated: Bool, visits: Int, cap: Int) -> [String] {
        var failures: [String] = []
        if value.utf8.count > cap { failures.append("physical UTF8 cap exceeded") }
        if !truncated { failures.append("large input not marked truncated") }
        if visits > cap + 1 { failures.append("scalar work exceeded cap plus one") }
        return failures
    }
}
