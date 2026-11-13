import AppKit
import XCTest
@testable import CommandemMenuBar

/// Plan slice P3: the list's state words (design-review 13 section 4). One slot,
/// first match wins, a missing value is blank never a dash.
final class PlanStateWordsTests: XCTestCase {
    private func card(_ n: Int, status: String = "now", gate: String? = nil, total: Int? = nil,
                      deps: [String] = [], issues: [String] = [], project: String = "Workspace")
        -> CommandemRoadmapBoard.Mission {
        var m = CommandemRoadmapBoard.Mission(
            project: project, workingDir: "/tmp/" + project,
            missionID: String(format: "m-%08x", n), index: n, title: "Mission \(n)",
            status: status, note: nil, issue: nil, tasksDone: total == nil ? nil : 1, tasksTotal: total, due: nil)
        m.gateReadiness = gate
        m.dependsOn = deps
        m.dependencyIssues = issues
        return m
    }

    private func lines(_ rows: [CommandemRoadmapBoard.Mission]) -> [String] {
        let built = PlanMissionsDoc.build(rows, selectedID: nil, counts: PlanMissionsDoc.counts(rows))
        return built.text.string.split(separator: "\n").map(String.init)
    }

    func testMissingTasksAreBlankNeverADash() {
        let l = lines([card(1, total: nil)])
        XCTAssertFalse(l.joined().contains("\u{2014}"), "a missing value is blank, never a dash")
    }

    func testCheckStatesReadAsStateWordsInTheList() {
        let cases: [(String?, String)] = [
            ("failed", "Check failed"), ("stale", "Check out of date"),
            ("draft", "Check not reviewed"), ("needs_review", "Check not reviewed"),
            ("preflighted", "Ready"), (nil, "No check"), ("missing", "No check"),
        ]
        for (i, (gate, word)) in cases.enumerated() {
            let l = lines([card(i + 1, gate: gate)])
            XCTAssertTrue(l.last?.contains(word) ?? false, "gate \(gate ?? "nil") should read \(word): \(l)")
        }
    }

    func testADoneMissionCarriesNoStateWord() {
        let l = lines([card(1, status: "done", gate: nil)])
        XCTAssertFalse(l.joined().contains("No check"), "a finished Mission is not waiting on a check")
    }
}
