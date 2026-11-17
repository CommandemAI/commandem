import Foundation
import XCTest
@testable import CommandemMenuBar

final class ChatUsageLimitPresentationTests: XCTestCase {
    private let zone = TimeZone(secondsFromGMT: 0)!
    private var now: Date { Date(timeIntervalSince1970: 1_794_787_200) }

    func testAbsoluteProviderDateIsDisplayOnlyAndHasExpectedComponents() throws {
        let date = try XCTUnwrap(ChatUsageLimitPresentation.absoluteResetHint(
            in: "You've hit your usage limit. Try again at Nov 20th, 2026 5:34 PM.", timeZone: zone))
        var calendar = Calendar(identifier: .gregorian); calendar.timeZone = zone
        XCTAssertEqual(calendar.dateComponents([.year, .month, .day, .hour, .minute], from: date),
            DateComponents(year: 2026, month: 11, day: 20, hour: 17, minute: 34))
        let label = try XCTUnwrap(ChatUsageLimitPresentation.resetHint(
            structuredReset: nil, reason: "Try again at Nov20th,2026 5:34PM", now: now, timeZone: zone))
        XCTAssertTrue(label.contains("Nov 20"), label)
        XCTAssertTrue(label.contains("5:34"), label)
    }

    func testInvalidCalendarDateAndUnrelatedProviderTextGiveNoHint() {
        for text in ["Try again at Nov 31st, 2026 5:34 PM", "Try again at Nov 20th, 2026 0:34 PM",
                     "Try again at Nov 20th, 2026 5:60 PM", "Try again at Novemberish 20th, 2026 5:34 PM",
                     "limit resets later", "https://example.test/2026/11/20"] {
            XCTAssertNil(ChatUsageLimitPresentation.absoluteResetHint(in: text, timeZone: zone), text)
        }
    }

    func testStructuredResetWinsAndPastHintDoesNotPromiseFutureAvailability() throws {
        let structured = try XCTUnwrap(ChatUsageLimitPresentation.absoluteResetHint(
            in: "Try again at Nov 21st, 2026 9:15 AM", timeZone: zone))
        let hint = try XCTUnwrap(ChatUsageLimitPresentation.resetHint(structuredReset: structured,
            reason: "Try again at Nov 20th, 2026 5:34 PM", now: now, timeZone: zone))
        XCTAssertTrue(hint.contains("Nov 21"), hint)
        XCTAssertFalse(hint.contains("Nov 20"), hint)
        let past = try XCTUnwrap(ChatUsageLimitPresentation.resetHint(structuredReset: structured,
            reason: "", now: structured.addingTimeInterval(1), timeZone: zone))
        XCTAssertTrue(past.hasPrefix("Reported reset:"), past)
    }

    func testAttributionNeverInventsDefaultAccount() {
        XCTAssertEqual(ChatUsageLimitPresentation.title(provider: "Codex", account: "spare"),
            "Codex · spare · usage limit")
        XCTAssertEqual(ChatUsageLimitPresentation.title(provider: "Codex", account: nil),
            "Codex · account not reported · usage limit")
    }
}
