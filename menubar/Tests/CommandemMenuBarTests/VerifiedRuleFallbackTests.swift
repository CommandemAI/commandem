import XCTest
@testable import CommandemMenuBar

final class VerifiedRuleFallbackTests: XCTestCase {
    func testTrackerFallbackDoesNotTurnTheStopReasonIntoTrust() throws {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        for reason in ["verified", "done", "error"] {
            let raw = """
            {"kind":"run","id":"r1","state":"done","live_verified":false,
             "last_completed":{"run_id":"r1","task":"fixture","reason":"\(reason)","finished_at":"2026-11-13T00:00:00Z"},
             "actions":{"open":{"available":false,"reason":"fixture"},"steer":{"available":false,"reason":"fixture"},"stop":{"available":false,"reason":"fixture"}}}
            """
            let row = try JSONDecoder().decode(ProjectDashboardSnapshot.TrackerRow.self, from: Data(raw.utf8))
            let result = try XCTUnwrap(OverviewAgents.resultLine(for: row, receipt: nil, now: now))
            XCTAssertNil(result.outcome)
            XCTAssertTrue(result.text.hasPrefix("Trust not reported"), "TRACKER_STOP_REASON_BECAME_TRUST: \(result.text)")
            XCTAssertFalse(result.text.contains("(verified)"))
            let receipt = try JSONDecoder().decode(OverviewReceipt.self, from: Data("""
            {"project":"Fixture","task":"fixture","reason":"verified","run_id":"r1","finished_at":"2026-11-13T00:00:00Z",
             "verdict":{"outcome":"verified","gate_state":"passed","gate_source":"outcome_gate","trust_state":"verified","trust_label":"Verified by check"}}
            """.utf8))
            let known = try XCTUnwrap(OverviewAgents.resultLine(for: row, receipt: receipt, now: now))
            XCTAssertEqual(known.outcome, .verified, "a real Go trust reading stays verified")
        }
    }
}
