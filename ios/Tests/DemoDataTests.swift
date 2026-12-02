import XCTest
@testable import Commandem

// DemoDataTests keeps the App Review demo coherent: the fixtures must light up
// every screen. A fixture drift (e.g. a run phase outside FleetView's in-flight
// set) would silently blank the demo -- precisely when a reviewer is looking.
final class DemoDataTests: XCTestCase {
    func testRoadmapAndFreshProjectDemoFixturesAreUseful() {
        XCTAssertFalse(DemoData.roadmap.projects.isEmpty)
        XCTAssertTrue(DemoData.roadmap.missions.contains { $0.status == "now" })
        XCTAssertFalse(DemoData.projectDetail(name: "commandem").checks.isEmpty)
    }

    /// The demo must not contradict itself: a summary never claims green while a
    /// demo check fails, and the branch is "main".
    func testDemoSummaryNeverClaimsGreenWhileACheckFails() {
        let all = DemoData.status.attention + DemoData.status.active + DemoData.status.idle
        for project in all {
            let failing = DemoData.projectDetail(name: project.name).checks.filter { !$0.ok }
            if project.summary.lowercased().contains("checks green") {
                XCTAssertTrue(failing.isEmpty, "\(project.name) says checks green but \(failing.map(\.name)) fail")
            }
            if project.gitBranch == "master" { XCTFail("\(project.name) uses branch master; demo uses main") }
        }
    }

    // Mirrors FleetView's in-flight filter. If FleetView's set changes, update
    // both -- this test exists so the demo can't drift out from under it.
    private let inFlightPhases: Set<String> = ["queued", "planning", "executing"]

    func testStatusFixtureLightsUpEveryBucket() {
        let s = DemoData.status
        XCTAssertFalse(s.attention.isEmpty, "demo must show the attention bucket")
        XCTAssertFalse(s.active.isEmpty)
        XCTAssertFalse(s.idle.isEmpty)
        XCTAssertTrue(s.attention.allSatisfy { !($0.suggest ?? "").isEmpty },
                      "attention rows carry the suggested action (the product's thesis)")
    }

    func testQueueFixtureShowsInFlightAndReceipts() {
        let q = DemoData.queue
        let runs = q.runs ?? []
        XCTAssertFalse(runs.isEmpty)
        XCTAssertTrue(runs.contains { inFlightPhases.contains($0.phase) },
                      "at least one demo run must render in the In flight section")
        XCTAssertTrue(runs.contains { !($0.live ?? "").isEmpty },
                      "the live-activity line is a headline feature; the demo shows it")
        let receipts = q.receipts ?? []
        XCTAssertFalse(receipts.isEmpty)
        XCTAssertTrue(receipts.allSatisfy { !($0.project ?? "").isEmpty && !($0.reason ?? "").isEmpty })
    }

    func testConductPlanEmbedsTheGoal() {
        let plan = DemoData.conductPlan(goal: "tighten error handling")
        XCTAssertFalse(plan.isEmpty)
        XCTAssertTrue(plan.allSatisfy { $0.task.contains("tighten error handling") },
                      "the canned plan must visibly respond to the typed goal")
        XCTAssertEqual(Set(plan.map(\.project)).count, plan.count, "no duplicate projects")
    }

    func testChatTurnDemonstratesApprovalAndCompletes() {
        let events = DemoData.chatTurn(message: "inspect the repository")
        let confirms = events.filter { $0.event == "confirm" }
        XCTAssertEqual(confirms.count, 1, "the App Review demo must show the approval sheet")
        XCTAssertFalse(confirms[0].tool?.isEmpty ?? true)
        XCTAssertFalse(confirms[0].toolInput?.isEmpty ?? true)
        XCTAssertFalse(confirms[0].confirmId?.isEmpty ?? true)
        XCTAssertEqual(events.last?.event, "result", "the demo turn must still complete after approval")
    }

    func testChatHistoryDemonstratesMultipleAgents() {
        XCTAssertEqual(Set(DemoData.sessions.compactMap(\.provider)),
                       Set(["claude", "codex", "gemini"]))
    }
}
