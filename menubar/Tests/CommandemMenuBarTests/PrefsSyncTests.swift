import XCTest
@testable import CommandemMenuBar

// The Go-duration parser feeding the focus-window marker. A wrong parse
// silently changes when "working ... ago" shows, so the accepted grammar
// (Go duration: value+unit, compound, fractional) is pinned.
final class PrefsSyncTests: XCTestCase {
    func testParsesPlainDurations() {
        XCTAssertEqual(PrefsSync.parseGoDuration("30m"), 1800)
        XCTAssertEqual(PrefsSync.parseGoDuration("2h"), 7200)
        XCTAssertEqual(PrefsSync.parseGoDuration("90s"), 90)
    }

    func testParsesCompoundAndFractional() {
        XCTAssertEqual(PrefsSync.parseGoDuration("1h30m"), 5400)
        XCTAssertEqual(PrefsSync.parseGoDuration("1.5h"), 5400)
        XCTAssertEqual(PrefsSync.parseGoDuration(" 45m "), 2700, "whitespace tolerated")
    }

    func testRejectsGarbage() {
        XCTAssertNil(PrefsSync.parseGoDuration("banana"))
        XCTAssertNil(PrefsSync.parseGoDuration(""))
        XCTAssertNil(PrefsSync.parseGoDuration("30"), "bare number has no unit")
        XCTAssertNil(PrefsSync.parseGoDuration("0s"), "non-positive keeps the default")
        XCTAssertNil(PrefsSync.parseGoDuration("m30"), "unit before value")
    }
}
