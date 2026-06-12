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
        // Assert the PRODUCTION handled-events set (not a hand-typed copy
        // in the test) is a subset of the contract. Subset, not equality:
        // additive Go-side events deliberately don't require shell handling
        // (consumers ignore unknown events by contract). A renamed event
        // Go-side would drop out of the subset and fail here.
        XCTAssertTrue(PolarisStream.handledEvents.isSubset(of: Set(v.stream_events)),
            "PolarisStream.handledEvents drifted from contract/vocab.json")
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
