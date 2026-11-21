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

    private func receipt(_ reason: String = "done", at: String = "2026-11-04T10:00:00Z", id: String = "r1",
                         outcome: String? = nil, note: String? = nil, title: String? = nil) -> OverviewReceipt {
        // A "verified" fixture is one Go's rule calls verified (trust_state),
        // which is what the Verified bucket needs since 2026-11-13. The
        // frozen outcome word alone is covered by VerifiedOneMeaningTests.
        let v = outcome.map { o -> String in
            let trust = o == "verified" ? ",\"trust_state\":\"verified\",\"trust_label\":\"Verified by check\"" : ""
            return "{\"outcome\":\"\(o)\",\"gate_state\":\"passed\",\"gate_source\":\"verify_command\",\"note\":\(note.map { "\"\($0)\"" } ?? "null")\(trust)}"
        } ?? "null"
        let t = title.map { ",\"title\":\"\($0)\"" } ?? ""
        let json = """
        {"project":"P","task":"do a thing\\nsecond line","reason":"\(reason)","run_id":"\(id)",
         "finished_at":"\(at)","agent":"codex","verdict":\(v)\(t)}
        """
        return try! JSONDecoder().decode(OverviewReceipt.self, from: Data(json.utf8))
    }

    // MARK: unknown versus zero

    func testUnavailableTilesSayUnknownNotZero() {
        for t in [OverviewTiles.checks(.unavailable("x")),
                  OverviewTiles.runs7d(.unavailable("x"), now: now, calendar: cal),
                  OverviewTiles.missions(.unavailable("x")),
                  OverviewTiles.tokens30d(.unavailable("x")),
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
        XCTAssertEqual(OverviewTiles.tokens30d(.ok(OverviewTokens(total: 0, perAgent: [], cacheReadShare: nil, claudeEstUSD: nil, notRead: []))).value, "None")
        XCTAssertEqual(OverviewTiles.missions(.ok(.init(done: 0, now: 0, next: 0, later: 0))).value, "None")
    }

    func testCheckStatesNeverCountUnknownAsPassing() {
        let t = OverviewTiles.checks(.ok([OverviewCheck(name: "a", ok: true), OverviewCheck(name: "b", ok: nil)]))
        XCTAssertEqual(t.value, "1 passing")
        XCTAssertEqual(t.detail, "1 unknown")
        XCTAssertEqual(t.tone, .neutral)   // partial coverage is not an all-clear
        let allPassing = OverviewTiles.checks(.ok([OverviewCheck(name: "a", ok: true), OverviewCheck(name: "b", ok: true)]))
        XCTAssertEqual(allPassing.value, "2 passing")
        XCTAssertNil(allPassing.detail)
        XCTAssertFalse(allPassing.unknown)
        XCTAssertEqual(allPassing.tone, .good)
        let bad = OverviewTiles.checks(.ok([OverviewCheck(name: "a", ok: false), OverviewCheck(name: "b", ok: true), OverviewCheck(name: "c", ok: nil)]))
        XCTAssertEqual(bad.value, "1 failing")
        XCTAssertEqual(bad.detail, "1 passing, 1 unknown")
        XCTAssertEqual(bad.tone, .failed)
        let allUnknown = OverviewTiles.checks(.ok([OverviewCheck(name: "a", ok: nil)]))
        XCTAssertTrue(allUnknown.unknown)
        XCTAssertEqual(allUnknown.tone, .neutral) // unknown results are never promoted to passing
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
            missionCounts: .unavailable("m"), tokens: .unavailable("c"),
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
        let s = OverviewBins.runs([receipt(outcome: "verified"), receipt(id: "r2", outcome: "failed"),
                                   receipt(id: "r3", outcome: "unverified"), receipt(id: "r4"),
                                   receipt(id: "r5", outcome: "brand-new")], now: now, calendar: cal)
        XCTAssertEqual(s.total, 3)
        XCTAssertEqual(s.unclassified, 2)       // no verdict, and an unknown outcome string
        let day = s.bins[s.bins.count - 2]
        XCTAssertEqual([day.verified, day.unverified, day.failed], [1, 1, 1])
    }

    func testChartCollapsesBelowThreeActiveDaysAndShowsAbove() {
        let two = OverviewBins.runs([receipt(at: "2026-11-04T10:00:00Z", outcome: "verified"),
                                     receipt(at: "2026-11-02T10:00:00Z", id: "b", outcome: "failed")], now: now, calendar: cal)
        XCTAssertEqual(two.activeDays, 2)
        XCTAssertFalse(two.showsChart)
        XCTAssertTrue(two.summaryLine.contains("2 agent jobs"))
        let three = OverviewBins.runs([receipt(at: "2026-11-04T10:00:00Z", outcome: "verified"),
                                       receipt(at: "2026-11-02T10:00:00Z", id: "b", outcome: "failed"),
                                       receipt(at: "2026-10-30T10:00:00Z", id: "c", outcome: "unverified")], now: now, calendar: cal)
        XCTAssertTrue(three.showsChart)
        // Many runs on one day is still not a chart.
        let oneDay = OverviewBins.runs((0..<40).map { receipt(id: "x\($0)", outcome: "verified") }, now: now, calendar: cal)
        XCTAssertFalse(oneDay.showsChart)
    }

    func testOldJobsCollapseEvenWhenTheySpanThreeDays() {
        let series = OverviewBins.runs([
            receipt(at: "2026-10-11T10:00:00Z", outcome: "verified"),
            receipt(at: "2026-10-12T10:00:00Z", id: "b", outcome: "failed"),
            receipt(at: "2026-10-13T10:00:00Z", id: "c", outcome: "unverified")
        ], now: now, calendar: cal)
        XCTAssertFalse(series.showsChart, "An old cluster must not draw an empty recent graph")
        XCTAssertEqual(series.summaryLine, "3 agent jobs, last on Oct 13. Chats aren't counted.")
    }

    func testFourteenDayCollapseUsesTheActualLastJobTime() {
        let old = [receipt(at: "2026-10-20T10:00:00Z", outcome: "verified"),
                   receipt(at: "2026-10-21T10:00:00Z", id: "b", outcome: "failed")]
        let boundary = OverviewBins.runs(old + [receipt(at: "2026-10-22T12:00:00Z", id: "c", outcome: "unverified")], now: now, calendar: cal)
        XCTAssertTrue(boundary.showsChart, "A job exactly 14 days ago is still recent")
        let stale = OverviewBins.runs(old + [receipt(at: "2026-10-22T11:59:59Z", id: "c", outcome: "unverified")], now: now, calendar: cal)
        XCTAssertFalse(stale.showsChart)
    }

    func testJobsTileCountsJobsWhoseOutcomeIsNotClassified() {
        let tile = OverviewTiles.runs7d(.ok([receipt()]), now: now, calendar: cal)
        XCTAssertEqual(tile.value, "1")
        XCTAssertEqual(tile.detail, "1 not classified")
        XCTAssertEqual(tile.label, "Agent jobs, 7 days")
    }

    func testEmptyJobsSayWhatWasMeasured() {
        let series = OverviewBins.runs([], now: now, calendar: cal)
        XCTAssertFalse(series.showsChart)
        XCTAssertEqual(series.summaryLine, "0 agent jobs in the last 30 days. Chats aren't counted.")
    }

    func testVerdictDrivesLabelsAndANonGatePassKeepsItsNote() {
        let r = receipt("verified", outcome: "unverified", note: "Verify command passed (not an outcome gate)")
        XCTAssertEqual(r.outcome, .unverified)
        XCTAssertEqual(r.verdict?.note, "Verify command passed (not an outcome gate)")
        XCTAssertEqual(receipt(outcome: "verified").outcome, .verified)
        XCTAssertNil(receipt().outcome)                 // older binary: no verdict, not guessed
        // Chart, tile and the finished-run badge all read the same verdict.
        let recs = [r, receipt(id: "g", outcome: "verified")]
        let series = OverviewBins.runs(recs, now: now, calendar: cal)
        let tile = OverviewTiles.runs7d(.ok(recs), now: now, calendar: cal)
        XCTAssertEqual(series.bins.reduce(0) { $0 + $1.verified }, 1)
        XCTAssertEqual(tile.detail, "1 verified, 1 unverified")
    }

    func testNiceMax() {
        XCTAssertEqual([0, 1, 4, 5, 6, 8, 11, 27, 60, 101].map(OverviewBins.niceMax),
                       [1, 1, 4, 5, 10, 10, 20, 50, 100, 200])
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

    func testRunningRequiresVerifiedWorkerAndUnownedLanesStayUnknown() {
        let rows = tracker([["id": "a", "kind": "run", "state": "executing", "current_task": "t", "live_verified": true],
                            ["id": "b", "kind": "run", "state": "executing", "current_task": "t", "live_verified": false],
                            ["id": "c", "kind": "lane", "state": "working"]])
        let list = OverviewAgents.rows(rows, receipts: nil, now: now)
        XCTAssertEqual(list.rows.first { $0.id == "a" }?.stateLabel, "Running")
        let b = list.rows.first { $0.id == "b" }!
        XCTAssertEqual(b.stateLabel, "Unknown")
        XCTAssertNil(b.stateNote, "unknown state is explained once in the card header")
        let lane = list.rows.first { $0.title.hasSuffix("lane") }!
        XCTAssertEqual(lane.stateLabel, "Unknown")      // a ledger state never reads Running
        XCTAssertNil(lane.stateNote, "do not repeat ledger jargon in every row")
    }

    func testAppOwnedLaneStateUsesPlainLabelsAndLastTurnAge() {
        let rows = tracker([["id": "idle", "state": "idle", "app_owned_state": true,
                             "last_turn_end": "2026-11-05T11:55:00Z", "recorded_task": "Review the plan"],
                            ["id": "busy", "state": "busy", "app_owned_state": true,
                             "current_task": "Working on the dashboard"]])
        let result = OverviewAgents.rows(rows, receipts: nil, now: now)
        XCTAssertEqual(result.rows.first { $0.id == "idle" }?.stateLabel, "Idle")
        XCTAssertEqual(result.rows.first { $0.id == "busy" }?.stateLabel, "Working")
        XCTAssertTrue(result.rows.first { $0.id == "idle" }?.stateNote?.contains("5m") == true)
        XCTAssertEqual(result.rows.first { $0.id == "idle" }?.task, "Review the plan")
    }

    func testOldFinishedRunsCollapseToOneLineAndAreNotCounted() {
        let old = (0..<7).map { ["id": "k\($0)", "kind": "run", "state": "killed", "recorded_task": "t"] as [String: Any] }
        let recent: [String: Any] = ["id": "d", "kind": "run", "state": "done", "run_id": "d", "recorded_task": "t"]
        let live: [String: Any] = ["id": "w", "kind": "run", "state": "executing", "current_task": "t", "live_verified": true]
        let rc = receipt("done", at: "2026-11-05T09:00:00Z", id: "d", outcome: "verified")
        let list = OverviewAgents.rows(tracker(old + [recent, live]), receipts: [rc], now: now)
        XCTAssertEqual(list.older?.count, 7)
        XCTAssertEqual(list.older?.breakdown, "7 killed")
        XCTAssertEqual(list.totalCount, 2)              // the live run and the recent one; history is not agents
        XCTAssertFalse(list.rows.contains { $0.stateLabel == "Killed" })
    }

    func testResultJoinsOnlyOnExactRunIDAndCarriesTheNonGateNote() {
        let rows = tracker([["id": "a", "kind": "run", "run_id": "r1", "state": "done", "recorded_task": "t"],
                            ["id": "b", "kind": "run", "run_id": "other", "state": "done", "recorded_task": "t"]])
        let rc = receipt("verified", at: "2026-11-05T09:00:00Z", id: "r1", outcome: "unverified", note: "Verify command passed (not an outcome gate)")
        let list = OverviewAgents.rows(rows, receipts: [rc], now: now)
        XCTAssertEqual(list.rows.first { $0.id == "a" }?.result?.outcome, .unverified)
        XCTAssertEqual(list.rows.first { $0.id == "a" }?.result?.note, "Verify command passed (not an outcome gate)")
        // Not joined to a receipt and not recent: collapsed as history, never given a result.
        XCTAssertEqual(list.older?.count, 1)
    }

    // MARK: needs you (the core's real row shape)

    func testNeedsYouDecodesTheRealRowShapeAndMapsActions() {
        let json = """
        [{"kind":"approval","title":"Bash: git push","detail":"","ref":"ap-1","created":"2026-11-05T01:00:00Z"},
         {"kind":"plan","title":"Plan: x","detail":"plan awaiting your approval","ref":"run-9"},
         {"kind":"blocked","title":"Add flag","detail":"blocked","ref":"run-7"},
         {"kind":"mystery","title":"Odd","ref":"z"}]
        """
        let values = try! JSONDecoder().decode([ProjectDashboardSnapshot.OpaqueValue].self, from: Data(json.utf8))
        let needs = OverviewNeeds.rows(values)
        XCTAssertEqual(needs.map(\.destination), [.approvals, .agents, .receiptRun("run-7"), nil])
        XCTAssertEqual(needs[0].actionLabel, "Review")
        XCTAssertNil(needs[3].actionLabel)              // an unknown kind gets no invented action
        XCTAssertEqual(needs[1].detail, "plan awaiting your approval")
    }

    func testBlockedInboxRunWithReportActionStillOpensItsReport() {
        let runID = "1795062437-7422a159d6f0"
        let wire = NextItemWire(id: "blocked:fixture", source: "inbox", kind: "blocked",
            project: "fixture", reason: "Blocked run", ref: runID, action: "queue --receipts")
        XCTAssertEqual(OverviewNeed(live: NeedsYouBuilder.item(from: wire)).destination, .receiptRun(runID))
    }

    func testBlockedRunCapNoticeHasNoReportAction() {
        let item = NeedsYouItem(id: "run-caps", kind: .blocked, project: "fixture",
                                reason: "Run cost caps cannot be verified", ref: "run-caps", inboxAction: "queue --repair-caps")
        let overview = OverviewNeed(live: item)
        XCTAssertNil(overview.destination)
        XCTAssertNil(overview.actionLabel)
    }

    // MARK: missions

    func testMissionWithNoTasksHasNoBar() {
        XCTAssertNil(OverviewMissionRow(id: "a", title: "t", status: "now", done: 0, total: 0).fraction)
        XCTAssertEqual(OverviewMissionRow(id: "a", title: "t", status: "now", done: 8, total: 11).fraction!, 8.0 / 11.0, accuracy: 1e-9)
        XCTAssertEqual(OverviewMissionRow(id: "a", title: "t", status: "now", done: 0, total: 4).fraction, 0)
    }

    func testCompactUSD() {
        XCTAssertEqual(OverviewTiles.compactUSD(4582.37), "$4.6K")
        XCTAssertEqual(OverviewTiles.compactUSD(16.508), "$16.51")
    }

    // MARK: tokens

    func testTokensNeverUseTheLegacyClaudeOnlyTotalAndPendingIsNotZero() {
        let legacy = OverviewTokensParse.parse(Data(#"{"total":{"usage":{"input_tokens":1,"cache_read_tokens":14126998140}}}"#.utf8))
        XCTAssertNil(legacy.value)                       // no all_agents key: Unknown, not the Claude-only total
        XCTAssertEqual(OverviewTiles.tokens30d(legacy).value, "Unknown")
        XCTAssertTrue(OverviewTiles.tokens30d(legacy).unknown)
        XCTAssertEqual(OverviewTiles.tokens30d(legacy).destination, .usage)
        XCTAssertNil(OverviewTokensParse.parse(Data("not json".utf8)).value)
        // A cache-only read that has parsed nothing yet is pending, never 0 / None.
        let cold = OverviewTokensParse.parse(Data(#"{"all_agents":{"total":{"tokens":0},"by_agent":[],"coverage":[],"cache":{"files_pending":40}}}"#.utf8))
        XCTAssertNil(cold.value)
        XCTAssertTrue(cold.reason!.contains("40"))
    }

    func testAllAgentsReportParsesIntoTheTile() {
        let json = """
        {"all_agents":{"total":{"tokens":71920000000,"cache_read_share":0.977},"est_cost_usd":4582.0,
         "by_agent":[{"provider":"claude","profile":"default","stream":"main","tokens":20000000000},
                     {"provider":"claude","profile":"default","stream":"subagent","tokens":15400000000},
                     {"provider":"codex","profile":"a","stream":"main","tokens":36500000000}],
         "coverage":[{"provider":"claude","evidence":"reported"},{"provider":"codex","evidence":"reported"},
                     {"provider":"antigravity","evidence":"not_read"}],
         "cache":{"files_pending":3}}}
        """
        guard case .ok(let t) = OverviewTokensParse.parse(Data(json.utf8)) else { return XCTFail() }
        XCTAssertEqual(t.perAgent.map(\.name), ["Codex", "Claude"])      // streams of one agent are summed
        XCTAssertEqual(t.perAgent.last?.tokens, 35_400_000_000)
        XCTAssertEqual(t.cacheReadShare, "98%")
        XCTAssertEqual(t.notRead, ["Antigravity"])
        XCTAssertTrue(t.isLowerBound)
        let tile = OverviewTiles.tokens30d(.ok(t))
        XCTAssertEqual(tile.value, "71.9B+")                               // pending files: a lower bound, shown as such
        XCTAssertTrue(tile.detail!.contains("Pending: 3 transcripts"))
        XCTAssertFalse(tile.help!.contains("Not read:"))
        let report = UsageTokens.decode(json)!
        XCTAssertTrue(OverviewActivity.make(report, now: now).reason!.contains("Not read: Antigravity"))
    }

    func testTokenTileNamesMeasuredAgentsAndActivityOwnsUnreadDisclosure() {
        let tok = OverviewTokens(total: 82_000_000_000, perAgent: [.init(name: "Claude", tokens: 43_000_000_000), .init(name: "Codex", tokens: 39_000_000_000)],
                                 cacheReadShare: "98%", claudeEstUSD: 4582, notRead: ["Gemini"], pendingFiles: 0)
        let t = OverviewTiles.tokens30d(.ok(tok))
        XCTAssertEqual(t.value, "82B")
        XCTAssertTrue(t.detail!.contains("Claude 43B, Codex 39B"))
        XCTAssertTrue(t.detail!.contains("98% cache reads"))
        XCTAssertTrue(t.detail!.contains("Claude only: about $4.6K at list price, not an invoice"))
        XCTAssertFalse(t.detail!.contains("Not read:"))
        let report = UsageTokens.decode(#"{"all_agents":{"total":{"tokens":82000000000},"daily":[],"coverage":[{"provider":"gemini","evidence":"not_read"}],"cache":{"files_pending":0}}}"#)!
        let activityReason = OverviewActivity.make(report, now: now).reason!
        let displayed = t.detail! + t.help! + activityReason
        XCTAssertEqual(displayed.components(separatedBy: "Not read: Gemini").count - 1, 1)
    }

    func testCacheShareRoundingNeverClaimsNoneOrAll() {
        XCTAssertEqual(OverviewNumbers.percent(part: 0, of: 1000), "0%")
        XCTAssertEqual(OverviewNumbers.percent(part: 1000, of: 1000), "100%")
        XCTAssertEqual(OverviewNumbers.percent(part: 1, of: 100_000), "1%")        // rounds to 0, clamped up
        XCTAssertEqual(OverviewNumbers.percent(part: 99_999, of: 100_000), "99%")  // rounds to 100, clamped down
        XCTAssertEqual(OverviewNumbers.percent(part: 14_126_998_140, of: 14_382_030_660), "98%")
        XCTAssertNil(OverviewNumbers.percent(part: 5, of: 0))
        XCTAssertNil(OverviewNumbers.percent(part: 6, of: 5))
    }

    func testCompactNumberFormatting() {
        XCTAssertEqual([0, 999, 1000, 1234, 66_512, 999_499, 999_500, 14_382_030_660, 82_000_000_000].map(OverviewNumbers.compact),
                       ["0", "999", "1K", "1.2K", "66.5K", "999K", "1M", "14.4B", "82B"])
    }

    // MARK: destinations and layout stability

    func testTileDestinationsUseExistingRoutesAndNoDestinationStillHasALabelSlot() {
        let tiles = ProjectOverviewModel.make(
            ProjectOverviewInputs(project: "P", dashboard: .unavailable("x"), receipts: .ok([]),
                                  missionCounts: .ok(.init(done: 1, now: 0, next: 0, later: 0)), tokens: .unavailable("t"),
                                  commitDates: .ok([]), checks: .ok([])), now: now, calendar: cal).tiles
        func dest(_ id: String) -> OverviewDestination? { tiles.first { $0.id == id }?.destination }
        XCTAssertEqual(dest("missions"), .missions)
        XCTAssertEqual(dest("tokens"), .usage)
        XCTAssertEqual(dest("checks"), .monitor)
        XCTAssertEqual(dest("runs"), .receipts(filter: "P"))
        XCTAssertNil(dest("uncommitted"))        // git facts unavailable: Unknown, no route claimed
        XCTAssertNil(dest("sync"))               // no obvious existing route for ahead/behind
    }

    func testHealthChipsOnlyShowWhatTheTilesDoNot() {
        let chips = ProjectOverviewModel.chips(snap: nil)
        XCTAssertEqual(chips.map(\.id), ["monitor", "workbenches"])
    }

    // MARK: find

    func testFindKeepsMatchingRowsOnly() {
        let inputs = ProjectOverviewSnapshotData.samples(now: now).first { $0.name == "busy" }!.inputs
        let m = ProjectOverviewModel.make(inputs, now: now, calendar: cal)
        XCTAssertEqual(m.filtered(by: "").missions, m.missions)
        guard case .ok(let l) = m.filtered(by: "windows").missions else { return XCTFail() }
        XCTAssertEqual(l.rows.count, 1)
        guard case .ok(let n) = m.filtered(by: "zzz-no-match").needsYou else { return XCTFail() }
        XCTAssertTrue(n.isEmpty)
    }

    // MARK: failed sources keep their place

    func testFailedSourcesCollapseWithReasonsInTheSyntheticState() {
        let inputs = ProjectOverviewSnapshotData.samples(now: now).first { $0.name == "failed-sources" }!.inputs
        let m = ProjectOverviewModel.make(inputs, now: now, calendar: cal)
        XCTAssertNotNil(m.agents.reason)
        XCTAssertNotNil(m.runs.reason)
        XCTAssertNotNil(m.commits.reason)
        XCTAssertNotNil(m.changes.reason)
        XCTAssertEqual(m.tiles.first { $0.id == "checks" }?.value, "Unknown")
    }

    func testNewReceiptTitleIsUsedAndOldOnesKeepTheEarlierWording() {
        XCTAssertEqual(OverviewText.runTitle(receipt(title: "Ship the Overview")), "Ship the Overview")
        let boiler = try! JSONDecoder().decode(OverviewReceipt.self, from: Data("""
        {"project":"P","task":"ENVIRONMENT (read first): you are an unattended agent","reason":"verified",
         "run_id":"r","finished_at":"2026-11-04T10:00:00Z","kind":"autopilot","diff_stat":"2 files changed, 5 insertions(+)"}
        """.utf8))
        XCTAssertNil(boiler.title)
        XCTAssertEqual(OverviewText.runTitle(boiler), "Autopilot run: 2 files changed, 5 insertions(+)")
        XCTAssertEqual(OverviewText.runTitle(receipt("verified")), "do a thing")   // no title: first line, unchanged
    }

    func testAgentTotalCountsFoldedAndHiddenRows() {
        let rows = tracker((0..<9).map { ["id": "l\($0)"] } + (0..<3).map { ["id": "t\($0)", "recorded_task": "task \($0)"] })
        let list = OverviewAgents.rows(rows, receipts: nil, cap: 2, now: now)
        XCTAssertEqual(list.totalCount, 12)
    }

    func testDestinationCommandsMatchTheExistingRoutes() {
        XCTAssertEqual(OverviewDestination.usage.windowCommand, WorkPane.usage.command)
        XCTAssertEqual(OverviewDestination.agents.windowCommand, WorkPane.agents.command)
        XCTAssertEqual(OverviewDestination.receipts(filter: "P").windowCommand, WorkPane.receipts.command)
        XCTAssertEqual(OverviewDestination.receiptRun("r").windowCommand, WorkPane.receipts.command)
        XCTAssertEqual(OverviewDestination.approvals.windowCommand, "approvals")
        XCTAssertEqual(OverviewDestination.monitor.windowCommand, "monitor:projects")
        for d in [OverviewDestination.diff, .chat, .missions, .news] { XCTAssertNil(d.windowCommand) }
    }
    func testChangesPreservesOneReceiptFailureWithoutRepeatingItsSummary() {
        for (reason, expected) in [
            ("run receipts could not be read", "run receipts could not be read"),
            ("Receipt storage is unavailable: permission denied", "Receipt storage is unavailable: permission denied"),
            ("   ", "Run receipts could not be read.")
        ] {
            let inputs = ProjectOverviewInputs(project: "P", dashboard: .unavailable("not read"),
                receipts: .unavailable(reason), missionCounts: .unavailable("not read"),
                tokens: .unavailable("not read"), commitDates: .ok([]), checks: .ok([]))
            let value = ProjectOverviewModel.make(inputs, now: now, calendar: cal)
            XCTAssertEqual(value.changes.reason, expected)
            XCTAssertNil(value.changes.value, "A read failure must never become a healthy-empty change list")
        }
    }

    func testCommitChartReservesTopSpaceForItsPeakLabel() {
        // At the shipped 96-point plot height, 20% reserves more than the
        // 11-point value label plus its two-point annotation spacing.
        for peak in [1, 2, 3, 4, 5, 10, 20, 50, 99, 100] {
            let top = OverviewCommitsCard.plotMaximum(peak)
            XCTAssertGreaterThan(top, peak, "The peak annotation must not sit at the plot boundary")
            XCTAssertGreaterThanOrEqual(Double(top - peak) / Double(top), 0.20 - 0.000001,
                "The real chart domain needs annotation clearance for peak \(peak)")
        }
        XCTAssertEqual(OverviewCommitsCard.plotMaximum(0), 1,
            "The healthy empty-chart bound remains finite and nonzero")
    }

}
