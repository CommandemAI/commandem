import XCTest
@testable import CommandemMenuBar

/// Behavioural tests for the Plan pane's row boundary, unsaved-work summary,
/// planning-draft dirtiness and poll policy (no source scans).
@MainActor
final class PlanPaneBehaviourTests: XCTestCase {
    private func card(_ status: String = "now", pinned: Bool? = nil) -> CommandemRoadmapBoard.Mission {
        .init(project: "p", workingDir: "", missionID: "m-00000001", index: 1, title: "t",
              status: status, note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil,
              pinned: pinned)
    }

    private func line(_ c: CommandemRoadmapBoard.Mission, selected: Bool = false,
                      op: Bool = false, comments: Int? = nil,
                      actions: PlanRowActions) -> PlanTableLine {
        PlanTableLine(card: c, selected: selected, operationSelected: op,
                      commentCount: comments, actions: actions)
    }

    func testALineIsEqualWhenItsValueInputsAndActionsObjectAreEqual() {
        let a = PlanRowActions()
        XCTAssertEqual(line(card(), actions: a), line(card(), actions: a))
    }

    func testEachValueInputBreaksEqualitySoTheCheckboxAndRowStillUpdate() {
        let a = PlanRowActions()
        let base = line(card(), actions: a)
        XCTAssertNotEqual(base, line(card(), selected: true, actions: a), "row selection")
        XCTAssertNotEqual(base, line(card(), op: true, actions: a), "Operation checkbox")
        XCTAssertNotEqual(base, line(card(), comments: 2, actions: a), "comment count")
        XCTAssertNotEqual(base, line(card("done"), actions: a), "card content")
        XCTAssertNotEqual(base, line(card(pinned: true), actions: a), "pin")
        XCTAssertNotEqual(base, line(card(), actions: PlanRowActions()), "a different action object")
    }

    func testTheCheckboxActionReachesTheLatestInstalledClosure() {
        let a = PlanRowActions()
        var got: [(String, Bool)] = []
        a.setOperationSelection = { c, on in got.append((c.id, on)) }
        a.setOperationSelection(card(), true)
        a.setOperationSelection = { c, on in got.append(("v2-" + c.id, on)) }  // re-installed
        a.setOperationSelection(card(), false)
        XCTAssertEqual(got.map(\.0), [card().id, "v2-" + card().id])
        XCTAssertEqual(got.map(\.1), [true, false])
    }

    func testUnsavedWorkSummaryIsPlain() {
        XCTAssertNil(PlanUnsavedWork.summary(selectedMissions: 0, unsubmittedPlanning: false))
        XCTAssertEqual(PlanUnsavedWork.summary(selectedMissions: 1, unsubmittedPlanning: false),
                       "1 Mission selected for an Operation preview")
        XCTAssertEqual(PlanUnsavedWork.summary(selectedMissions: 2, unsubmittedPlanning: false),
                       "2 Missions selected for an Operation preview")
        XCTAssertEqual(PlanUnsavedWork.summary(selectedMissions: 0, unsubmittedPlanning: true),
                       "Planning edits not yet submitted (press Return in the field)")
        XCTAssertTrue(PlanUnsavedWork.summary(selectedMissions: 3, unsubmittedPlanning: true)!
            .contains("3 Missions") && PlanUnsavedWork.summary(selectedMissions: 3, unsubmittedPlanning: true)!
            .contains("Planning edits"))
    }

    func testPlanningDraftDirtinessComparesTypedTextToTheCard() {
        var c = card()
        c.plannedStart = "2026-11-01"; c.plannedEnd = nil; c.dependsOn = ["api@m-1", "web@m-2"]
        XCTAssertFalse(PlanPlanningDraft.unsubmitted(card: c, start: "2026-11-01", end: "",
                                                     dependencies: "api@m-1, web@m-2"))
        XCTAssertTrue(PlanPlanningDraft.unsubmitted(card: c, start: "2026-11-02", end: "",
                                                    dependencies: "api@m-1, web@m-2"))
        XCTAssertTrue(PlanPlanningDraft.unsubmitted(card: c, start: "2026-11-01", end: "2026-11-09",
                                                    dependencies: "api@m-1, web@m-2"))
        XCTAssertTrue(PlanPlanningDraft.unsubmitted(card: c, start: "2026-11-01", end: "",
                                                    dependencies: "api@m-1"))
    }

    func testPollBacksOffWhenTheAppIsInactive() {
        XCTAssertEqual(PlanPollPolicy.interval(appActive: true), 15)
        XCTAssertEqual(PlanPollPolicy.interval(appActive: false), 120)
    }
}
