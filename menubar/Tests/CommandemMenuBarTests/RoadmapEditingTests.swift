import XCTest
@testable import CommandemMenuBar

@MainActor
final class RoadmapEditingTests: XCTestCase {
    func testPhaseDecodesIssueSyncAndDueMetadata() throws {
        let data = Data(#"{"title":"Ship","status":"now","due":"2026-09-30","issue":12,"sync_hash":"abc","synced_at":"2026-09-14T12:00:00Z"}"#.utf8)
        let phase = try JSONDecoder().decode(RoadmapPhase.self, from: data)
        XCTAssertEqual(phase.due, "2026-09-30")
        XCTAssertEqual(phase.issue, 12)
        XCTAssertEqual(phase.sync_hash, "abc")
        XCTAssertEqual(phase.synced_at, "2026-09-14T12:00:00Z")
    }

    func testTaskStateLabelsCoverEveryCLIState() {
        XCTAssertEqual(RoadmapView.taskStateLabel("pending"), "To do")
        XCTAssertEqual(RoadmapView.taskStateLabel("done"), "Done")
        XCTAssertEqual(RoadmapView.taskStateLabel("ask"), "Ask me")
        XCTAssertEqual(RoadmapView.taskStateLabel("skip"), "Skip")
    }

    func testSyncSummaryDoesNotClaimUnsyncedPhasesAreCurrent() {
        let never = RoadmapPhase(title: "Never", status: "now", issue: 1)
        let synced = RoadmapPhase(title: "Synced", status: "next", issue: 2,
                                  synced_at: "2026-09-14T12:00:00Z")
        XCTAssertEqual(RoadmapView.syncSummary([never]), "Linked missions have not synced yet")
        XCTAssertEqual(RoadmapView.syncSummary([never, synced]),
                       "Last successful sync 2026-09-14 · 1 never synced")
        XCTAssertEqual(RoadmapView.phaseSyncLabel(never), "#1 · never synced")
        XCTAssertEqual(RoadmapView.phaseSyncLabel(synced), "#2 · synced 2026-09-14")
    }

    func testDueValidationRejectsMalformedAndImpossibleDates() {
        XCTAssertTrue(RoadmapView.validDue(""))
        XCTAssertTrue(RoadmapView.validDue("2026-09-30"))
        XCTAssertFalse(RoadmapView.validDue("September 30"))
        XCTAssertFalse(RoadmapView.validDue("2026-02-30"))
    }
}
