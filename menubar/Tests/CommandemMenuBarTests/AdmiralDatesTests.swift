import XCTest
@testable import CommandemMenuBar

final class AdmiralDatesTests: XCTestCase {
    /// Expected epoch seconds, fixed from the previous per-call implementation.
    private let table: [(String, Double?)] = [
        ("2026-11-30T07:27:16Z", 1_796_023_636),
        ("2026-11-30T07:27:16.250Z", 1_796_023_636.25),
        ("2026-11-30T07:27:16+00:00", 1_796_023_636),
        ("2026-11-30T09:27:16+02:00", 1_796_023_636),
        ("2026-11-30T02:27:16-05:00", 1_796_023_636),
        ("2026-11-30T09:27:16.5+02:00", 1_796_023_636.5),
        ("not a date", nil),
        ("2026-11-30", nil),
        ("", nil),
    ]

    func testParseTable() {
        for (s, want) in table {
            let got = AdmiralDates.parse(s)?.timeIntervalSince1970
            if let want {
                XCTAssertNotNil(got, s)
                XCTAssertEqual(got ?? 0, want, accuracy: 0.001, s)
            } else {
                XCTAssertNil(got, s)
            }
        }
        XCTAssertNil(AdmiralDates.parse(nil))
        XCTAssertNil(AdmiralDates.parse(42))
    }

    func testParsingManyDatesBuildsNoNewFormatters() {
        _ = AdmiralDates.parse("2026-11-30T07:27:16Z")  // force the shared pair
        let before = AdmiralDates.formatterBuildCount
        let start = Date()
        for i in 0..<5_000 {
            _ = AdmiralDates.parse(i % 2 == 0 ? "2026-11-30T07:27:16Z" : "2026-11-30T07:27:16.250Z")
        }
        let elapsed = Date().timeIntervalSince(start)
        XCTAssertEqual(AdmiralDates.formatterBuildCount, before, "formatters were built per call")
        print("admiral-dates: 5000 parses in \(elapsed)s, builds=\(AdmiralDates.formatterBuildCount)")
    }
}
