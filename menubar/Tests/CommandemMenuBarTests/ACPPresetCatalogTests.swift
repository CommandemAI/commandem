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
            // force is the owner's Refresh button, so it asks the agent again.
            XCTAssertEqual(calls, [["model", "--agent", preset, "--json", "--refresh"]], chatID)
            XCTAssertEqual(ChatProviderModels.baseModels(for: chatID), ["default", "m-a", "m-b"], chatID)
            XCTAssertEqual(state.labels(for: "default")["m-a"], "Model A")
        }
    }

    /// Reading the list opens an agent session (Copilot keeps each one), so the Go verb
    /// caches it. Only the owner's explicit refresh may bypass that cache.
    func testOnlyAnOwnerForcedRefreshAsksTheAgentAgain() async throws {
        let json = #"{"agent":"copilot","catalog_text":"","models":["m-a"],"model_labels":{},"catalog_status":"available"}"#
        let state = try XCTUnwrap(ChatProviderModels.discoveredCatalog(for: "acp:copilot"))
        let account = "acp-refresh-argv-test"
        state.forget(account: account)
        var automatic: [[String]] = []
        await state.refresh(commandemPath: "/fake/commandem", account: account, force: false, runner: { _, args in
            automatic.append(args)
            return self.result(json)
        })
        XCTAssertEqual(automatic, [["model", "--agent", "copilot", "--json", "--account", account]],
                       "an automatic refresh must be served from the cache")
        XCTAssertFalse(automatic.joined().contains("--refresh"))
        var forced: [[String]] = []
        await state.refresh(commandemPath: "/fake/commandem", force: true, runner: { _, args in
            forced.append(args)
            return self.result(json)
        })
        XCTAssertEqual(forced, [["model", "--agent", "copilot", "--json", "--refresh"]])
        state.forget(account: account)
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
