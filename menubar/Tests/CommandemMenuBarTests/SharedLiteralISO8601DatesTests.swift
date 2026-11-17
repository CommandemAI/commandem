import Foundation
import XCTest
@testable import CommandemMenuBar

final class SharedLiteralISO8601DatesTests: XCTestCase {
    func testLiteralPoliciesMatchExistingFormattersWithoutNormalizingFractionsOrYears() throws {
        let fractional = ISO8601DateFormatter()
        fractional.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let plain = ISO8601DateFormatter()
        for text in ["2026-11-16T12:00:00Z", "2026-11-16T07:00:00-05:00",
                     "2026-11-16T12:00:00.125Z", "2026-11-16T07:00:00.123456789-05:00",
                     "1999-12-31T23:59:59Z", "0001-01-01T00:00:00Z", "bad", ""] {
            XCTAssertEqual(SharedLiteralISO8601Dates.parse(text), fractional.date(from: text) ?? plain.date(from: text))
            XCTAssertEqual(SharedLiteralISO8601Dates.parseWhole(text), plain.date(from: text))
        }
        let base = try XCTUnwrap(SharedLiteralISO8601Dates.parse("2026-11-16T12:00:00Z"))
        let fraction = try XCTUnwrap(SharedLiteralISO8601Dates.parse("2026-11-16T12:00:00.125Z"))
        XCTAssertEqual(fraction.timeIntervalSince(base), 0.125, accuracy: 0.000_001)
    }

    func testBackgroundAndForegroundCallersShareFixedConfiguration() throws {
        let input = "2026-11-16T07:00:00.125-05:00"
        let expected = try XCTUnwrap(SharedLiteralISO8601Dates.parse(input))
        let lock = NSLock()
        var failures = 0
        DispatchQueue.concurrentPerform(iterations: 64) { _ in
            if SharedLiteralISO8601Dates.parse(input) != expected {
                lock.lock(); failures += 1; lock.unlock()
            }
        }
        XCTAssertEqual(failures, 0)
    }
}
