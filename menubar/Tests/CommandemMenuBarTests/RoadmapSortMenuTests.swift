import XCTest
@testable import CommandemMenuBar

/// docs/design-roadmap-pin-sort.md: the Sort menu's comparator is pure and
/// decoupled from either Codable model it serves (RoadmapMission for the
/// Roadmap pane, CommandemRoadmapBoard.Mission for the Plan board) -- these
/// cases drive it directly via RoadmapSortMenu.SortKey, so they hold
/// regardless of which surface's decode changes around them.
final class RoadmapSortMenuTests: XCTestCase {
    private func key(pinned: Bool = false, priority: Int? = nil, due: String? = nil,
                      step: Int? = nil, updated: String? = nil) -> RoadmapSortMenu.SortKey {
        RoadmapSortMenu.SortKey(pinned: pinned, priority: priority, due: due,
                                 stepIndex: step, updatedAt: updated)
    }

    // MARK: workflow / manual -- pure tiebreak, no reordering by key

    func testWorkflowModeReproducesIncomingOrderExactly() {
        let keys: [Int: RoadmapSortMenu.SortKey] = [0: key(priority: 9), 1: key(priority: 1), 2: key(priority: 5)]
        let order = RoadmapSortMenu.orderedIndices([0, 1, 2], keys: { keys[$0]! }, mode: .workflow)
        XCTAssertEqual(order, [0, 1, 2], ".workflow must not reorder by any key")
    }

    func testManualModeReproducesIncomingOrderExactly() {
        let keys: [Int: RoadmapSortMenu.SortKey] = [0: key(due: "2026-01-01"), 1: key(due: "2020-01-01")]
        let order = RoadmapSortMenu.orderedIndices([0, 1], keys: { keys[$0]! }, mode: .manual)
        XCTAssertEqual(order, [0, 1], ".manual must not reorder by any key")
    }

    // MARK: pinned-first, across EVERY mode including workflow/manual

    func testPinnedFloatsToTopRegardlessOfMode() {
        for mode in RoadmapSortMode.allCases {
            let keys: [Int: RoadmapSortMenu.SortKey] = [
                0: key(pinned: false, priority: 1),
                1: key(pinned: true, priority: 9),
            ]
            let order = RoadmapSortMenu.orderedIndices([0, 1], keys: { keys[$0]! }, mode: mode)
            XCTAssertEqual(order, [1, 0], "pinned (1) must lead unpinned (0) under \(mode)")
        }
    }

    func testMultiplePinnedItemsStayGroupedAtTop() {
        let keys: [Int: RoadmapSortMenu.SortKey] = [
            0: key(pinned: false), 1: key(pinned: true), 2: key(pinned: false), 3: key(pinned: true),
        ]
        let order = RoadmapSortMenu.orderedIndices([0, 1, 2, 3], keys: { keys[$0]! }, mode: .workflow)
        XCTAssertEqual(order, [1, 3, 0, 2], "both pinned items lead, each group keeping incoming order")
    }

    // MARK: priority

    func testPrioritySortsLowestFirstMissingLast() {
        let keys: [Int: RoadmapSortMenu.SortKey] = [
            0: key(priority: 5), 1: key(priority: nil), 2: key(priority: 1),
        ]
        let order = RoadmapSortMenu.orderedIndices([0, 1, 2], keys: { keys[$0]! }, mode: .priority)
        XCTAssertEqual(order, [2, 0, 1], "lowest priority first, missing priority sorts last")
    }

    func testPriorityTieBreaksOnIncomingOrder() {
        let keys: [Int: RoadmapSortMenu.SortKey] = [0: key(priority: 3), 1: key(priority: 3)]
        let order = RoadmapSortMenu.orderedIndices([1, 0], keys: { keys[$0]! }, mode: .priority)
        XCTAssertEqual(order, [1, 0], "a tie keeps the items' relative incoming order, not re-sorted by index")
    }

    // MARK: due

    func testDueSortsEarliestFirstMissingLast() {
        let keys: [Int: RoadmapSortMenu.SortKey] = [
            0: key(due: "2026-12-01"), 1: key(due: nil), 2: key(due: "2026-01-15"),
        ]
        let order = RoadmapSortMenu.orderedIndices([0, 1, 2], keys: { keys[$0]! }, mode: .due)
        XCTAssertEqual(order, [2, 0, 1], "earliest due date first (lexicographic == chronological for YYYY-MM-DD), missing last")
    }

    // MARK: step

    func testStepSortsLowestIndexFirstMissingLast() {
        let keys: [Int: RoadmapSortMenu.SortKey] = [
            0: key(step: 3), 1: key(step: nil), 2: key(step: 0),
        ]
        let order = RoadmapSortMenu.orderedIndices([0, 1, 2], keys: { keys[$0]! }, mode: .step)
        XCTAssertEqual(order, [2, 0, 1], "shape(0) before land(3), missing (no evidence) sorts last")
    }

    // MARK: updated

    func testUpdatedSortsMostRecentFirstMissingLast() {
        let keys: [Int: RoadmapSortMenu.SortKey] = [
            0: key(updated: "2026-01-01T00:00:00Z"), 1: key(updated: nil),
            2: key(updated: "2026-06-01T00:00:00Z"),
        ]
        let order = RoadmapSortMenu.orderedIndices([0, 1, 2], keys: { keys[$0]! }, mode: .updated)
        XCTAssertEqual(order, [2, 0, 1], "most-recently-updated first, never-commented sorts last")
    }

    // MARK: the array-of-elements convenience

    func testSortedConvenienceMatchesOrderedIndices() {
        struct Item { let id: Int; let priority: Int? }
        let items = [Item(id: 10, priority: 5), Item(id: 20, priority: 1), Item(id: 30, priority: nil)]
        let sorted = RoadmapSortMenu.sorted(items, keys: { key(priority: $0.priority) }, mode: .priority)
        XCTAssertEqual(sorted.map(\.id), [20, 10, 30])
    }

    // MARK: RoadmapView wiring -- sortedSplit / displayOrder / missionSortKey

    private func mission(_ t: String, _ s: String, pinned: Bool? = nil, priority: Int? = nil,
                          due: String? = nil) -> RoadmapMission {
        var m = RoadmapMission(title: t, status: s, note: nil, campaign: nil, tasks: nil)
        m.pinned = pinned
        m.priority = priority
        m.due = due
        return m
    }

    func testSortedSplitWorkflowModeMatchesMemoSplit() {
        let missions = [mission("a", "done"), mission("b", "now"), mission("c", "later")]
        let base = RoadmapView.workflowSplit(missions)
        let sorted = RoadmapView.sortedSplit(missions, mode: .workflow)
        XCTAssertEqual(sorted.interactive, base.interactive)
        XCTAssertEqual(sorted.done, base.done)
    }

    func testSortedSplitFloatsPinnedWithinInteractiveSection() {
        let missions = [mission("later-item", "later"), mission("now-item", "now", pinned: true)]
        let sorted = RoadmapView.sortedSplit(missions, mode: .workflow)
        // Workflow order alone would be [1 (now), 0 (later)] already -- use
        // priority mode to prove PIN, not workflow rank, drives the float:
        let byPriority = [mission("urgent", "now", priority: 1),
                           mission("pinned-low-pri", "now", pinned: true, priority: 9)]
        let order = RoadmapView.sortedSplit(byPriority, mode: .priority)
        XCTAssertEqual(order.interactive.first, 1, "the pinned Mission leads even though its priority ranks worse")
        XCTAssertFalse(sorted.interactive.isEmpty) // sanity: the workflow fixture above still produced rows
    }

    func testDisplayOrderAppliesSortModeAcrossDoneAndOpen() {
        let missions = [mission("done-item", "done", priority: 9),
                         mission("open-item", "now", priority: 1)]
        // displayOrder is a RoadmapView instance property; exercised via the
        // underlying pure pieces it composes (workflow base + orderedIndices),
        // matching how RoadmapSortMenuTests already proves priority ordering.
        let workflow = missions.indices.sorted {
            let order = ["now", "next", "later", "done"]
            let ra = order.firstIndex(of: missions[$0].status) ?? order.count
            let rb = order.firstIndex(of: missions[$1].status) ?? order.count
            return ra != rb ? ra < rb : $0 < $1
        }
        let keys = RoadmapView.missionSortKey(missions)
        let byPriority = RoadmapSortMenu.orderedIndices(workflow, keys: keys, mode: .priority)
        XCTAssertEqual(byPriority, [1, 0], "priority mode ranks the open item (1) before the done item (9)")
    }
}
