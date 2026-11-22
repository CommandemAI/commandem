import XCTest
@testable import CommandemMenuBar

final class ProfileUsageTruthTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_800_000_000)
    func testUnknownAndPartialCountsCannotLookLikeZeroOrExactButKeepPositiveRecords() {
        for status in [nil, "partial", "stale", "future-value"] as [String?] {
            var input = ProfileMenuInput(rows: [], now: now)
            input.lanesAtLimitStatus = status
            let empty = ProfileMenuBuilder.rows(input)
            XCTAssertTrue(empty.contains { $0.title.contains("count is unknown") })
            input.lanesAtLimit = [.init(provider: "codex", account: "work", tabs: 2)]
            let positive = ProfileMenuBuilder.rows(input).first { $0.action == .openLimitedChats }
            XCTAssertTrue(positive?.title.contains("Last recorded") == true)
            XCTAssertTrue(positive?.title.contains("2 chats") == true)
            XCTAssertTrue(positive?.title.contains("coverage incomplete") == true)
        }
        var known = ProfileMenuInput(rows: [], now: now)
        known.lanesAtLimitStatus = "available"
        XCTAssertFalse(ProfileMenuBuilder.rows(known).contains { $0.title.contains("count is unknown") })
        known.lanesAtLimit = [.init(provider: "codex", account: "work", tabs: 2)]
        XCTAssertTrue(ProfileMenuBuilder.rows(known).contains { $0.title == ProfileMenuBuilder.limitedChatsTitle(2) })
    }
    func testRetainedPercentagesWithMissingOrOldAgeAreQualifiedInBothSurfaces() {
        for age in [nil, 901] as [Int?] {
            var row = FleetUsageRow(provider: "codex", account: "work", kind: "subscription", window: "7d", used_pct: 97, freshness: age, source: "fixture", limit_state: "at", cache_state: "fresh")
            let menu = ProfileUsageText.value(rows: [row], provider: "codex", account: "work", now: now, timeZone: TimeZone(identifier: "UTC")!)
            let footer = ProfileFooterSummary.make(rows: [row], defaultAccounts: ["codex":"work"], now: now)
            XCTAssertTrue(menu.text.contains("stale")); XCTAssertTrue(menu.spoken.contains("Last reported"))
            XCTAssertTrue(footer.figure?.contains("stale") == true)
            XCTAssertTrue(footer.figure?.contains(age == nil ? "age unknown" : "age 15m") == true)
            row.used_pct = nil
            XCTAssertNil(ProfileFooterSummary.make(rows: [row], defaultAccounts: ["codex":"work"], now: now).figure)
        }
    }
    func testMissingLimitVocabularyNeverBecomesAnOKState() {
        let row = FleetUsageRow(provider: "codex", account: "work", kind: "subscription", window: "7d", used_pct: 97, freshness: 1, source: "fixture")
        let value = ProfileUsageText.value(rows: [row], provider: "codex", account: "work", now: now, timeZone: TimeZone(identifier: "UTC")!)
        XCTAssertEqual(value.state, .unknown)
        XCTAssertFalse(value.text.contains("At limit"), "Swift must not derive Go's threshold")
    }

}

final class ProfileUsageLimitedRowTests: XCTestCase {
    func testReportedLimitWithoutPercentRendersOutUntil() {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let until = ISO8601DateFormatter().string(from: now.addingTimeInterval(3600))
        let row = FleetUsageRow(provider: "antigravity", account: "gmail", kind: "subscription", window: "plan", evidence: "reported", resets_at: until, source: "fixture", limit_state: "at")
        let value = ProfileUsageText.value(rows: [row], provider: "antigravity", account: "gmail", now: now, timeZone: TimeZone(identifier: "UTC")!)
        XCTAssertTrue(value.text.hasPrefix("out until "), value.text)
        XCTAssertEqual(value.state, .at)
        let expired = FleetUsageRow(provider: "antigravity", account: "gmail", kind: "subscription", window: "plan", evidence: "unreported", source: "fixture", limit_state: "unknown")
        XCTAssertEqual(ProfileUsageText.value(rows: [expired], provider: "antigravity", account: "gmail", now: now, timeZone: TimeZone(identifier: "UTC")!).text, ProfileUsageText.notReported)
    }
}
