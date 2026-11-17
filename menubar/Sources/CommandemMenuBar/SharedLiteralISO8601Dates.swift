import Foundation

/// Keep the existing literal-date policies while constructing each formatter
/// once. Access is guarded for background commit parsing and main rendering.
enum SharedLiteralISO8601Dates {
    private final class Parsers: @unchecked Sendable {
        let lock = NSLock()
        let fractional: ISO8601DateFormatter
        let plain: ISO8601DateFormatter
        init() {
            let fractional = ISO8601DateFormatter()
            fractional.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
            self.fractional = fractional
            plain = ISO8601DateFormatter()
        }
    }
    private static let parsers = Parsers()

    static func parse(_ text: String) -> Date? {
        parsers.lock.lock(); defer { parsers.lock.unlock() }
        return parsers.fractional.date(from: text) ?? parsers.plain.date(from: text)
    }

    static func parseWhole(_ text: String) -> Date? {
        parsers.lock.lock(); defer { parsers.lock.unlock() }
        return parsers.plain.date(from: text)
    }
}
