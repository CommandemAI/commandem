import XCTest
@testable import CommandemMenuBar

/// Mission m-9c2df512: the relaunch instrument names why an open lane is not
/// carried across a relaunch.
final class RelaunchLaneTraceTests: XCTestCase {
    private func skip(open: Bool = true, config: Bool = true, fresh: Bool = false, standard: Bool = true,
                      recorded: String? = "s-1", exists: Bool = true, session: String? = "s-1") -> RelaunchLaneTrace.IdleSkip? {
        RelaunchLaneTrace.idleSkip(tabOpen: open, configMatches: config, fresh: fresh, standardPrivacy: standard,
                                   recordedSession: recorded, chatExists: exists, chatSession: session)
    }

    func testANeverStartedLaneIsNamed() {
        XCTAssertEqual(skip(exists: false, session: nil), .neverStartedThisLaunch)
    }

    func testAControllerWithoutTheRecordedSessionIsNamed() {
        XCTAssertEqual(skip(session: nil), .sessionNotAttached)
        XCTAssertEqual(skip(session: "s-other"), .sessionNotAttached)
    }

    func testAnAttachedLaneIsNotSkipped() {
        XCTAssertNil(skip())
    }

    func testGuardOrderMatchesIdleLaneObservations() {
        XCTAssertEqual(skip(open: false, config: false, exists: false), .tabClosed)
        XCTAssertEqual(skip(config: false, fresh: true), .configUnreadableOrAgentChanged)
        XCTAssertEqual(skip(fresh: true, standard: false), .freshSelected)
        XCTAssertEqual(skip(standard: false, recorded: nil), .notStandardPrivacy)
        XCTAssertEqual(skip(recorded: nil, exists: false), .noRecordedSession)
    }

    func testLinesSayWhy() {
        XCTAssertEqual(RelaunchLaneTrace.idleSkipLine(.neverStartedThisLaunch, project: "Commandem", namespace: "Commandem\u{01}tab:9", agent: "grok"),
                       "CHAT-RELAUNCH-IDLE-SKIP reason=never_started_this_launch project=Commandem namespace=Commandem\u{01}tab:9 agent=grok")
        XCTAssertEqual(RelaunchLaneTrace.sweepLine(lanes: 0, open: 17, marked: 0, running: 0),
                       "CHAT-RELAUNCH reason=interrupted_lane_sweep lanes=0 open=17 marked=0 marked_running=0")
    }
}
