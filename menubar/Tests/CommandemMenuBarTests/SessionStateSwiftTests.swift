import XCTest
@testable import CommandemMenuBar

// Slice 2's gate: the GUI auto-continue timer fires ONLY when its own session
// is idle_after_reply. Before this, it fired after ANY completed turn, so it
// nudged sessions that were done and sessions that were waiting on the user.
final class SessionStateSwiftTests: XCTestCase {

    private let window = SessionStateSwift.idleWindow(autoContinueDelaySec: 180)

    private func state(_ tail: String, goal: String = "ship mission 547",
                       busy: Bool = false, agentSpokeLast: Bool = true,
                       idle: TimeInterval? = nil) -> SessionStateSwift {
        SessionStateSwift.state(tail: tail, goal: goal, agentSpokeLast: agentSpokeLast,
                                busy: busy, idle: idle ?? (window + 1), window: window)
    }

    func testIdlePlainStatementFires() {
        XCTAssertEqual(state("I added the parser and the focused test passes."),
                       .idleAfterReply)
    }

    func testAQuestionDoesNotFire() {
        XCTAssertEqual(state("I can take either path. Which would you like?"), .parked)
    }

    func testAnOptionsFenceDoesNotFire() {
        XCTAssertEqual(state("Pick one:\n```options\nA\nB\n```"), .parked)
    }

    func testADonePhraseDoesNotFire() {
        XCTAssertEqual(state("The suite is green and there is nothing left to do."),
                       .parked)
    }

    func testBelowTheWindowDoesNotFire() {
        XCTAssertEqual(state("Added the parser.", idle: window - 1), .parked,
                       "the idle threshold is a gate, not a suggestion")
    }

    func testALiveTurnIsNeverStuck() {
        XCTAssertEqual(state("Added the parser.", busy: true), .parked)
    }

    func testNoGoalMeansNothingToContinueToward() {
        XCTAssertEqual(state("Added the parser.", goal: "   "), .parked)
    }

    func testTheWindowNeverFallsBelowTheTieredFloor() {
        // The old fixed timer alone could nudge a deep model after 60s; the
        // tiered floor (MinStallWindow/2) is the reason it no longer can.
        XCTAssertEqual(SessionStateSwift.idleWindow(autoContinueDelaySec: 60),
                       SessionStateSwift.minStallWindowSec / 2)
        XCTAssertEqual(SessionStateSwift.idleWindow(autoContinueDelaySec: 1200), 1200)
    }
}
