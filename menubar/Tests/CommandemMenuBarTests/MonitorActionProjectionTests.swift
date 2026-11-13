import XCTest
@testable import CommandemMenuBar

final class MonitorActionProjectionTests: XCTestCase {
    private func signal(_ id: String, kind: String = "run", severity: String = "critical",
                        state: String = "failed", action: Bool? = nil,
                        stale: Bool = false, agesOut: String? = nil) throws -> CommandemMonitor.Signal {
        var row: [String: Any] = ["id": id, "source": "runs", "kind": kind,
            "severity": severity, "state": state, "summary": "Synthetic", "evidence": "Synthetic",
            "observed_at": "2030-01-01T00:00:00Z", "fresh_until": "2030-01-02T00:00:00Z",
            "stale": stale, "references": [], "actions": []]
        if let action { row["needs_action"] = action }
        if let agesOut { row["ages_out_at"] = agesOut }
        return try JSONDecoder().decode(CommandemMonitor.Signal.self,
            from: JSONSerialization.data(withJSONObject: row))
    }
    func testGoVerdictOwnsModernClassification() throws {
        let now = Date(timeIntervalSince1970: 1_893_456_000)
        let rows = try [signal("producer-no", action: false),
                        signal("producer-yes", severity: "info", state: "observed", action: true),
                        signal("stale", action: true, stale: true)]
        XCTAssertEqual(CommandemMonitor.scoped(rows, scope: .action, now: now).map(\.id), ["producer-yes"])
    }
    func testOldCLIUsesBatch15FallbackAndEventsStillAgeOut() throws {
        let now = Date(timeIntervalSince1970: 1_893_456_000)
        let rows = try [signal("health", kind: "project-health"),
                        signal("unknown", kind: "capacity", severity: "warning", state: "unknown"),
                        signal("expired", action: true, agesOut: "2020-01-01T00:00:00Z"),
                        signal("legacy-failure")]
        XCTAssertEqual(CommandemMonitor.scoped(rows, scope: .action, now: now).map(\.id), ["legacy-failure"])
    }
}
