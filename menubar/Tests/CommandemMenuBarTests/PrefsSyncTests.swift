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

extension PrefsSyncTests {
    // Phase 131: SnoozePrefs routes every app snooze through the adopted
    // settings.toml default instead of a hard-coded "24h" (eight sites had
    // the literal). The label map keeps menu titles honest for custom values.
    func testSnoozeDefaultFollowsAdoptedPref() {
        let prior = PrefsSync.snoozeDuration
        defer { PrefsSync.snoozeDuration = prior }
        PrefsSync.snoozeDuration = "4h"
        XCTAssertEqual(SnoozePrefs.defaultDuration, "4h")
        XCTAssertEqual(SnoozePrefs.label(for: "4h"), "4 hours")
        // A custom Go duration not in the menu set labels as itself.
        PrefsSync.snoozeDuration = "90m"
        XCTAssertEqual(SnoozePrefs.label(for: SnoozePrefs.defaultDuration), "90m")
        // The menu set stays Go-parseable (Go has no day unit; 72h not 3d).
        for opt in SnoozePrefs.options {
            XCTAssertNotNil(PrefsSync.parseGoDuration(opt.duration),
                            "menu duration \(opt.duration) is not Go-parseable")
        }
    }
}
