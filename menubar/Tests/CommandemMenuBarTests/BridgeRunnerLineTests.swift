import XCTest
@testable import CommandemMenuBar

/// The Bridge header names the runner only when the state is actually known.
/// No Go status source reports runner liveness (the runner writes no heartbeat),
/// so the live input leaves `runnerUp` nil and the line must be hidden, never
/// the dead sentence "Runner: state not reported".
final class BridgeRunnerLineTests: XCTestCase {
    private func line(_ up: Bool?) -> String? {
        var input = BridgeInput()
        input.runnerUp = up
        let plan: BridgePlan = BridgePlan.plan(input: input, scope: .all)
        return plan.runnerLine as String?
    }

    func testUnknownRunnerHidesTheLine() {
        XCTAssertNil(line(nil))
    }

    func testKnownRunnerStatesAreNamed() {
        XCTAssertEqual(line(true), "Runner: running")
        XCTAssertEqual(line(false), "Runner: not running")
    }

    func testLiveLoadLeavesRunnerUnknown() {
        // The live path has no runner field to read; a fixed input is the only setter.
        XCTAssertNil(BridgeInput().runnerUp)
    }
}
