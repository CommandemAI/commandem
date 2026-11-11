import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// "Active now" and the Activity sort. The Go side joins runs and receipts to
/// Missions (cmd/commandem/plan_active.go); these cases pin the Swift decode,
/// the comparator's order, and the section's hidden/shown contract.
final class ActiveNowTests: XCTestCase {
    private func key(rank: Int? = nil, last: String? = nil, pinned: Bool = false) -> RoadmapSortMenu.SortKey {
        RoadmapSortMenu.SortKey(pinned: pinned, activityRank: rank, lastRunAt: last)
    }

    func testActivitySortOrdersInFlightThenMostRecentRunThenBaseOrder() {
        // index: 0 idle/old, 1 idle/new, 2 queued, 3 approval, 4 running, 5 failed, 6 never ran
        let keys: [Int: RoadmapSortMenu.SortKey] = [
            0: key(last: "2026-11-01T00:00:00Z"), 1: key(last: "2026-11-09T00:00:00Z"),
            2: key(rank: 2, last: "2026-11-10T01:00:00Z"), 3: key(rank: 0, last: "2026-11-10T02:00:00Z"),
            4: key(rank: 1, last: "2026-11-10T03:00:00Z"), 5: key(rank: 3, last: "2026-11-10T04:00:00Z"),
            6: key(),
        ]
        let order = RoadmapSortMenu.orderedIndices([0, 1, 2, 3, 4, 5, 6], keys: { keys[$0]! }, mode: .activity)
        XCTAssertEqual(order, [3, 4, 2, 5, 1, 0, 6])
    }

    func testActivitySortKeepsPinnedFirstAndBaseOrderOnTies() {
        let keys: [Int: RoadmapSortMenu.SortKey] = [0: key(), 1: key(), 2: key(pinned: true)]
        XCTAssertEqual(RoadmapSortMenu.orderedIndices([0, 1, 2], keys: { keys[$0]! }, mode: .activity), [2, 0, 1])
    }

    func testActivityModeIsLabelledAndPersistsLikeTheOthers() {
        XCTAssertEqual(RoadmapSortMode.activity.label, "Activity")
        XCTAssertEqual(RoadmapSortMode(rawValue: "activity"), .activity)
        XCTAssertTrue(RoadmapSortMode.allCases.contains(.activity))
    }

    func testPlanDecodeCarriesActiveNowAndLastRunAndToleratesAbsence() throws {
        let base = """
        {"missions":[],"campaigns":[],"committed":[],"needs_you":[],"source_ms":{}
        """
        let with = base + """
        ,"active_now":[{"project":"A","mission_id":"m-00000001","index":1,"title":"T","state":"running",
        "agent":"codex","run_id":"r1","since_seconds":61,"action":"watch"}],
        "mission_last_run":{"A@m-00000001":"2026-11-10T12:00:00Z"}}
        """
        let snap = try XCTUnwrap(CommandemRoadmapBoard.decodePlanSnapshot(Data(with.utf8)))
        XCTAssertEqual(snap.activeNow.map(\.runID), ["r1"])
        XCTAssertEqual(snap.activeNow.first?.id, "A@m-00000001")
        XCTAssertEqual(snap.missionLastRun["A@m-00000001"], "2026-11-10T12:00:00Z")
        let old = try XCTUnwrap(CommandemRoadmapBoard.decodePlanSnapshot(Data((base + "}").utf8)))
        XCTAssertTrue(old.activeNow.isEmpty)
    }

    func testCardSortKeyUsesCanonicalMissionRef() {
        let card = CommandemRoadmapBoard.Mission(project: "A", workingDir: "", missionID: "m-00000001", index: 1,
                                                 title: "T", status: "now", note: nil, issue: nil,
                                                 tasksDone: nil, tasksTotal: nil, due: nil)
        let k = RoadmapBoardView.cardSortKey(card, activityRanks: ["A@m-00000001": 0],
                                             lastRun: ["A@m-00000001": "2026-11-10T12:00:00Z"])
        XCTAssertEqual(k.activityRank, 0)
        XCTAssertEqual(k.lastRunAt, "2026-11-10T12:00:00Z")
    }

    func testLabelsAndRanks() {
        XCTAssertEqual(ActiveNow.stateLabel("awaiting_approval"), "Waiting for your approval")
        XCTAssertEqual(ActiveNow.stateLabel("failed_check"), "Stopped on a failed check")
        XCTAssertEqual(ActiveNow.actionLabel("approve"), "Approve")
        XCTAssertEqual(ActiveNow.durationLabel(540), "9m")
        XCTAssertEqual(ActiveNow.durationLabel(7260), "2h 1m")
        XCTAssertNil(ActiveNow.rank("done"))
    }

    @MainActor func testSectionIsHiddenWhenEmptyAndShownWhenActive() throws {
        func height(_ items: [ActiveNowItem]) -> CGFloat {
            let host = NSHostingView(rootView: ActiveNowSection(items: items, onAction: { _ in }).frame(width: 900))
            return host.fittingSize.height
        }
        XCTAssertEqual(height([]), 0, "no in-flight work renders nothing at all")
        let item = ActiveNowItem(project: "A", missionID: nil, index: 1, title: "T", state: "queued",
                                 agent: "claude", runID: "r", sinceSeconds: 5, action: "watch")
        XCTAssertGreaterThan(height([item]), 20)
        let many = (1...10).map {
            ActiveNowItem(project: "A", missionID: nil, index: $0, title: "T\($0)", state: "queued",
                          agent: nil, runID: "r\($0)", sinceSeconds: 5, action: "watch")
        }
        XCTAssertLessThan(height(many), height([item]) * 9, "bounded by maxRows plus the remainder line")
    }
}
