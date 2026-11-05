import Foundation
import XCTest
@testable import CommandemMenuBar

/// Pure synthetic values: the decisions that keep "unknown" from drawing as a zero,
/// an empty bar or an all-clear. No view, filesystem or owner data.
final class ProjectOverviewModelTests: XCTestCase {
    private var cal: Calendar {
        var c = Calendar(identifier: .gregorian); c.timeZone = TimeZone(identifier: "UTC")!; return c
    }
    private let now = ISO8601DateFormatter().date(from: "2026-11-05T12:00:00Z")!

    private func receipt(_ reason: String, at: String = "2026-11-04T10:00:00Z", id: String = "r1",
                         check: String? = nil, gate: String? = nil) -> OverviewReceipt {
        let g = gate.map { "{\"status\":\"\($0)\"}" } ?? "null"
        let c = check.map { "\"\($0)\"" } ?? "null"
        let json = """
        {"project":"P","task":"do a thing\\nsecond line","reason":"\(reason)","run_id":"\(id)",
         "finished_at":"\(at)","agent":"codex","check_outcome":\(c),"gate":\(g)}
        """
        return try! JSONDecoder().decode(OverviewReceipt.self, from: Data(json.utf8))
    }

    // MARK: unknown versus zero

    func testUnavailableTilesSayUnknownNotZero() {
        for t in [OverviewTiles.checks(.unavailable("x")),
                  OverviewTiles.runs7d(.unavailable("x"), now: now, calendar: cal),
                  OverviewTiles.missions(.unavailable("x")),
                  OverviewTiles.cost30d(.unavailable("x")),
                  OverviewTiles.uncommitted(nil, why: "x"),
                  OverviewTiles.aheadBehind(nil, why: "x", now: now)] {
            XCTAssertEqual(t.value, "Unknown", t.id)
            XCTAssertTrue(t.unknown, t.id)
            XCTAssertEqual(t.detail, "x", t.id)
        }
    }

    func testMeasuredZeroIsZeroButNoChecksIsNotAPass() {
        let runs = OverviewTiles.runs7d(.ok([]), now: now, calendar: cal)
        XCTAssertEqual(runs.value, "0")
        XCTAssertFalse(runs.unknown)
        // No saved checks reads "None", never "0 failing" or an all-clear.
        let checks = OverviewTiles.checks(.ok([]))
        XCTAssertEqual(checks.value, "None")
        XCTAssertTrue(checks.unknown)
        XCTAssertEqual(checks.tone, .neutral)
        XCTAssertEqual(OverviewTiles.cost30d(.ok(0)).value, "None")
        XCTAssertEqual(OverviewTiles.missions(.ok(.init(done: 0, now: 0, next: 0, later: 0))).value, "None")
    }

    func testCheckStatesNeverCountUnknownAsPassing() {
        let t = OverviewTiles.checks(.ok([OverviewCheck(name: "a", ok: true), OverviewCheck(name: "b", ok: nil)]))
        XCTAssertEqual(t.value, "1 passing")
        XCTAssertEqual(t.detail, "1 unknown")
        XCTAssertEqual(t.tone, .neutral)   // colour only when something is wrong
        let bad = OverviewTiles.checks(.ok([OverviewCheck(name: "a", ok: false), OverviewCheck(name: "b", ok: true)]))
        XCTAssertEqual(bad.value, "1 failing")
        XCTAssertEqual(bad.tone, .failed)
        let allUnknown = OverviewTiles.checks(.ok([OverviewCheck(name: "a", ok: nil)]))
        XCTAssertTrue(allUnknown.unknown)
    }

    func testDirtyWithoutCountIsSomeNotZero() {
        let json = #"{"branch":"main","dirty":true,"ahead":0,"behind":0}"#
        let g = try! JSONDecoder().decode(ProjectDashboardSnapshot.GitFacts.self, from: Data(json.utf8))
        let t = OverviewTiles.uncommitted(OverviewGit(g), why: "")
        XCTAssertEqual(t.value, "Some")
        XCTAssertTrue(t.unknown)
        let clean = #"{"branch":"main","dirty":false,"ahead":0,"behind":0,"dirty_file_count":0}"#
        let c = try! JSONDecoder().decode(ProjectDashboardSnapshot.GitFacts.self, from: Data(clean.utf8))
        XCTAssertEqual(OverviewTiles.uncommitted(OverviewGit(c), why: "").value, "0")
    }

    func testAheadBehindNamesFetchAgeInsteadOfClaimingInSync() {
        let json = #"{"branch":"main","dirty":false,"ahead":0,"behind":0}"#
        let g = try! JSONDecoder().decode(ProjectDashboardSnapshot.GitFacts.self, from: Data(json.utf8))
        let t = OverviewTiles.aheadBehind(OverviewGit(g), why: "", now: now)
        XCTAssertEqual(t.value, "0 / 0")
        XCTAssertEqual(t.detail, "Fetch time not reported")
    }

    func testFailedReceiptsSourceDoesNotBecomeAnEmptyChart() {
        let inputs = ProjectOverviewInputs(
            project: "P", dashboard: .unavailable("gone"), receipts: .unavailable("boom"),
            missionCounts: .unavailable("m"), estCost30d: .unavailable("c"),
            commitDates: .unavailable("g"), checks: .unavailable("k"))
        let m = ProjectOverviewModel.make(inputs, now: now, calendar: cal)
        XCTAssertEqual(m.runs, .unavailable("boom"))
        XCTAssertEqual(m.commits, .unavailable("g"))
        XCTAssertNil(m.agents.value)
        XCTAssertNil(m.changes.value)          // no news-only list posing as "nothing finished"
        XCTAssertNil(m.needsYou.value)         // never an all-clear
        XCTAssertEqual(m.savedLine, "Saved data could not be read")
    }

    // MARK: day bins

    func testCommitBinsAreThirtyDaysAndZeroDaysAreRealZeros() {
        let d = OverviewDates.parse("2026-11-04T23:30:00Z")!
        let bins = OverviewBins.commits([d, d, OverviewDates.parse("2026-10-01T00:00:00Z")!], now: now, calendar: cal)
        XCTAssertEqual(bins.count, 30)
        XCTAssertEqual(bins.last?.count, 0)                       // today
        XCTAssertEqual(bins[bins.count - 2].count, 2)             // yesterday
        XCTAssertEqual(bins.reduce(0) { $0 + $1.count }, 2)       // older than the window is dropped
    }

    func testRunBinsKeepUnclassifiedOutOfTheBars() {
        let s = OverviewBins.runs([receipt("verified"), receipt("blocked", id: "r2"),
                                   receipt("sentinel", id: "r3"), receipt("something-new", id: "r4")],
                                  now: now, calendar: cal)
        XCTAssertEqual(s.total, 3)
        XCTAssertEqual(s.unclassified, 1)
        let day = s.bins[s.bins.count - 2]
        XCTAssertEqual([day.verified, day.unverified, day.failed], [1, 1, 1])
    }

    func testNiceMax() {
        XCTAssertEqual([0, 1, 4, 5, 6, 8, 11, 27, 60, 101].map(OverviewBins.niceMax),
                       [1, 1, 4, 5, 10, 10, 20, 50, 100, 200])
    }

    // MARK: outcomes (Debrief reading)

    func testOutcomeClassification() {
        XCTAssertEqual(OverviewOutcome.classify(receipt("verified")), .verified)
        XCTAssertEqual(OverviewOutcome.classify(receipt("done", check: "passed", gate: "passed")), .verified)
        XCTAssertEqual(OverviewOutcome.classify(receipt("done")), .unverified)       // no gate: never success
        XCTAssertEqual(OverviewOutcome.classify(receipt("sentinel")), .unverified)
        XCTAssertEqual(OverviewOutcome.classify(receipt("gate-rejected", gate: "rejected")), .failed)
        XCTAssertEqual(OverviewOutcome.classify(receipt("error")), .failed)
        // A failure reason wins over a passed check recorded earlier.
        XCTAssertEqual(OverviewOutcome.classify(reason: "blocked", checkOutcome: "passed", gateStatus: "passed"), .failed)
        XCTAssertNil(OverviewOutcome.classify(receipt("brand-new-reason")))
    }

    // MARK: agents

    private func tracker(_ rows: [[String: Any]]) -> [ProjectDashboardSnapshot.TrackerRow] {
        let hint: [String: Any] = ["available": false, "reason": "r"]
        let full = rows.map { r -> [String: Any] in
            var o: [String: Any] = ["kind": "lane", "id": "x", "agent": "claude", "model": NSNull(), "account": NSNull(),
                                    "state": "idle", "live_verified": false, "current_task": NSNull(),
                                    "recorded_task": NSNull(), "run_id": NSNull(), "session_id": NSNull(),
                                    "last_completed": NSNull(), "actions": ["open": hint, "steer": hint, "stop": hint]]
            for (k, v) in r { o[k] = v }
            return o
        }
        let data = try! JSONSerialization.data(withJSONObject: full)
        return try! JSONDecoder().decode([ProjectDashboardSnapshot.TrackerRow].self, from: data)
    }

    func testIdenticalTasklessLanesCollapseWithACount() {
        let rows = tracker((0..<5).map { ["id": "l\($0)"] } + [["id": "w", "state": "executing", "current_task": "build it"]])
        let list = OverviewAgents.rows(rows, receipts: nil, now: now)
        XCTAssertEqual(list.rows.count, 2)
        XCTAssertEqual(list.rows.first { $0.task == nil }?.count, 5)
        XCTAssertEqual(list.rows.first { $0.task != nil }?.count, 1)
    }

    func testUnknownStateStaysVisiblyUnknownAndRecordedTaskIsNotCurrent() {
        let rows = tracker([["id": "a", "state": "weird-new-state", "recorded_task": "a stored label"]])
        let r = OverviewAgents.rows(rows, receipts: nil, now: now).rows[0]
        XCTAssertTrue(r.stateLabel.hasPrefix("Unknown"))
        XCTAssertTrue(r.taskIsRecorded)
        XCTAssertNil(r.result)       // no exact run id and no last_completed: nothing invented
    }

    func testResultJoinsOnlyOnExactRunID() {
        let rows = tracker([["id": "a", "kind": "run", "run_id": "r1", "state": "done", "recorded_task": "t"],
                            ["id": "b", "kind": "run", "run_id": "other", "state": "done", "recorded_task": "t"]])
        let list = OverviewAgents.rows(rows, receipts: [receipt("verified", id: "r1")], now: now)
        XCTAssertEqual(list.rows[0].result?.outcome, .verified)
        XCTAssertNil(list.rows[1].result)
    }

    // MARK: missions

    func testMissionWithNoTasksHasNoBar() {
        XCTAssertNil(OverviewMissionRow(id: "a", title: "t", status: "now", done: 0, total: 0).fraction)
        XCTAssertEqual(OverviewMissionRow(id: "a", title: "t", status: "now", done: 8, total: 11).fraction!, 8.0 / 11.0, accuracy: 1e-9)
        XCTAssertEqual(OverviewMissionRow(id: "a", title: "t", status: "now", done: 0, total: 4).fraction, 0)
    }

    func testCostIsAnEstimateAndCompacts() {
        XCTAssertEqual(OverviewTiles.compactUSD(4582.37), "$4.6K")
        XCTAssertEqual(OverviewTiles.compactUSD(16.508), "$16.51")
        XCTAssertTrue(OverviewTiles.cost30d(.ok(12)).detail!.contains("not an invoice"))
    }

    func testRunTitleDoesNotPresentBoilerplateAsTheGoal() {
        let boiler = try! JSONDecoder().decode(OverviewReceipt.self, from: Data("""
        {"project":"P","task":"ENVIRONMENT (read first): you are an unattended agent","reason":"verified",
         "run_id":"r","finished_at":"2026-11-04T10:00:00Z","kind":"autopilot","diff_stat":"2 files changed, 5 insertions(+)"}
        """.utf8))
        XCTAssertEqual(OverviewText.runTitle(boiler), "Autopilot run: 2 files changed, 5 insertions(+)")
        XCTAssertEqual(OverviewText.runTitle(receipt("verified")), "do a thing")
    }

    func testAgentTotalCountsFoldedAndHiddenRows() {
        let rows = tracker((0..<9).map { ["id": "l\($0)"] } + (0..<3).map { ["id": "t\($0)", "recorded_task": "task \($0)"] })
        let list = OverviewAgents.rows(rows, receipts: nil, cap: 2, now: now)
        XCTAssertEqual(list.totalCount, 12)
    }
}
