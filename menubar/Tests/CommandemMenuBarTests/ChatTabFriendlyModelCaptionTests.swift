import XCTest
@testable import CommandemMenuBar

/// The tab caption is the friendly model name for every agent; the icon names
/// the agent. Never a bare version, never a raw local id.
@MainActor
final class ChatTabFriendlyModelCaptionTests: XCTestCase {
    private func captions(_ rows: [(String, String?)], names: [Int: ChatTabShortLabel.Name] = [:]) -> [String] {
        ChatTabStrip.items(ids: Array(rows.indices), agent: { rows[$0].0 }, busy: { _ in false },
                           modelLabel: { rows[$0].1 }, name: { names[$0] ?? .automatic }).map(\.displayTitle)
    }

    func testScreenshotCases() {
        let result = captions([("claude", "claude-opus-5-5"), ("codex", "default"), ("local", "qwen3-coder:30b")])
        XCTAssertEqual(result, ["Opus 5.5", "Codex", "Qwen3 Coder 30B"])
        XCTAssertFalse(result[0].hasPrefix("5."), "a bare version must never be a caption")
    }

    func testProductionLabelFormStillKeepsFamily() {
        // Window code passes modelCaption output, already friendly.
        XCTAssertEqual(captions([("claude", "Opus 5.5"), ("codex", "GPT-5.1 Codex")]), ["Opus 5.5", "GPT-5.1 Codex"])
    }

    func testSameFamilyTabsKeepFamilyAndAreDistinct() {
        XCTAssertEqual(captions([("claude", "claude-opus-5-5"), ("claude", "claude-sonnet-5-5")]),
                       ["Opus 5.5", "Sonnet 5.5"])
        XCTAssertEqual(captions([("claude", "claude-opus-5-5"), ("claude", "claude-opus-5-5")]),
                       ["Opus 5.5", "Opus 5.5 2"])
    }

    func testLocalIdsArePrettified() {
        XCTAssertEqual(ChatTabShortLabel.prettyLocalModel("llama3.1:8b"), "Llama3.1 8B")
        XCTAssertEqual(ChatTabShortLabel.prettyLocalModel("deepseek-coder-v2:16b"), "Deepseek Coder V2 16B")
        XCTAssertEqual(ChatTabShortLabel.prettyLocalModel("qwen2.5_7b-instruct:latest"), "Qwen2.5 7B Instruct")
        XCTAssertEqual(ChatTabShortLabel.prettyLocalModel("gpt-oss:20b"), "Gpt Oss 20B")
    }

    func testLongLocalCaptionDropsTheTailNotTheFamily() {
        let caption = captions([("local", "deepseek-coder-v2:16b")])[0]
        XCTAssertTrue(caption.hasPrefix("Deepseek Coder"))
        XCTAssertLessThanOrEqual(caption.count, 20)
    }

    func testCustomCaptionStillWins() {
        XCTAssertEqual(captions([("claude", "claude-opus-5-5")], names: [0: .custom("Release plan")]), ["Release plan"])
    }

    func testHoverKeepsRawIdAndAgent() {
        let items = ChatTabStrip.items(ids: [0], agent: { _ in "claude" }, busy: { _ in false },
                                       modelLabel: { _ in "claude-opus-5-5" }, effort: { _ in "high" },
                                       name: { _ in .automatic })
        XCTAssertTrue(items[0].helpText.contains("Claude"))
        XCTAssertTrue(items[0].helpText.contains("claude-opus-5-5"))
        XCTAssertTrue(items[0].helpText.contains("Requested effort: high"))
    }
}
