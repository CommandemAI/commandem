import XCTest
@testable import CommandemMenuBar

/// Mission 1138: the OpenCode, Copilot and Cursor pickers list models through the
/// generalized catalog client (`model --agent <preset> --json`), not a hard-coded list.
@MainActor
final class ACPPresetCatalogTests: XCTestCase {
    private func result(_ json: String, ok: Bool = true) -> CommandemExec.Result {
        .init(ok: ok, output: json, stderr: "", exitCode: ok ? 0 : 1)
    }

    func testPresetPickerListsTheModelsItsCatalogReports() async throws {
        for (chatID, preset) in [("acp:opencode", "opencode"), ("acp:copilot", "copilot"), ("acp:cursor", "cursor")] {
            let state = try XCTUnwrap(ChatProviderModels.discoveredCatalog(for: chatID), chatID)
            var calls: [[String]] = []
            await state.refresh(commandemPath: "/fake/commandem", force: true, runner: { _, args in
                calls.append(args)
                return self.result(#"{"agent":"\#(preset)","catalog_text":"","models":["m-a","m-b"],"model_labels":{"m-a":"Model A"},"catalog_status":"available","current_model":"m-a"}"#)
            })
            // One read-only call, no declaration lookup: presets are not in `clis --catalog`.
            XCTAssertEqual(calls, [["model", "--agent", preset, "--json"]], chatID)
            XCTAssertEqual(ChatProviderModels.baseModels(for: chatID), ["default", "m-a", "m-b"], chatID)
            XCTAssertEqual(state.labels(for: "default")["m-a"], "Model A")
        }
    }

    func testPresetCatalogIsAnHonestUnknownWhenUnavailable() async throws {
        let state = try XCTUnwrap(ChatProviderModels.discoveredCatalog(for: "acp:opencode"))
        await state.refresh(commandemPath: "/fake/commandem", force: true, runner: { _, _ in
            self.result(#"{"agent":"opencode","catalog_text":"sign-in needed","models":[],"model_labels":{},"catalog_status":"unavailable"}"#)
        })
        XCTAssertEqual(ChatProviderModels.baseModels(for: "acp:opencode"), ["default"])
        XCTAssertTrue(state.statusText(for: "default").contains("Could not refresh models"), state.statusText(for: "default"))
    }

    func testPresetStateDoesNotAnswerForOtherAgents() {
        XCTAssertNil(ChatProviderModels.discoveredCatalog(for: "acp:mycli"))
        XCTAssertEqual(ChatProviderModels.discoveredCatalog(for: "gemini")?.agent, "gemini")
    }
}
