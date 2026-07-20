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

    // Reset time shows a PRECISE relative amount (days+hours, or hours+minutes
    // under a day) plus an absolute day/time stamp, so "how close am I" and
    // "which day" are both unambiguous.
    func testFormatRateResetContextual() {
        // Under a day: relative hours, no day count.
        let soon = Date().addingTimeInterval(2 * 3600 + 5 * 60) // 2h5m
        let s = formatRateReset(soon)
        XCTAssertTrue(s.contains("2h"), "shows relative hours: \(s)")
        XCTAssertFalse(s.contains("d "), "no day count under a day: \(s)")

        // Days out: relative day count (so "which day" is precise).
        let farOut = Date().addingTimeInterval(6 * 86_400 + 3600) // ~6d1h
        XCTAssertTrue(formatRateReset(farOut).contains("6d"),
                      "shows a day count: \(formatRateReset(farOut))")

        // Past reset reads as "now".
        XCTAssertEqual(formatRateReset(Date().addingTimeInterval(-100)), "now")
    }
}
