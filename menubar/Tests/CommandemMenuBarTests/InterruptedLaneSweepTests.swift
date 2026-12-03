import XCTest
@testable import CommandemMenuBar

/// Relaunch Continue decision for every restored lane (Mission m-8440db10): three restored tabs, only one
/// opened. The unopened, interrupted ones must be started for their decision without being opened.
@MainActor
final class InterruptedLaneSweepTests: XCTestCase {
    private func lane(_ n: String, agent: String = "claude") -> InterruptedLaneSweep.Lane {
        .init(project: "proj", namespace: n, agent: agent)
    }

    func testUnopenedMarkedLanesAreStartedAndTheOpenedOneIsNot() async {
        let opened = lane("proj"), second = lane("proj\u{1}1"), third = lane("proj\u{1}2", agent: "codex")
        var started: [InterruptedLaneSweep.Lane] = []
        let swept = await InterruptedLaneSweep.run(
            open: [opened, second, third],
            isMarked: { _ in true },
            isRunning: { $0 == opened },
            start: { started.append($0) })
        XCTAssertEqual(started, [second, third], "every unopened interrupted lane gets its decision")
        XCTAssertEqual(swept, started)
    }

    func testUnmarkedLaneIsLeftIdle() async {
        let a = lane("proj"), b = lane("proj\u{1}1"), c = lane("proj\u{1}2")
        var started: [InterruptedLaneSweep.Lane] = []
        await InterruptedLaneSweep.run(open: [a, b, c], isMarked: { $0 != b }, isRunning: { _ in false },
                                 start: { started.append($0) })
        XCTAssertEqual(started, [a, c], "a lane that was not interrupted must not be started")
    }

    func testDuplicateLaneIsStartedOnce() async {
        let a = lane("proj")
        var started = 0
        await InterruptedLaneSweep.run(open: [a, a], isMarked: { _ in true }, isRunning: { _ in false },
                                 start: { _ in started += 1 })
        XCTAssertEqual(started, 1)
    }

    /// Six marked unopened tabs: each start holds its slot for a while. At most four may be in flight at
    /// once (the planned relaunch's stagger), and all six must eventually start.
    func testSixMarkedLanesStartFourAtATime() async {
        let lanes = (0..<6).map { lane("proj\u{1}\($0)") }
        var inFlight = 0, peak = 0
        var started: [InterruptedLaneSweep.Lane] = []
        await InterruptedLaneSweep.run(open: lanes, isMarked: { _ in true }, isRunning: { _ in false },
                                       start: { l in
            inFlight += 1; peak = max(peak, inFlight); started.append(l)
            try? await Task.sleep(for: .milliseconds(50))
            inFlight -= 1
        })
        XCTAssertEqual(started.count, 6, "all six eventually start")
        XCTAssertLessThanOrEqual(peak, RelaunchStartPolicy.maxConcurrentReadiness, "never more than four in flight")
        XCTAssertEqual(peak, RelaunchStartPolicy.maxConcurrentReadiness, "the stagger still overlaps starts")
    }
}
