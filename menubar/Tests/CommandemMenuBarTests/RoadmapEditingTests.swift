import XCTest
@testable import CommandemMenuBar

@MainActor
final class RoadmapEditingTests: XCTestCase {
    func testMissionDecodesIssueSyncAndDueMetadata() throws {
        let data = Data(#"{"id":"m-12abcdef","title":"Ship","status":"now","due":"2026-09-30","issue":12,"sync_hash":"abc","synced_at":"2026-09-14T12:00:00Z"}"#.utf8)
        let mission = try JSONDecoder().decode(RoadmapMission.self, from: data)
        XCTAssertEqual(mission.stableID, "m-12abcdef")
        XCTAssertEqual(mission.due, "2026-09-30")
        XCTAssertEqual(mission.issue, 12)
        XCTAssertEqual(mission.sync_hash, "abc")
        XCTAssertEqual(mission.synced_at, "2026-09-14T12:00:00Z")
    }

    func testTaskStateLabelsCoverEveryCLIState() {
        XCTAssertEqual(RoadmapView.taskStateLabel("pending"), "To do")
        XCTAssertEqual(RoadmapView.taskStateLabel("done"), "Done")
        XCTAssertEqual(RoadmapView.taskStateLabel("ask"), "Ask me")
        XCTAssertEqual(RoadmapView.taskStateLabel("skip"), "Skip")
    }

    func testSyncSummaryDoesNotClaimUnsyncedMissionsAreCurrent() {
        let never = RoadmapMission(title: "Never", status: "now", issue: 1)
        let synced = RoadmapMission(title: "Synced", status: "next", issue: 2,
                                  synced_at: "2026-09-14T12:00:00Z")
        XCTAssertEqual(RoadmapView.syncSummary([never]), "Linked missions have not synced yet")
        XCTAssertEqual(RoadmapView.syncSummary([never, synced]),
                       "Last successful sync 2026-09-14 · 1 never synced")
        XCTAssertEqual(RoadmapView.missionSyncLabel(never), "#1 · never synced")
        XCTAssertEqual(RoadmapView.missionSyncLabel(synced), "#2 · synced 2026-09-14")
    }

    func testDueValidationRejectsMalformedAndImpossibleDates() {
        XCTAssertTrue(RoadmapView.validDue(""))
        XCTAssertTrue(RoadmapView.validDue("2026-09-30"))
        XCTAssertFalse(RoadmapView.validDue("September 30"))
        XCTAssertFalse(RoadmapView.validDue("2026-02-30"))
    }
}
