import XCTest
@testable import CommandemMenuBar

@MainActor final class ClaudeModelCatalogTests: XCTestCase {
    func testAliasLabelsFollowCatalogWithoutChangingDefaults() throws {
        let state = ClaudeModelCatalog()
        defer { _ = state.accept(Data("{}".utf8)) }
        let before = ChatModelPrefs.defaultModel
        let data = Data(#"{"alias_targets":{"fable":{"id":"claude-fable-5-2","name":"Fable 5.2"},"opus":{"id":"claude-opus-5-5","name":"Opus 5.5"},"sonnet":{"id":"claude-sonnet-5-5","name":"Sonnet 5.5"},"haiku":{"id":"claude-haiku-5-5","name":"Haiku 5.5"}}}"#.utf8)
        XCTAssertTrue(state.accept(data))
        for (alias, expected) in ["fable":"Fable 5.2", "opus":"Opus 5.5", "sonnet":"Sonnet 5.5", "haiku":"Haiku 5.5"] {
            XCTAssertEqual(ChatModelPrefs.label(alias), expected)
            XCTAssertEqual(ChatProviderModels.label(alias, agent: "claude"), expected)
        }
        XCTAssertTrue(state.accept(Data(#"{"catalog":[{"id":"provider-specific-model"}]}"#.utf8)))
        XCTAssertEqual(ChatModelPrefs.label("sonnet"), "sonnet", "An unresolved alias in a present catalog must not invent an old version")
        XCTAssertEqual(ChatModelPrefs.defaultModel, before)
        XCTAssertEqual(ChatModelPrefs.label("default"), "Claude's default")
        XCTAssertEqual(ChatModelPrefs.label("claude-fable-5"), "Fable 5 (pinned)")
        XCTAssertTrue(state.accept(Data("{}".utf8)))
        XCTAssertEqual(ChatModelPrefs.label("sonnet"), ChatModelPrefs.aliasVersion["sonnet"])
    }
    func testRefreshReadsCLIOnceAndAbsentCatalogRestoresFallback() async {
        let state = ClaudeModelCatalog()
        defer { _ = state.accept(Data("{}".utf8)) }
        var calls = 0
        let runner: ClaudeModelCatalog.Runner = { path, args in
            calls += 1
            XCTAssertEqual(path, "/owned/fake-cli")
            XCTAssertEqual(args, ["model", "--agent", "claude", "--json"])
            return .init(ok: true, output: calls == 1 ? #"{"alias_targets":{"opus":{"id":"claude-opus-future","name":"Opus future"}}}"# : "{}", stderr: "", exitCode: 0)
        }
        await state.refresh(commandemPath: "/owned/fake-cli", runner: runner)
        XCTAssertEqual(ChatModelPrefs.label("opus"), "Opus future")
        await state.refresh(commandemPath: "/owned/fake-cli", runner: runner)
        XCTAssertEqual(calls, 1)
        await state.refresh(commandemPath: "/owned/fake-cli", force: true, runner: runner)
        XCTAssertEqual(calls, 2)
        XCTAssertEqual(ChatModelPrefs.label("opus"), ChatModelPrefs.aliasVersion["opus"])
    }
}
