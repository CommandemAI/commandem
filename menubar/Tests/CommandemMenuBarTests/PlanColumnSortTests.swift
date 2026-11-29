import XCTest
@testable import CommandemMenuBar

/// The column/table sort must not run a locale compare per card pair (Mission m-aa38f554): on the
/// 1,522-Mission fixture that was ~10k ICU compares per column inside the Plan mount.
final class PlanColumnSortTests: XCTestCase {
    private typealias Board = CommandemRoadmapBoard

    private func legacy(_ cards: [Board.Mission]) -> [Board.Mission] {
        cards.sorted { lhs, rhs in
            let o = lhs.project.localizedCaseInsensitiveCompare(rhs.project)
            if o == .orderedSame { return lhs.index > rhs.index }
            return o == .orderedAscending
        }
    }

    func testSortCostScalesWithProjectsNotCards() {
        let cards = PlanLoadFixture.missions().filter { $0.status == "done" }
        XCTAssertGreaterThan(cards.count, 900, "the control fixture must be large")
        var compares = 0
        let sorted = Board.sortedByProjectThenNewest(cards) { a, b in
            compares += 1
            return a.localizedCaseInsensitiveCompare(b)
        }
        XCTAssertEqual(sorted.map(\.missionID), legacy(cards).map(\.missionID), "order must not change")
        // 40 distinct projects: a few hundred compares, against ~10k for a per-pair compare.
        XCTAssertLessThan(compares, 600, "locale compares ran \(compares) times for \(cards.count) cards")
    }

    func testEqualComparingProjectsKeepOneRankAndOrderMatchesLegacy() {
        // "Alpha" and "alpha" compare equal case-insensitively, so they interleave by index.
        func m(_ project: String, _ index: Int, _ id: String) -> Board.Mission {
            Board.Mission(project: project, workingDir: "", missionID: id, index: index, title: "t", status: "done",
                          note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil, priority: nil, estimate: nil)
        }
        let cards = [m("beta", 1, "b1"), m("Alpha", 2, "a2"), m("alpha", 5, "a5"), m("Alpha", 1, "a1"), m("beta", 9, "b9")]
        XCTAssertEqual(Board.sortedByProjectThenNewest(cards).map(\.missionID), ["a5", "a2", "a1", "b9", "b1"])
        XCTAssertEqual(legacy(cards).map(\.missionID), ["a5", "a2", "a1", "b9", "b1"])
    }
}
