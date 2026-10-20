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

    func testAllocationThresholdsLeave240PointsBeforePanePaddingAndControls() {
        let cases: [(CGFloat, CGFloat)] = [(-1, 0), (0, 0), (CGFloat(288).nextDown, 0),
                                           (288, 48), (CGFloat(420).nextDown, 48),
                                           (420, 180), (640, 180)]
        for (available, expected) in cases {
            let height = ProjectNewsAllocation.height(available: available)
            XCTAssertEqual(height, expected)
            XCTAssertTrue(height.isFinite)
            XCTAssertGreaterThanOrEqual(height, 0)
            if height > 0 { XCTAssertGreaterThanOrEqual(available - height, 240) }
        }
        XCTAssertEqual(ProjectNewsAllocation.height(available: .nan), 0)
        XCTAssertEqual(ProjectNewsAllocation.height(available: -.infinity), 0)
    }

    private func physicalViolations(value: String, truncated: Bool, visits: Int, cap: Int) -> [String] {
        var failures: [String] = []
        if value.utf8.count > cap { failures.append("physical UTF8 cap exceeded") }
        if !truncated { failures.append("large input not marked truncated") }
        if visits > cap + 1 { failures.append("scalar work exceeded cap plus one") }
        return failures
    }
}
