import Foundation
import XCTest
@testable import CommandemMenuBar

final class ProjectOverviewActivityTests: XCTestCase {
    private let ready = #"{"all_agents":{"total":{"tokens":42},"by_agent":[{"provider":"codex","tokens":42}],"coverage":[],"cache":{"files_pending":0},"daily":[],"daily_tz":"UTC"}}"#

    private func fixture(cached: String? = nil, warmDelay: Double = 0) throws -> (root: URL, bin: URL, calls: URL) {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false)
        let bin = root.appendingPathComponent("commandem"), calls = root.appendingPathComponent("calls")
        let quick = cached ?? ready
        let script = """
        #!/bin/sh
        printf '%s\\n' "$*" >> '\(calls.path)'
        case " $* " in
          *" --cache-only "*) printf '%s' '\(quick)' ;;
          *) : > '\(root.appendingPathComponent("warm-active").path)'; /bin/sleep \(warmDelay); printf '%s' '\(ready)'; rm -f '\(root.appendingPathComponent("warm-active").path)' ;;
        esac
        """
        try script.write(to: bin, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: bin.path)
        return (root, bin, calls)
    }

    @MainActor
    func testOverviewReusesTheUsageCachedRead() async throws {
        let f = try fixture()
        defer { try? FileManager.default.removeItem(at: f.root) }
        let project = f.root.lastPathComponent
        _ = await UsageTokens.fetch(commandemPath: f.bin.path, period: .month, project: project) { _ in }
        let before = try String(contentsOf: f.calls, encoding: .utf8)
        let result = await OverviewExtrasLoader.loadTokens(commandemPath: f.bin.path, project: project)
        XCTAssertEqual(result.value?.total, 42)
        XCTAssertEqual(try String(contentsOf: f.calls, encoding: .utf8), before,
                       "Opening Overview must reuse Usage's cached report without another loader")
    }

    @MainActor
    func testConcurrentUsageAndOverviewShareOneWarmRead() async throws {
        let f = try fixture(cached: #"{"all_agents":{"total":{"tokens":0},"by_agent":[],"coverage":[],"daily":[],"cache":{"files_pending":2}}}"#, warmDelay: 1)
        defer { try? FileManager.default.removeItem(at: f.root) }
        let partial = expectation(description: "Usage received the cold-cache report")
        let usage = Task {
            await UsageTokens.fetch(commandemPath: f.bin.path, period: .month, project: f.root.lastPathComponent) { _ in partial.fulfill() }
        }
        await fulfillment(of: [partial], timeout: 5)
        try await Task.sleep(nanoseconds: 50_000_000)
        XCTAssertTrue(FileManager.default.fileExists(atPath: f.root.appendingPathComponent("warm-active").path),
                      "INSTRUMENT_INVALID: the first warm read must actually be in flight")
        let overview = await OverviewExtrasLoader.loadTokens(commandemPath: f.bin.path, project: f.root.lastPathComponent)
        let original = await usage.value
        guard case .success(let report) = original else { return XCTFail("Usage did not complete") }
        XCTAssertEqual(report.allAgents?.total?.tokens, 42)
        XCTAssertEqual(overview.value?.total, 42)
        let calls = try String(contentsOf: f.calls, encoding: .utf8).split(separator: "\n")
        XCTAssertEqual(calls.filter { !$0.contains("--cache-only") }.count, 1,
                       "Usage and Overview must share the ongoing archive read")
    }

    @MainActor
    func testCancelDuringPendingCannotPublishLateActivity() async throws {
        let f = try fixture(cached: #"{"all_agents":{"total":{"tokens":0},"by_agent":[],"coverage":[],"daily":[],"cache":{"files_pending":2}}}"#)
        defer { try? FileManager.default.removeItem(at: f.root) }
        var activityCalls = 0
        var pendingCalls = 0
        var job: Task<OverviewSource<OverviewTokens>, Never>?
        job = Task {
            await OverviewExtrasLoader.loadTokens(commandemPath: f.bin.path, project: f.root.lastPathComponent,
                onPending: { _ in pendingCalls += 1; job?.cancel() },
                onActivity: { _ in activityCalls += 1 })
        }
        let cancelled = await job!.value
        XCTAssertNil(cancelled.value)
        XCTAssertEqual(pendingCalls, 1, "The cache-pending branch must actually be delivered")
        XCTAssertEqual(activityCalls, 0, "Cancellation during the partial callback must fence the next publication")
        let healthy = await OverviewExtrasLoader.loadTokens(commandemPath: f.bin.path, project: f.root.lastPathComponent,
            onActivity: { _ in activityCalls += 1 })
        XCTAssertEqual(healthy.value?.total, 42)
        XCTAssertEqual(activityCalls, 1, "An uncanceled consumer must still receive activity")
    }

    func testOverviewUsesTheSharedArchiveOnlyRead() async throws {
        let f = try fixture()
        defer { try? FileManager.default.removeItem(at: f.root) }
        let result = await OverviewExtrasLoader.loadTokens(commandemPath: f.bin.path, project: f.root.lastPathComponent)
        XCTAssertEqual(result.value?.total, 42)
        let calls = try String(contentsOf: f.calls, encoding: .utf8).split(separator: "\n")
        XCTAssertFalse(calls.isEmpty)
        XCTAssertTrue(calls.allSatisfy { $0.contains("--archive-only") })
    }
}

extension ProjectOverviewActivityTests {
    private var now: Date { OverviewDates.parse("2026-11-05T12:00:00Z")! }

    func testPendingAndUnknownDailyDataNeverBecomeZeroDays() throws {
        let cases = [
            #"{"total":{"tokens":0},"daily":[],"coverage":[],"cache":{"files_pending":2}}"#,
            #"{"total":{"tokens":0},"coverage":[],"cache":{"files_pending":0}}"#,
            #"{"total":{"tokens":0},"daily":[{"day":"2026-11-05","tokens":"unknown","cache_read_tokens":0}],"coverage":[],"cache":{"files_pending":0}}"#,
            #"{"total":{"tokens":42},"daily":[],"coverage":[],"cache":{"files_pending":0}}"#,
            #"{"total":{"tokens":42},"daily":[{"day":"2026-11-05","tokens":42,"cache_read_tokens":0}],"coverage":[],"cache":{"files_pending":0}}"#,
            #"{"total":{"tokens":0},"daily":[],"coverage":[{"provider":"codex","evidence":"unknown"}],"cache":{"files_pending":0}}"#
        ]
        for archive in cases {
            let report = try XCTUnwrap(UsageTokens.decode("{\"all_agents\":\(archive)}"))
            XCTAssertNil(OverviewActivity.make(report, now: now).value, archive)
        }
        let measured = try XCTUnwrap(UsageTokens.decode(#"{"all_agents":{"total":{"tokens":0},"daily":[],"coverage":[{"provider":"codex","evidence":"none_found"}],"cache":{"files_pending":0},"daily_tz":"UTC"}}"#))
        let empty = try XCTUnwrap(OverviewActivity.make(measured, now: now).value)
        XCTAssertEqual(empty.days.count, 30)
        XCTAssertTrue(empty.days.allSatisfy { $0.total == 0 })
    }

    func testUnknownCacheStateDoesNotDrawAnEmptyGraph() throws {
        for cache in ["null", "{}", #"{"files_pending":"later"}"#, #"{"files_pending":-1}"#] {
            let report = try XCTUnwrap(UsageTokens.decode("{\"all_agents\":{\"total\":{\"tokens\":0},\"daily\":[],\"coverage\":[],\"cache\":\(cache)}}"))
            XCTAssertNil(OverviewActivity.make(report, now: now).value, cache)
        }
    }

    func testThirtyDaysUseUsageAgentSplitsAndUnreadNamesAppearOnce() throws {
        let report = UsageFixtures.report(now: now, days: 30)
        let activity = try XCTUnwrap(OverviewActivity.make(report, now: now).value)
        XCTAssertEqual(activity.days.count, 30)
        XCTAssertEqual(activity.days, Array(UsageChart.days(report.allAgents!.daily!, period: .month,
            tz: report.allAgents!.dailyTZ, now: now).suffix(30)))
        XCTAssertEqual(UsageChart.agents(in: activity.days), ["claude", "codex", "gemini"])
        for name in Set((report.allAgents?.coverage ?? []).filter { $0.evidence == "not_read" }
            .map { OverviewTokensParse.agentName($0.provider) }) {
            XCTAssertEqual(activity.notes.joined(separator: " ").components(separatedBy: name).count - 1, 1,
                           "Every unread agent must be named once beside the activity chart")
        }
        let pending = try XCTUnwrap(UsageTokens.decode(#"{"all_agents":{"total":{"tokens":0},"daily":[],"coverage":[{"provider":"antigravity","evidence":"not_read"},{"provider":"antigravity","evidence":"not_read"}],"cache":{"files_pending":2}}}"#))
        let reason = try XCTUnwrap(OverviewActivity.make(pending, now: now).reason)
        XCTAssertEqual(reason.components(separatedBy: "Antigravity").count - 1, 1)
    }
}
