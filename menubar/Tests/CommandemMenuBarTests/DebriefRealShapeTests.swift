import XCTest
@testable import CommandemMenuBar

/// Tests from CAPTURED real `commandem debrief --json` shapes (free text redacted). These use only
/// the page's public text and gate title, so they catch the two real-data failures a hand-written
/// fixture missed: a vacuous run reading "verified", and a blocked run reading "Done".
final class DebriefRealShapeTests: XCTestCase {
    private func text(_ json: String) throws -> String {
        String(DebriefDoc.docText(try XCTUnwrap(DebriefFixture.decoded(json))).characters)
    }

    func testRealVacuousVerifiedRunNeverReadsVerifiedOrOverclaimsTheGate() throws {
        let t = try text(DebriefFixture.realVacuousVerified)
        XCTAssertTrue(t.contains("Unverified (vacuous)"))
        XCTAssertFalse(t.contains("Reason: verified"), "receipt vocabulary printed raw")
        XCTAssertFalse(t.lowercased().contains("the gate stopped it"), "overclaims a vacuous check")
        XCTAssertTrue(t.contains("Stopped when its own check passed. That check passes without the work too."))
    }

    func testRealBlockedRunIsHeadedBlockedNotDone() throws {
        let t = try text(DebriefFixture.realBlocked)
        XCTAssertTrue(t.contains("Blocked, did not finish"))
        XCTAssertFalse(t.contains("Done."), "a blocked run must not head as Done")
        XCTAssertFalse(t.contains("Reason: blocked"))
    }

    func testPassedNonOutcomeGateTitleIsItsOwnCheck() throws {
        let g = try DebriefData.Gate(from: DebriefTests.decoder(#"{"state":"passed","source":"verify_command"}"#))
        XCTAssertEqual(DebriefDoc.gateReading(g).title, "Passed its own check")
    }

    func testUnknownGateStateStringIsSimple() throws {
        let g = try DebriefData.Gate(from: DebriefTests.decoder(#"{"state":"unknown"}"#))
        XCTAssertEqual(DebriefDoc.gateReading(g).title, "Unverified (unknown)")
    }

    /// The demo's Verified page: a passed outcome gate ended the run, turns are unknown (null), not 0.
    func testRealGatedPassedRunReadsVerifiedWithoutStopReasonGap() throws {
        let t = try text(DebriefFixture.realGatedPassed)
        print("VERIFIED-PAGE-TEXT-BEGIN\n\(t)\nVERIFIED-PAGE-TEXT-END")
        XCTAssertTrue(t.contains("Done. Stopped when its own check passed."))
        XCTAssertFalse(t.contains("Stop reason not recorded"))
        XCTAssertFalse(t.contains("0 turn"), "unknown turns must not read as 0")
        let d = try XCTUnwrap(DebriefFixture.decoded(DebriefFixture.realGatedPassed))
        XCTAssertNil(d.cost?.turns)
        XCTAssertEqual(DebriefDoc.costReading(d.cost), "$0.20")
    }

    /// An older Debrief that left stopped_by unknown must not say the stop reason is missing for a passed outcome gate.
    func testPassedOutcomeGateWithUnknownStopStillReadsStopped() throws {
        let g = try DebriefData.Gate(from: DebriefTests.decoder(#"{"state":"passed","source":"outcome_gate"}"#))
        let r = DebriefData.Result.make(phase: "done", stopped_by: "unknown", reason: "done")
        XCTAssertEqual(DebriefDoc.resultReading(r, gate: g).text, "Done. Stopped when its own check passed.")
        let v = try DebriefData.Gate(from: DebriefTests.decoder(#"{"state":"unknown","source":"unknown"}"#))
        XCTAssertTrue(DebriefDoc.resultReading(r, gate: v).text.contains("Stop reason not recorded."))
    }
}
