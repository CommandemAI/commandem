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
