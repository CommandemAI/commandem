import XCTest
@testable import CommandemMenuBar

@MainActor
final class PlanDemoPresentationTests: XCTestCase {
    func testOrdinaryPlanRetainsAllSourceWarnings() {
        let errors = ["resources": "Not available in demo", "usage": "actual account read failed",
                      "inbox": "PR reviews omitted from Plan; use commandem inbox to request PR reviews."]
        XCTAssertEqual(PlanDemoPresentation.sourceErrors(errors, demo: false), errors)
    }

    func testDemoNamesExpectedOmissionsButRetainsRealFailures() {
        let errors = ["resources": "Not available in demo", "usage": "Not available in demo",
                      "inbox": "PR reviews omitted from Plan; use commandem inbox to request PR reviews.",
                      "roadmaps": "corrupt seed manifest"]
        XCTAssertEqual(PlanDemoPresentation.sourceErrors(errors, demo: true), ["roadmaps": "corrupt seed manifest"])
        XCTAssertTrue(PlanDemoPresentation.notice.contains("not available"))
        XCTAssertTrue(PlanDemoPresentation.notice.contains("not a passed check"))
        XCTAssertEqual(PlanDemoPresentation.sourceErrors(["usage": "unexpected usage failure"], demo: true),
                       ["usage": "unexpected usage failure"])
    }

    func testStepVisibilityParticipatesInTableLineEquality() {
        let card = CommandemRoadmapBoard.Mission(project: "p", workingDir: "", missionID: "m-00000001",
            index: 1, title: "t", status: "now", note: nil, issue: nil, tasksDone: nil,
            tasksTotal: nil, due: nil, pinned: nil)
        let ordinary = PlanTableLine(card: card, selected: false, operationSelected: false,
            commentCount: nil, actions: PlanRowActions())
        var demo = ordinary
        demo.showSteps = false
        XCTAssertNotEqual(ordinary, demo)
        XCTAssertTrue(ordinary.showSteps)
        XCTAssertFalse(demo.showSteps)
    }
}
