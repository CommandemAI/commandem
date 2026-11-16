import XCTest
@testable import CommandemMenuBar

@MainActor final class ClaudeModelCatalogTests: XCTestCase {
    private static func declaration(_ ids: [String]) -> String {
        let models = ids.map { ["id": $0, "label": "Declared " + $0] }
        let json: [String: Any] = ["schema_version": 1, "catalog": [["id": "claude", "label": "Claude", "models": ["static": models, "discover_cmd": ["model", "--agent", "claude", "--json"], "effort_levels": []]]]]
        return String(decoding: try! JSONSerialization.data(withJSONObject: json), as: UTF8.self)
    }
    private func isolated(_ body: (ClaudeModelCatalog) throws -> Void) rethrows {
        let state = ClaudeModelCatalog.shared, saved = ClaudeModelCatalog.shared.snapshotForTesting()
        state.resetForTesting(directory: nil)
        defer { state.restoreForTesting(saved) }
        try body(state)
    }
    func testDeclaredChoicesAugmentThePermanentAliasFloor() {
        isolated { state in
            XCTAssertTrue(state.acceptDeclaration(Data(Self.declaration(["opus", "fixture-new-model"]).utf8)))
            XCTAssertEqual(ChatModelPrefs.all, ClaudeModelCatalog.builtInChoices + ["fixture-new-model"])
            XCTAssertTrue(state.acceptDeclaration(Data(Self.declaration(["fable"]).utf8)))
            XCTAssertEqual(ChatModelPrefs.all, ClaudeModelCatalog.builtInChoices)
        }
    }
    func testMalformedCatalogCannotAddAnOfferedChoice() {
        isolated { state in
            XCTAssertTrue(state.accept(Data(#"{"catalog":[{"id":"fixture-model"}]}"#.utf8)))
            let before = ChatModelPrefs.all
            XCTAssertFalse(state.accept(Data(#"{"catalog":[{"id":"duplicate"},{"id":"duplicate"}]}"#.utf8)))
            XCTAssertEqual(ChatModelPrefs.all, before)
        }
    }
    func testPickerRetainsAliasesAndAddsOnlyDeclaredOrDiscoveredIDs() {
        isolated { state in
            XCTAssertTrue(state.accept(Data(#"{"catalog":[{"id":"claude-sonnet-fixture"}]}"#.utf8)))
            XCTAssertEqual(ChatProviderModels.baseModels(for: "claude"), ClaudeModelCatalog.builtInChoices + ["claude-sonnet-fixture"])
            XCTAssertFalse(ChatProviderModels.baseModels(for: "claude").contains("unoffered-fixture-id"))
        }
    }
    func testAliasLabelsFollowCatalogWithoutChangingDefaults() throws {
        try isolated { state in
            let before = ChatModelPrefs.defaultModel
            let data = Data(#"{"alias_targets":{"fable":{"id":"claude-fable-5-2","name":"Fable 5.2"},"opus":{"id":"claude-opus-5-5","name":"Opus 5.5"},"sonnet":{"id":"claude-sonnet-5-5","name":"Sonnet 5.5"},"haiku":{"id":"claude-haiku-5-5","name":"Haiku 5.5"}}}"#.utf8)
            XCTAssertTrue(state.accept(data))
            for (alias, expected) in ["fable":"Fable 5.2", "opus":"Opus 5.5", "sonnet":"Sonnet 5.5", "haiku":"Haiku 5.5"] {
                XCTAssertEqual(ChatModelPrefs.label(alias), expected)
                XCTAssertEqual(ChatProviderModels.label(alias, agent: "claude"), expected)
            }
            XCTAssertTrue(state.accept(Data(#"{"catalog":[{"id":"provider-specific-model"}]}"#.utf8)))
            XCTAssertEqual(ChatModelPrefs.label("sonnet"), "Sonnet (latest)")
            XCTAssertEqual(ChatModelPrefs.defaultModel, before)
            XCTAssertEqual(ChatModelPrefs.label("default"), "Claude's default")
            XCTAssertEqual(ChatModelPrefs.label("claude-fable-5"), "Fable 5 (pinned)")
            XCTAssertFalse(state.accept(Data("{}".utf8)), "unrecognized discovery must not erase a last-good catalogue")
        }
    }
    func testRefreshReadsDeclarationThenDiscoveryAndThrottlesWithoutErasingLastGood() async {
        let state = ClaudeModelCatalog.shared, saved = ClaudeModelCatalog.shared.snapshotForTesting()
        state.resetForTesting(directory: nil)
        defer { state.restoreForTesting(saved) }
        var calls = 0
        let runner: ClaudeModelCatalog.Runner = { path, args in
            XCTAssertEqual(path, "/owned/fake-cli")
            if args == ["clis", "--catalog", "--json"] {
                return .init(ok: true, output: Self.declaration([]), stderr: "", exitCode: 0)
            }
            calls += 1
            XCTAssertEqual(args, ["model", "--agent", "claude", "--json"])
            return .init(ok: true, output: calls == 1 ? #"{"alias_targets":{"opus":{"id":"claude-opus-future","name":"Opus future"}}}"# : "{}", stderr: "", exitCode: 0)
        }
        await state.refresh(commandemPath: "/owned/fake-cli", runner: runner)
        XCTAssertEqual(ChatModelPrefs.label("opus"), "Opus future")
        await state.refresh(commandemPath: "/owned/fake-cli", runner: runner)
        XCTAssertEqual(calls, 1)
        await state.refresh(commandemPath: "/owned/fake-cli", force: true, runner: runner)
        XCTAssertEqual(calls, 2)
        XCTAssertEqual(ChatModelPrefs.label("opus"), "Opus future")
        XCTAssertTrue(state.status()?.contains("Could not refresh") == true)
    }
}
