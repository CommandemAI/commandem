import XCTest
@testable import CommandemMenuBar

/// Two chats on one Account must show the same exact percentage.
@MainActor
final class ClaudeAccountReadingsTests: XCTestCase {
    private func report(five: Double, seven: Double, ageSeconds: TimeInterval) throws -> CommandemUsage.Report {
        let at = ISO8601DateFormatter().string(from: Date().addingTimeInterval(-ageSeconds))
        let raw = """
        {"total":{},"projects":[],"claude":{"captured_at":"\(at)",
         "five_hour":{"used_percentage":\(five)},"seven_day":{"used_percentage":\(seven)}}}
        """
        return try JSONDecoder().decode(CommandemUsage.Report.self, from: Data(raw.utf8))
    }

    func testIdleTabShowsTheFreshestReadingOfItsAccount() throws {
        let store = ClaudeAccountReadings()
        let old = try report(five: 52, seven: 30, ageSeconds: 3600)
        let new = try report(five: 69, seven: 31, ageSeconds: 60)
        // Active tab fetched the new reading; idle tab still holds the old one.
        store.offer(account: "work", report: new)
        let idleLocal = old
        let activeLocal = new
        let idleShown = ClaudeQuotaPresentation.windows(
            usage: store.freshest(account: "work", local: idleLocal), rateLimit: nil)
        let activeShown = ClaudeQuotaPresentation.windows(
            usage: store.freshest(account: "work", local: activeLocal), rateLimit: nil)
        XCTAssertEqual(idleShown.map(\.usedPercentage), activeShown.map(\.usedPercentage))
        XCTAssertEqual(idleShown.first?.usedPercentage, 69)
    }

    func testIncomparableLaterArrivalWins() throws {
        let stamped = try report(five: 52, seven: 30, ageSeconds: 60)
        let raw = #"{"total":{},"projects":[],"claude":{"five_hour":{"used_percentage":70},"seven_day":{"used_percentage":31}}}"#
        let unstamped = try JSONDecoder().decode(CommandemUsage.Report.self, from: Data(raw.utf8))
        XCTAssertNil(ClaudeAccountReadings.capturedAt(unstamped))
        let winner = ClaudeAccountReadings.fresher(stamped, unstamped)
        XCTAssertEqual(winner.real?.fiveHour?.usedPercentage, 70)
    }

    private func unstamped(five: Double) throws -> CommandemUsage.Report {
        let raw = #"{"total":{},"projects":[],"claude":{"five_hour":{"used_percentage":\#(five)},"seven_day":{"used_percentage":31}}}"#
        return try JSONDecoder().decode(CommandemUsage.Report.self, from: Data(raw.utf8))
    }

    func testStoreUnstampedReportBeatsIdlePaneStampedOne() throws {
        let store = ClaudeAccountReadings()
        store.offer(account: "w", report: try unstamped(five: 70))
        let idleLocal = try report(five: 52, seven: 30, ageSeconds: 600)
        XCTAssertEqual(store.freshest(account: "w", local: idleLocal)?.real?.fiveHour?.usedPercentage, 70)
    }

    func testLaterUnstampedOfferReplacesEarlierUnstamped() throws {
        let store = ClaudeAccountReadings()
        store.offer(account: "w", report: try unstamped(five: 40))
        store.offer(account: "w", report: try unstamped(five: 55))
        XCTAssertEqual(store.freshest(account: "w", local: nil)?.real?.fiveHour?.usedPercentage, 55)
    }

    func testOlderOfferNeverReplacesNewerAndAccountsStaySeparate() throws {
        let store = ClaudeAccountReadings()
        let old = try report(five: 52, seven: 30, ageSeconds: 3600)
        let new = try report(five: 69, seven: 31, ageSeconds: 60)
        store.offer(account: "a", report: new)
        store.offer(account: "a", report: old)
        XCTAssertEqual(store.freshest(account: "A", local: nil)?.real?.fiveHour?.usedPercentage, 69)
        XCTAssertNil(store.freshest(account: "b", local: nil))
    }

    func testTooltipNamesWindowsAndReadingAge() throws {
        let r = try report(five: 69, seven: 31, ageSeconds: 7200)
        let help = ClaudeQuotaPresentation.help(usage: r, rateLimit: nil, promptTokens: 0,
                                                outputTokens: 0, tokenUsageReported: false)
        XCTAssertTrue(help.contains("5h and 7d windows, captured 2h ago"), help)
    }
}
