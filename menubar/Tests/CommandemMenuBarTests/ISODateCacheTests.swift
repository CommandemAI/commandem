import XCTest
@testable import CommandemMenuBar

final class ISODateCacheTests: XCTestCase {
    // The Go core emits time.RFC3339Nano (up to NINE fractional digits).
    // ISO8601DateFormatter's .withFractionalSeconds handles only three, so a
    // naive parse returns nil for exactly the stamps this app produces most --
    // which is why the cache strips the fractional part before parsing.
    func testParsesGoRFC3339NanoWithNineDigits() {
        let d = ISODateCache.parse("2026-07-21T13:29:20.123456789-04:00")
        XCTAssertNotNil(d, "9-digit nanosecond stamp (time.RFC3339Nano) must parse")
        // 13:29:20 -04:00 == 17:29:20Z
        XCTAssertEqual(d?.timeIntervalSince1970,
                       ISODateCache.parse("2026-07-21T17:29:20Z")?.timeIntervalSince1970)
    }

    func testParsesCommonShapes() {
        let shapes = [
            "2026-07-21T17:29:20Z",                 // plain UTC
            "2026-07-21T17:29:20.123Z",             // 3-digit fractional
            "2026-07-21T13:29:20-04:00",            // numeric offset
            "2026-07-21T13:29:20.123456-04:00",     // 6-digit fractional + offset
            "2026-07-21T22:59:20+05:30",            // half-hour offset
        ]
        for s in shapes {
            XCTAssertNotNil(ISODateCache.parse(s), "should parse \(s)")
        }
    }

    func testRejectsGarbageAndEmpty() {
        XCTAssertNil(ISODateCache.parse(""))
        XCTAssertNil(ISODateCache.parse("not a date"))
        XCTAssertNil(ISODateCache.parse("2026-13-45T99:99:99Z"))
    }

    // A cache that returned a DIFFERENT answer on the second call would be a
    // correctness bug, not just a perf one -- pin the memo's stability.
    func testRepeatedParsesAreStable() {
        let s = "2026-07-21T13:29:20.123456789-04:00"
        let first = ISODateCache.parse(s)
        for _ in 0..<50 {
            XCTAssertEqual(ISODateCache.parse(s)?.timeIntervalSince1970,
                           first?.timeIntervalSince1970)
        }
        // A nil result must also be cached stably (not retried into a hit).
        XCTAssertNil(ISODateCache.parse("nope"))
        XCTAssertNil(ISODateCache.parse("nope"))
    }

    // MARK: - GoTime.hasRealYear / ISODateCache.parseGoTime
    //
    // RED before the fix: `ISODateCache.parse("0001-01-01T00:00:00Z")`
    // returns a real, non-nil Date (year 1 is a perfectly valid ISO-8601
    // date) -- that is exactly the bug (activityDate rendered "739897d
    // ago"). These pin the NEW guard that treats it as unknown instead.

    func testParseTreatsGoZeroTimeAsAbsent() {
        // Central guard (2026-12-09): `parse` itself refuses Go's zero
        // time.Time, so every per-view call site (receipts, squadrons,
        // swarm lists, bridge) renders "absent" instead of "739897d ago".
        for zero in ["0001-01-01T00:00:00Z", "0001-01-01T00:00:00.000000000Z",
                     "0001-01-01T00:00:00+00:00", "0001-01-01"] {
            XCTAssertNil(ISODateCache.parse(zero), "zero stamp \(zero) must read as absent")
        }
        XCTAssertNotNil(ISODateCache.parse("2026-07-21T17:29:20Z"))
    }

    func testHasRealYearRejectsGoZeroTimeAndPlaceholderDates() {
        XCTAssertFalse(GoTime.hasRealYear("0001-01-01T00:00:00Z"))
        XCTAssertFalse(GoTime.hasRealYear("0001-01-01"))
        XCTAssertFalse(GoTime.hasRealYear(""))
        XCTAssertFalse(GoTime.hasRealYear(nil))
        XCTAssertFalse(GoTime.hasRealYear("abc"))
    }

    func testHasRealYearAcceptsRealTimestamps() {
        XCTAssertTrue(GoTime.hasRealYear("2026-07-21T17:29:20Z"))
        XCTAssertTrue(GoTime.hasRealYear("2026-08-01"))
        // The floor itself: exactly minRealYear is accepted, the year
        // before it is not.
        XCTAssertTrue(GoTime.hasRealYear("2000-01-01T00:00:00Z"))
        XCTAssertFalse(GoTime.hasRealYear("1999-12-31T23:59:59Z"))
    }

    func testParseGoTimeNilsOutTheZeroStampButParsesEverythingElse() {
        XCTAssertNil(ISODateCache.parseGoTime("0001-01-01T00:00:00Z"),
                    "Go's zero time.Time must read as unknown, not a real instant")
        XCTAssertNil(ISODateCache.parseGoTime(""))
        XCTAssertNil(ISODateCache.parseGoTime(nil))
        XCTAssertNil(ISODateCache.parseGoTime("garbage"))
        let d = ISODateCache.parseGoTime("2026-07-21T17:29:20Z")
        XCTAssertNotNil(d)
        XCTAssertEqual(d?.timeIntervalSince1970,
                       ISODateCache.parse("2026-07-21T17:29:20Z")?.timeIntervalSince1970)
    }
}
