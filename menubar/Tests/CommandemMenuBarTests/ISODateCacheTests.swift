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
}
