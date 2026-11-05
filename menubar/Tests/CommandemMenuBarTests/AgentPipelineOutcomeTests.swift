import SwiftUI
import XCTest
@testable import CommandemMenuBar

final class AgentPipelineOutcomeTests: XCTestCase {
    private func run(_ phase: String) throws -> CommandemAgentRuns.Run {
        try JSONDecoder().decode(CommandemAgentRuns.Run.self,
            from: Data("{\"run_id\":\"\(phase)\",\"project\":\"Fixture\",\"task\":\"bounded\",\"phase\":\"\(phase)\"}".utf8))
    }
    @MainActor func testFailedAndKilledRunsAreFinishedWithoutASuccessCaption() throws {
        let stages = AgentsView.pipelineStages(for: try ["done", "failed", "killed"].map(run))
        let last = try XCTUnwrap(stages.last)
        XCTAssertEqual(last.count, 3, "all terminal rows remain counted")
        XCTAssertEqual(last.label, "Finished", "mixed terminal outcomes are not all successful")
        XCTAssertEqual(last.color, Color.secondary, "a mixed outcome bucket must not use success green")
    }
    @MainActor func testActiveRunsDoNotMoveIntoTheTerminalTotal() throws {
        let stages = AgentsView.pipelineStages(for: try ["queued", "planning", "executing"].map(run))
        XCTAssertEqual(stages.last?.count, 0)
        XCTAssertEqual(stages.first?.count, 1)
        XCTAssertEqual(stages.first { $0.label == "Executing" }?.count, 1)
    }
}
