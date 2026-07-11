import XCTest
@testable import CommandemMenuBar

final class RateBannerTests: XCTestCase {

    // The bug: only "five_hour" was humanized, so "seven_day" showed raw in the
    // usage banner. Every known type now reads as words, and an unknown future
    // type degrades to a spaced form -- never a bare token.
    func testHumanRateWindow() {
        XCTAssertEqual(humanRateWindow("five_hour"), "5-hour limit")
        XCTAssertEqual(humanRateWindow("seven_day"), "weekly limit")
        XCTAssertEqual(humanRateWindow(""), "usage limit")
        XCTAssertEqual(humanRateWindow("thirty_day"), "thirty day limit")
        XCTAssertFalse(humanRateWindow("seven_day").contains("_"),
                       "no raw underscores should reach the UI")
    }

    // A reset within the day shows a clock time; further out shows a day count
    // (a bare clock time for a weekly limit omitted WHICH day -- the confusing
    // part).
    func testFormatRateResetContextual() {
        let soon = Date().addingTimeInterval(2 * 3600) // 2h out -> clock time
        XCTAssertFalse(formatRateReset(soon).contains("day"))

        let farOut = Date().addingTimeInterval(6 * 86_400 + 3600) // ~6d out
        XCTAssertTrue(formatRateReset(farOut).contains("day"))

        XCTAssertEqual(formatRateReset(Date().addingTimeInterval(-100)), "soon")
    }
}
