import XCTest
@testable import CommandemMenuBar

/// Relaunch Continue decision for every restored lane (Mission m-8440db10): three restored tabs, only one
/// opened. The unopened, interrupted ones must be started for their decision without being opened.
@MainActor
final class InterruptedLaneSweepTests: XCTestCase {
    private func lane(_ n: String, agent: String = "claude") -> InterruptedLaneSweep.Lane {
        .init(project: "proj", namespace: n, agent: agent)
    }

    /// Skip reasons (owner diagnosis 2026-12-09): the five checks collapsed into one (owner request) line, so a lane
    /// skipped at two relaunches could not be explained. Each failing check must name itself, in order.
    func testEachFailingCheckNamesItsOwnReason() {
        typealias R = InterruptedLaneSweep.SkipReason
        func decide(open: Bool = true, config: Bool = true, notFresh: Bool = true, idle: Bool = true,
                    session: Bool = true) -> R? {
            InterruptedLaneSweep.decide(tabOpen: open, configMatches: config, notFresh: notFresh,
                                        idleChatAvailable: idle, sessionRecorded: session)
        }
        XCTAssertNil(decide())
        XCTAssertEqual(decide(open: false), .tabClosed)
        XCTAssertEqual(decide(config: false), .configUnreadableOrAgentChanged)
        XCTAssertEqual(decide(notFresh: false), .freshSelected)
        XCTAssertEqual(decide(idle: false), .noIdleChatAvailable)
        XCTAssertEqual(decide(session: false), .noRecordedSession)
        XCTAssertEqual(Set(R.allCases.map(\.rawValue)).count, 5, "five distinct log names")
        // Everything failing reports the first check, not a later one.
        XCTAssertEqual(decide(open: false, config: false, notFresh: false, idle: false, session: false), .tabClosed)
    }

    func testLaterChecksDoNotRunAfterAFailure() {
        var ran: [String] = []
        let reason = InterruptedLaneSweep.decide(
            tabOpen: { ran.append("open"); return true }(),
            configMatches: { ran.append("config"); return false }(),
            notFresh: { ran.append("fresh"); return true }(),
            idleChatAvailable: { ran.append("idle"); return true }(),
            sessionRecorded: { ran.append("session"); return true }())
        XCTAssertEqual(reason, .configUnreadableOrAgentChanged)
        XCTAssertEqual(ran, ["open", "config"], "idle-chat lookup creates a chat, so it must not run after a failure")
    }

    func testSkipLineCarriesReasonAndLaneIdentity() {
        let line = InterruptedLaneSweep.skipLine(.noRecordedSession, lane: lane("proj\u{1}tab:7", agent: "codex"))
        XCTAssertTrue(line.contains("reason=no_recorded_session"))
        XCTAssertTrue(line.contains("project=proj"))
        XCTAssertTrue(line.contains("agent=codex"))
        XCTAssertTrue(line.contains("namespace=proj\u{1}tab:7"))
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
