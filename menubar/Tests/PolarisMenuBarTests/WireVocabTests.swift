import XCTest
@testable import PolarisMenuBar

// Asserts the Swift WireVocab enums match contract/vocab.json (the same
// fixture the Go test TestGoVocabMatchesContract asserts). A rename on
// either side of the build boundary fails one of the two tests.
final class WireVocabTests: XCTestCase {
    struct Vocab: Decodable {
        let buckets: [String]
        let agent_phases: [String]
        let check_statuses: [String]
        let monitor_statuses: [String]
        let stream_events: [String]
    }

    private func loadFixture() throws -> Vocab {
        // #filePath is this source at <repo>/menubar/Tests/PolarisMenuBarTests/.
        // Walk up to <repo>, then contract/vocab.json.
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/vocab.json")
        let data = try Data(contentsOf: url)
        return try JSONDecoder().decode(Vocab.self, from: data)
    }

    private func assertSet(_ name: String, _ got: [String], _ want: [String]) {
        XCTAssertEqual(Set(got), Set(want),
            "\(name): Swift WireVocab drifted from contract/vocab.json")
    }

    func testWireVocabMatchesContract() throws {
        let v = try loadFixture()
        assertSet("buckets", AttentionBucket.allCases.map(\.rawValue), v.buckets)
        assertSet("agent_phases", AgentPhase.allCases.map(\.rawValue), v.agent_phases)
        assertSet("check_statuses", CheckStatus.allCases.map(\.rawValue), v.check_statuses)
        assertSet("monitor_statuses", MonitorStatus.allCases.map(\.rawValue), v.monitor_statuses)
        // The shell has no enum for stream event names (it switches on raw
        // names and ignores unknowns), but the names it does handle must
        // exist in the contract -- a renamed event would otherwise be
        // silently dropped.
        let handled: Set<String> = [
            "hello", "snapshot", "attention_enter", "attention_leave",
            "approvals", "error",
        ]
        XCTAssertTrue(handled.isSubset(of: Set(v.stream_events)),
            "stream events the shell handles drifted from contract/vocab.json")
    }

    // Regression for the exact drift this work fixed: the awaiting-approval
    // notification-reason branch was dead because it compared the wire's
    // "awaiting-approval" against a "awaiting_approval" literal.
    func testAwaitingApprovalReason() throws {
        let json = #"[{"name":"X","working_dir":"/tmp/x","agent":{"phase":"awaiting-approval"}}]"#
        let ps = try JSONDecoder().decode([PolarisProject].self, from: json.data(using: .utf8)!)
        let reason = PolarisStreamTestShim.attentionReason(projects: ps, project: "X")
        XCTAssertEqual(reason, "agent awaiting approval",
            "awaiting-approval phase must map to its reason (the underscore-typo regression)")
    }
}
