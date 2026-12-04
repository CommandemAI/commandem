import XCTest
@testable import CommandemMenuBar

/// Swift half of the OpenCode qualification contract. Go owns the preflight
/// (`internal/opencodepreflight`) and asserts the same `opencode_qualification`
/// block in contract/vocab.json; the shell only labels and routes.
final class OpenCodeQualificationContractTests: XCTestCase {
    private func qualification() throws -> [String: Any] {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()  // CommandemMenuBarTests
            .deletingLastPathComponent()  // Tests
            .deletingLastPathComponent()  // menubar
            .deletingLastPathComponent()  // repo root
            .appendingPathComponent("contract/vocab.json")
        let obj = try JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any]
        return try XCTUnwrap(obj?["opencode_qualification"] as? [String: Any],
                             "contract/vocab.json lost opencode_qualification")
    }

    func testPickerNamesOpenCodeAsTheContractDoes() throws {
        let q = try qualification()
        let preset = try XCTUnwrap(ACPPresetAgents.all.first { $0.preset == "opencode" })
        XCTAssertEqual(preset.shortName, q["display_name"] as? String)
        XCTAssertEqual(preset.id, "acp:opencode")
    }

    func testContractIsCopilotOnlyAndPinsTheQualifiedVersion() throws {
        let q = try qualification()
        XCTAssertEqual(q["version"] as? String, "v2.4.4")
        XCTAssertEqual(q["allowed_integration"] as? String, "github-copilot")
        XCTAssertEqual(q["model_prefix"] as? String, "github-copilot/")
        let env = try XCTUnwrap(q["refused_env"] as? [String])
        for name in ["OPENAI_API_KEY", "ANTHROPIC_API_KEY", "OPENROUTER_API_KEY", "GROQ_API_KEY"] {
            XCTAssertTrue(env.contains(name), name)
        }
    }
}
