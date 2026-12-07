import XCTest
@testable import CommandemMenuBar

/// The tile and the morning brief read one Go count (Mission 67 failed-count fix).
final class BridgeFailedCountTests: XCTestCase {
    private let json = """
    {"morning_brief":{"day":"2026-12-06","headline":"1 failed","quiet":false,
     "landed":[],"landed_count":1,"failed":[{"project":"Pathem","text":"broke"}],"failed_count":1,
     "failed_window_hours":24,"failed_by_project":{"Pathem":1},
     "owner_steps":{"count":0,"items":[]},"nightly":{"state":"passing"},"usage":[],"dismissed":false}}
    """

    func testTileCountEqualsTheBriefCount() throws {
        let brief = try XCTUnwrap(MorningBrief.decode(ok: true, output: json))
        // Receipts saw nothing (the demo-frame state: tile 0, brief 1).
        let receiptsOnly = BridgeFinished(count: 0, failed: 0, withBranch: 0, since: "2 days ago", project: nil,
                                          failedLastDay: 0, failedLastDayByProject: [:])
        let applied = try XCTUnwrap(BridgeLive.applyFailedCount(from: brief, to: receiptsOnly))
        XCTAssertEqual(applied.failedLastDay, brief.failedCount)
        XCTAssertEqual(applied.failedLastDay, 1)
        XCTAssertEqual(applied.failedLastDayByProject, ["Pathem": 1])
    }

    /// Behavioral red (main's own API): the tile path main ships is
    /// `BridgeLive.finished(from: receipts)`. Seeded state: one failed run and
    /// one killed run in the ledger, NO receipts for either. The brief says 2.
    func testMainTilePathAgreesWithBriefOnSeededLedgerWithNoReceipts() throws {
        let seeded = json.replacingOccurrences(of: "\"failed_count\":1", with: "\"failed_count\":2")
        let brief = try XCTUnwrap(MorningBrief.decode(ok: true, output: seeded))
        let tile = BridgeLive.liveFinished(receipts: [], brief: brief, now: Date())
        XCTAssertEqual(tile?.failedLastDay, brief.failedCount, "tile and brief must show the same failed count")
    }

    func testBriefCountAppliesEvenWithNoReceipts() throws {
        let brief = try XCTUnwrap(MorningBrief.decode(ok: true, output: json))
        XCTAssertEqual(BridgeLive.applyFailedCount(from: brief, to: nil)?.failedLastDay, 1)
    }

    func testUnreadBriefKeepsTheExistingCount() {
        let f = BridgeFinished(count: 2, failed: 1, withBranch: 0, since: nil, project: nil, failedLastDay: 3)
        XCTAssertEqual(BridgeLive.applyFailedCount(from: nil, to: f)?.failedLastDay, 3)
    }
}

/// The list under the tile comes from the same Go source as its count.
final class BridgeFailedListTests: XCTestCase {
    private func brief(runs: Int) throws -> MorningBrief {
        let items = (0..<runs).map { "{\"project\":\"P\",\"run_id\":\"run-\($0)\",\"label\":\"task \($0)\",\"ended_at\":\"2026-12-06T10:00:00Z\",\"kind\":\"\($0 == 1 ? "killed" : "failed")\"}" }
        let json = "{\"morning_brief\":{\"day\":\"d\",\"headline\":\"h\",\"quiet\":false,\"landed\":[],\"landed_count\":0,\"failed\":[],\"failed_count\":\(runs),\"failed_window_hours\":24,\"failed_by_project\":{\"P\":\(runs)},\"failed_runs\":[\(items.joined(separator: ","))],\"owner_steps\":{\"count\":0,\"items\":[]},\"nightly\":{\"state\":\"passing\"},\"usage\":[],\"dismissed\":false}}"
        return try XCTUnwrap(MorningBrief.decode(ok: true, output: json))
    }

    func testDebriefFailedListIsTheGoListAndAgreesWithTheCount() throws {
        let b = try brief(runs: 3)
        var input = BridgeInput()
        input.finished = BridgeLive.liveFinished(receipts: [], brief: b, now: Date())   // receipts saw nothing
        input.failedRuns = BridgeLive.failedRunRows(from: b)
        input.failedRecent = []                                                          // the old source: empty
        let d = try XCTUnwrap(BridgeDashboard.debrief(input: input, scope: .all, failedOnly: true,
                                                      failedCount: input.finished?.failedLastDay))
        XCTAssertEqual(d.runs.count, 3)
        XCTAssertEqual(d.total, 3)
        XCTAssertEqual(d.runs.map(\.id), ["run-0", "run-1", "run-2"])
        XCTAssertEqual(d.runs[1].outcome, "Stopped")
    }

    func testUnreadBriefKeepsTheReceiptList() {
        var input = BridgeInput()
        input.failedRecent = []
        let d = BridgeDashboard.debrief(input: input, scope: .all, failedOnly: true, failedCount: nil)
        XCTAssertEqual(d?.runs.count, 0)
    }
}

/// Each failed-run row offers Open (its Debrief) and, with a branch, Diff.
final class BridgeFailedRowActionTests: XCTestCase {
    private func rows() throws -> [BridgeFinishedRun] {
        let json = "{\"morning_brief\":{\"day\":\"d\",\"headline\":\"h\",\"quiet\":false,\"landed\":[],\"landed_count\":0,\"failed\":[],\"failed_count\":2,\"failed_window_hours\":24,\"failed_by_project\":{\"P\":2},\"failed_runs\":[{\"project\":\"P\",\"run_id\":\"run-a\",\"label\":\"with branch\",\"ended_at\":\"2026-12-06T10:00:00Z\",\"kind\":\"failed\",\"branch\":\"agent/x\"},{\"project\":\"P\",\"run_id\":\"run-b\",\"label\":\"no branch\",\"ended_at\":\"2026-12-06T09:00:00Z\",\"kind\":\"killed\"}],\"owner_steps\":{\"count\":0,\"items\":[]},\"nightly\":{\"state\":\"passing\"},\"usage\":[],\"dismissed\":false}}"
        let brief = try XCTUnwrap(MorningBrief.decode(ok: true, output: json))
        return try XCTUnwrap(BridgeLive.failedRunRows(from: brief))
    }

    func testOpenCarriesTheRunIDAndDiffOnlyWithABranch() throws {
        let r = try rows()
        XCTAssertEqual(r[0].actions.map(\.verb), [.debrief, .diff])
        XCTAssertEqual(r[0].actions.map(\.targetID), ["run-a", "run-a"])
        XCTAssertEqual(r[1].actions.map(\.verb), [.debrief])
        XCTAssertEqual(r[1].actions.first?.targetID, "run-b")
    }

    func testActionsAreLinksTheBridgeHandlerRoutes() throws {
        let a = try XCTUnwrap(try rows()[0].actions.first)
        let url = try XCTUnwrap(BridgeDoc.url(for: a))
        let parsed = try XCTUnwrap(BridgeDoc.action(from: url))
        XCTAssertEqual(parsed.verb, .debrief)
        XCTAssertEqual(parsed.id, "run-a")
        XCTAssertEqual(BridgeActionMap.effect(verb: .debrief, id: "run-a", context: BridgeActionContext()), .debrief("run-a"))
    }

    func testReceiptRowsWithoutARunIDOfferNoActions() {
        let r = BridgeFinishedRun(id: "t+P+x", project: "P", task: "x", outcome: "Failed", failed: true, finishedAt: "", who: "")
        XCTAssertTrue(r.actions.isEmpty)
    }
}
