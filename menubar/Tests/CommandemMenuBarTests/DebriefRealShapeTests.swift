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
}
