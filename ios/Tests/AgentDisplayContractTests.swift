import XCTest
@testable import Commandem

/// contract/agent_display.json is the one source of agent display names. The
/// phone's table must equal it, so a reworded contract label fails here instead
/// of drifting (Fable surfaces audit item 6).
final class AgentDisplayContractTests: XCTestCase {
    private func rows() throws -> [(id: String, label: String)] {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let data = try Data(contentsOf: root.appendingPathComponent("contract/agent_display.json"))
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        let agents = try XCTUnwrap(object["agents"] as? [[String: Any]])
        return try agents.map { (try XCTUnwrap($0["id"] as? String), try XCTUnwrap($0["label"] as? String)) }
    }

    private func drift(_ rows: [(id: String, label: String)]) -> [String] {
        rows.filter { AgentDisplayLabels.label($0.id) != $0.label }.map(\.id)
    }

    func testPhoneAgentLabelsEqualTheContract() throws {
        let rows = try rows()
        XCTAssertGreaterThanOrEqual(rows.count, 8)
        XCTAssertEqual(drift(rows), [])
    }

    func testBuiltInPickerFallbacksUseTheContractLabels() throws {
        for option in ChatProviderOption.fallbacks {
            let expected = try rows().first { $0.id == option.id }?.label
            XCTAssertEqual(option.label, expected, option.id)
        }
    }

    func testDriftCheckCanFailWhenAContractLabelChanges() throws {
        let mutated = try rows().map { $0.id == "gemini" ? ($0.id, $0.label + " (changed)") : $0 }
        XCTAssertEqual(drift(mutated), ["gemini"])
    }
}
