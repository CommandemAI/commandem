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

    func testCaptionIsBrandPlusFamilyWithNoVersionOrSize() {
        let result = captions([("claude", "claude-opus-5-5"), ("claude", "claude-sonnet-5-5"),
                               ("claude", "claude-haiku-4-5"), ("codex", "gpt-5.1-codex"),
                               ("gemini", "gemini-3-pro"), ("gemini", "gemini-2.5-flash"),
                               ("local", "qwen3-coder:30b")])
        XCTAssertEqual(result, ["Claude Opus", "Claude Sonnet", "Claude Haiku", "Codex",
                                "Gemini Pro", "Gemini Flash", "Qwen Coder"])
    }

    func testClaudeFableHasItsOwnFamily() {
        XCTAssertEqual(captions([("claude", "claude-fable-5-0"), ("claude", "Fable 5")]), ["Claude Fable", "Claude Fable 2"])
    }

    /// `agy models` needs a signed-in account, so no real id list is stored in
    /// the repo; these are the id and display-label shapes its TSV carries
    /// (an id column, then a label). The caption must name Antigravity, never
    /// Gemini, whatever vendor family the model comes from.
    func testAntigravityNamesAntigravityPlusFamilyNeverGemini() {
        let result = captions([("antigravity", "gemini-3-pro-high"), ("antigravity", "Gemini 3 Flash"),
                               ("antigravity", "claude-sonnet-4-5-thinking"), ("antigravity", "Claude Opus 4.5 (Thinking)"),
                               ("antigravity", "gpt-oss-120b-medium"), ("antigravity", "default"),
                               ("gemini", "gemini-3-pro")])
        XCTAssertEqual(result, ["Antigravity Pro", "Antigravity Flash", "Antigravity Sonnet", "Antigravity Opus",
                                "Antigravity", "Antigravity 2", "Gemini Pro"])
        XCTAssertFalse(result.dropLast().contains { $0.contains("Gemini") })
    }

    /// Ids read (read-only) from stored Antigravity CLI conversation data in
    /// ~/.gemini/antigravity-cli on 2026-11-26. Some are opaque placeholders.
    func testAntigravityCaptionsForIdsSeenInStoredSessions() {
        let ids = ["gemini-3.8-flash-medium", "gemini-3.8-flash-high", "gemini-3.8-flash-tiered", "gemini-3.5-flash-lite",
                   "gemini-pro-default", "gemini-4-argon-medium", "claude-sonnet-4-6", "gpt-oss-120b-medium",
                   "MODEL_OPENAI_GPT_OSS_120B_MEDIUM", "MODEL_PLACEHOLDER_M35"]
        let caps = captions(ids.map { ("antigravity", $0) })
        XCTAssertEqual(caps, ["Antigravity Flash", "Antigravity Flash 2", "Antigravity Flash 3", "Antigravity Lite",
                              "Antigravity Pro", "Antigravity", "Antigravity Sonnet", "Antigravity 2",
                              "Antigravity 3", "Antigravity 4"])
        XCTAssertFalse(caps.contains { $0.contains("Gemini") })
    }

    /// Owner decision 2026-12-03: every agent's tab shows its model family, not
    /// only Claude and Gemini. Ids are the ones the repo and the Codex catalog
    /// carry (gpt-5.6-sol/luna/terra, gpt-5.1-codex-max/mini, grok-code-fast-1).
    func testCodexNamesItsFamilyAndKeepsBareVersionsAsCodex() {
        XCTAssertEqual(captions([("codex", "gpt-5.6-sol"), ("codex", "gpt-5.6-luna-v1"),
                                 ("codex", "gpt-5.6-terra"), ("codex", "gpt-5.1-codex-max"),
                                 ("codex", "gpt-5.1-codex-mini"), ("codex", "gpt-5.6-sol-high-v1")]),
                       ["Codex Sol", "Codex Luna", "Codex Terra", "Codex Max", "Codex Mini", "Codex Sol 2"])
        XCTAssertEqual(captions([("codex", "gpt-5.5"), ("codex", "gpt-5.1-codex"), ("codex", "default")]),
                       ["Codex", "Codex 2", "Codex 3"])
    }

    func testGrokNamesItsFamily() {
        XCTAssertEqual(captions([("grok", "grok-code-fast-1"), ("grok", "grok-4.7")]), ["Grok Code", "Grok"])
    }

    /// OpenCode and the other registered agents show the family of the model
    /// they route to ("provider/model" ids included), under their own name.
    func testOtherRegisteredAgentsNameTheFamilyTheyRouteTo() {
        XCTAssertEqual(captions([("acp:opencode", "anthropic/claude-sonnet-4-5"), ("acp:opencode", "openai/gpt-5.6-luna"),
                                 ("acp:opencode", "google/gemini-3-pro"), ("acp:opencode", "opencode/grok-code-fast-1"),
                                 ("acp:opencode", "anthropic/claude-opus-5-5")]),
                       ["OpenCode Sonnet", "OpenCode Luna", "OpenCode Pro", "OpenCode Fast", "OpenCode Opus"])
        XCTAssertEqual(captions([("acp:copilot", "claude-haiku-4-5"), ("acp:cursor", "gpt-5.1-codex-max"),
                                 ("goose", "claude-sonnet-4-5"), ("muse", "default")]),
                       ["Copilot Haiku", "Cursor Max", "Goose Sonnet", "Muse"])
        XCTAssertFalse(captions([("acp:opencode", "provider-x/unnamed")]).first!.contains("Pro"),
                       "family words match whole words, not substrings (provider is not Pro)")
    }

    /// The 20-character cap and its shortening rule carry over to every agent.
    func testNewFamiliesKeepTheTwentyCharacterCap() {
        let all = captions([("antigravity", "gemini-3.5-flash-lite"), ("acp:opencode", "google/gemini-3.5-flash-lite"),
                            ("acp:opencode", "anthropic/claude-sonnet-4-5")])
        XCTAssertTrue(all.allSatisfy { $0.count <= 20 }, "\(all)")
        XCTAssertEqual(all[1], "OpenCode Flash Lite")
    }

    /// A session-reported Antigravity model outranks the configured one all the
    /// way to the caption (the live tab path passes `reported`).
    func testAntigravityReportedModelDrivesTheCaption() {
        let configured = ChatTabStrip.modelCaption(agent: "antigravity", configured: "gemini-3-pro")
        let reported = ChatTabStrip.modelCaption(agent: "antigravity", configured: "gemini-3-pro",
                                                 reported: "claude-sonnet-4-6")
        XCTAssertEqual(captions([("antigravity", configured), ("antigravity", reported)]),
                       ["Antigravity Pro", "Antigravity Sonnet"])
    }

    func testCodexOnItsDefaultIsStillCodex() {
        XCTAssertEqual(captions([("codex", "default")]), ["Codex"])
    }

    func testProductionLabelFormGivesTheSameCaptions() {
        // Window code passes modelCaption output, already friendly.
        XCTAssertEqual(captions([("claude", "Opus 5.5"), ("codex", "GPT-5.1 Codex"), ("gemini", "Gemini 3 Pro")]),
                       ["Claude Opus", "Codex", "Gemini Pro"])
    }

    func testIdenticalCaptionsGetOrdinals() {
        XCTAssertEqual(captions([("claude", "claude-opus-5-5"), ("claude", "claude-opus-4-1"), ("claude", "claude-sonnet-5-5")]),
                       ["Claude Opus", "Claude Opus 2", "Claude Sonnet"])
        XCTAssertEqual(captions([("local", "qwen2.5:14b"), ("local", "qwen3:14b")]), ["Qwen", "Qwen 2"])
    }

    func testLocalIdsDropVersionAndSize() {
        XCTAssertEqual(ChatTabShortLabel.prettyLocalModel("llama3.1:8b"), "Llama")
        XCTAssertEqual(ChatTabShortLabel.prettyLocalModel("deepseek-coder-v2:16b"), "Deepseek Coder")
        XCTAssertEqual(ChatTabShortLabel.prettyLocalModel("qwen2.5:14b"), "Qwen")
        XCTAssertEqual(ChatTabShortLabel.prettyLocalModel("qwen2.5_7b-instruct:latest"), "Qwen Instruct")
        XCTAssertEqual(ChatTabShortLabel.prettyLocalModel("gpt-oss:20b"), "Gpt Oss")
        XCTAssertEqual(ChatTabShortLabel.prettyLocalModel("deepseek-r1:8b"), "Deepseek R1", "a name with a digit stays")
    }

    func testLongLocalCaptionDropsTheTailNotTheFamily() {
        let caption = captions([("local", "deepseek-coder-v2:16b")])[0]
        XCTAssertEqual(caption, "Deepseek Coder")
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
