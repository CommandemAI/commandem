import XCTest
@testable import CommandemMenuBar

/// 2026-12-07: the first window named no next step. An empty registry now
/// says "Add a project, then connect an agent." with an Add button; a failed
/// registry read or a populated registry keeps the ordinary placeholder.
final class FirstRunWindowTests: XCTestCase {
    func testEmptyRegistryWithoutAReadErrorIsFirstRun() {
        XCTAssertTrue(NoProjectPlaceholder.isFirstRun(projectCount: 0, feedIssue: false))
    }

    func testAFailedRegistryReadIsNotFirstRun() {
        XCTAssertFalse(NoProjectPlaceholder.isFirstRun(projectCount: 0, feedIssue: true))
    }

    func testAPopulatedRegistryIsNotFirstRun() {
        XCTAssertFalse(NoProjectPlaceholder.isFirstRun(projectCount: 3, feedIssue: false))
    }

    func testFirstRunCopyNamesNoAgentAndTheCardRepeatsTheNextStep() throws {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<3 { url.deleteLastPathComponent() }
        let card = try String(contentsOf: url.appendingPathComponent("Sources/CommandemMenuBar/FirstRunAgentSetupCard.swift"))
        XCTAssertEqual(card.components(separatedBy: "Add a project, then connect an agent.").count - 1, 2,
                       "the setup card and the empty window say the same next step")
    }
}
