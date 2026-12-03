import XCTest
@testable import CommandemMenuBar

/// Relaunch Continue decision for every restored lane (Mission m-8440db10): three restored tabs, only one
/// opened. The unopened, interrupted ones must be started for their decision without being opened.
@MainActor
final class InterruptedLaneSweepTests: XCTestCase {
    private func lane(_ n: String, agent: String = "claude") -> InterruptedLaneSweep.Lane {
        .init(project: "proj", namespace: n, agent: agent)
    }

    func testUnopenedMarkedLanesAreStartedAndTheOpenedOneIsNot() {
        let opened = lane("proj"), second = lane("proj\u{1}1"), third = lane("proj\u{1}2", agent: "codex")
        var started: [InterruptedLaneSweep.Lane] = []
        let swept = InterruptedLaneSweep.run(
            open: [opened, second, third],
            isMarked: { _ in true },
            isRunning: { $0 == opened },
            start: { started.append($0) })
        XCTAssertEqual(started, [second, third], "every unopened interrupted lane gets its decision")
        XCTAssertEqual(swept, started)
    }

    func testUnmarkedLaneIsLeftIdle() {
        let a = lane("proj"), b = lane("proj\u{1}1"), c = lane("proj\u{1}2")
        var started: [InterruptedLaneSweep.Lane] = []
        InterruptedLaneSweep.run(open: [a, b, c], isMarked: { $0 != b }, isRunning: { _ in false },
                                 start: { started.append($0) })
        XCTAssertEqual(started, [a, c], "a lane that was not interrupted must not be started")
    }

    func testDuplicateLaneIsStartedOnce() {
        let a = lane("proj")
        var started = 0
        InterruptedLaneSweep.run(open: [a, a], isMarked: { _ in true }, isRunning: { _ in false },
                                 start: { _ in started += 1 })
        XCTAssertEqual(started, 1)
    }
}
