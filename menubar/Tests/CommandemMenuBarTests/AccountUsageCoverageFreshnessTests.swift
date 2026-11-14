import XCTest
@testable import CommandemMenuBar

@MainActor final class AccountUsageCoverageFreshnessTests: XCTestCase {
    @MainActor private final class Clock { var value = Date(timeIntervalSince1970: 1_800_000_000) }
    private actor Script {
        var calls: [[String]] = []
        var results: [CommandemExec.Result]
        init(_ results: [CommandemExec.Result]) { self.results = results }
        func read(_ args: [String]) -> CommandemExec.Result { calls.append(args); return results.removeFirst() }
    }
    private func good(_ now: Date, status: String? = "available") -> CommandemExec.Result {
        let asOf = ISO8601DateFormatter().string(from: now.addingTimeInterval(-10))
        let field = status.map { ",\"lanes_at_limit_coverage\":\"\($0)\"" } ?? ""
        return .init(ok: true, output: """
        {"schema_version":1,"lanes_at_limit_status":"available","rows":[{"provider":"codex","account":"work","kind":"subscription","window":"7d","used_pct":97,"source":"fixture","freshness":10,"as_of":"\(asOf)","limit_state":"at","cache_state":"fresh"}],"lanes_at_limit":[{"provider":"codex","account":"work","tabs":2}]\(field)}
        """, stderr: "", exitCode: 0)
    }
    func testCoverageSurvivesDecodeAndMissingRemainsUnknown() {
        guard case .snapshot(let known) = AccountUsageStore.decode(ok: true, output: good(Clock().value, status: "partial").output, stderr: ""),
              case .snapshot(let old) = AccountUsageStore.decode(ok: true, output: good(Clock().value, status: nil).output, stderr: "") else { return XCTFail("fixture did not decode") }
        XCTAssertEqual(known.lanesAtLimitStatus, "partial")
        XCTAssertNil(old.lanesAtLimitStatus)
        XCTAssertEqual(old.lanesAtLimit.count, 1, "unknown coverage must retain known positive records")
    }
    func testFailedRefreshRetainsButAgesMenuAndFooterWithoutAProbe() async {
        let clock = Clock()
        let failure = CommandemExec.Result(ok: false, output: "", stderr: "fixture failure", exitCode: 1)
        let script = Script([good(clock.value), failure, failure])
        let store = AccountUsageStore(fetch: { _, args in await script.read(args) }, now: { clock.value })
        await store.refresh()
        let historical = store.snapshot
        XCTAssertEqual(store.rows?.first?.freshness, 10)
        XCTAssertEqual(store.lanesAtLimitStatus, "available")
        clock.value = clock.value.addingTimeInterval(120)
        await store.refresh()
        XCTAssertEqual(store.snapshot, historical, "raw evidence remains unchanged")
        XCTAssertEqual(store.rows?.first?.freshness, 130)
        XCTAssertEqual(store.rows?.first?.cacheState, .stale)
        XCTAssertEqual(store.lanesAtLimitStatus, "stale")
        let value = ProfileUsageText.value(rows: store.rows, provider: "codex", account: "work", now: clock.value, timeZone: TimeZone(identifier: "UTC")!)
        XCTAssertTrue(value.text.contains("stale")); XCTAssertTrue(value.text.contains("age 2m"))
        XCTAssertTrue(value.spoken.contains("Last reported"))
        let footer = ProfileFooterSummary.make(rows: store.rows, defaultAccounts: ["codex":"work"], now: clock.value)
        XCTAssertTrue(footer.figure?.contains("stale") == true); XCTAssertTrue(footer.figure?.contains("age 2m") == true)
        XCTAssertTrue(footer.accessibilityLabel(name: "").contains("Stale usage"))
        clock.value = clock.value.addingTimeInterval(600)
        await store.refresh() // Same error must still publish a newer observation.
        XCTAssertEqual(store.rows?.first?.freshness, 730)
        XCTAssertEqual(store.lastObservation, clock.value)
        let calls = await script.calls
        XCTAssertEqual(calls, Array(repeating: AccountUsageStore.cachedArguments, count: 3))
        let beforeRenderCalls = await script.calls.count
        _ = store.rows; _ = store.lanesAtLimitStatus
        _ = ProfileFooterSummary.make(rows: store.rows, defaultAccounts: ["codex":"work"], now: clock.value)
        let afterRenderCalls = await script.calls.count
        XCTAssertEqual(beforeRenderCalls, afterRenderCalls)
    }
    func testNeverLoadedFailureDoesNotBecomeZeroOrComplete() async {
        let store = AccountUsageStore(fetch: { _, _ in .init(ok: false, output: "", stderr: "fixture", exitCode: 1) })
        await store.refresh()
        XCTAssertNil(store.rows); XCTAssertNil(store.snapshot); XCTAssertNil(store.lanesAtLimitStatus)
        XCTAssertNil(ProfileFooterSummary.make(rows: store.rows, defaultAccounts: [:]).figure)
    }
    func testFailedWarmCannotBeHiddenByASuccessfulCachedRead() async {
        let clock = Clock()
        let script = Script([good(clock.value), .init(ok: false, output: "", stderr: "warm fixture failure", exitCode: 1), good(clock.value)])
        let store = AccountUsageStore(fetch: { _, args in await script.read(args) }, now: { clock.value })
        await store.refresh()
        clock.value = clock.value.addingTimeInterval(120)
        await store.warm()
        XCTAssertNil(store.lastError, "cached read itself succeeded")
        XCTAssertNotNil(store.lastWarmError)
        XCTAssertEqual(store.rows?.first?.used_pct, 97)
        XCTAssertEqual(store.rows?.first?.cacheState, .stale)
        XCTAssertEqual(store.rows?.first?.freshness, 130)
        XCTAssertEqual(store.lanesAtLimitStatus, "stale")
        let calls = await script.calls
        XCTAssertEqual(calls, [AccountUsageStore.cachedArguments, AccountUsageStore.warmArguments, AccountUsageStore.cachedArguments])
    }

    func testSlowSuccessfulReadDoesNotReDateCapturedLaneEvidence() async {
        let clock = Clock()
        let startedAt = clock.value
        let response = good(startedAt)
        let store = AccountUsageStore(fetch: { _, _ in
            await MainActor.run { clock.value = clock.value.addingTimeInterval(60) }
            return response
        }, now: { clock.value })
        await store.refresh()
        XCTAssertEqual(store.lastSuccess, clock.value)
        XCTAssertEqual(store.lastSuccessfulReadStarted, startedAt)
        XCTAssertEqual(store.rows?.first?.freshness, 70)
        XCTAssertEqual(store.lanesAtLimitStatus, "stale", "receipt time cannot re-date old passive evidence")
    }

}
