import XCTest
@testable import CommandemMenuBar

/// The Swift agent display table mirrors the Go catalog through
/// contract/agent_display.json (asserted on the Go side by
/// TestDisplayFixtureMatchesCatalog), and the agent pickers filter on cached
/// install evidence without ever hiding the agent a tab is using.
final class AgentDisplayTests: XCTestCase {
    private struct Fixture: Decodable {
        struct Row: Decodable { let id: String; let label: String; let summary: String }
        let agents: [Row]
    }

    private func fixture() throws -> Fixture {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("contract/agent_display.json")
        return try JSONDecoder().decode(Fixture.self, from: Data(contentsOf: url))
    }

    func testDisplayTableMatchesGoCatalogFixture() throws {
        let rows = Dictionary(uniqueKeysWithValues: try fixture().agents.map { ($0.id, $0) })
        for (id, entry) in AgentDisplay.table {
            let row = try XCTUnwrap(rows[id], "\(id) missing from the Go catalog fixture")
            XCTAssertEqual(entry.label, row.label, id)
            XCTAssertEqual(entry.summary, row.summary, id)
        }
        for id in ChatAgentPrefs.builtIn {
            XCTAssertNotNil(AgentDisplay.table[id], "\(id) has no display entry")
        }
    }

    func testGeminiCLIAndAntigravityAreDistinguishable() {
        XCTAssertEqual(ChatAgentPrefs.label("gemini"), "Gemini")
        XCTAssertEqual(ChatAgentPrefs.label("antigravity"), "Antigravity")
        XCTAssertEqual(ChatAgentPrefs.label("claude"), "Claude")
        XCTAssertEqual(ChatAgentPrefs.label("api:acme"), "acme API")
        XCTAssertEqual(ChatAgentPrefs.label("somethingnew"), "Somethingnew")
        XCTAssertNotEqual(AgentDisplay.summary(for: "gemini"), AgentDisplay.summary(for: "antigravity"))
    }

    func testPickerHidesMissingAgentsByDefault() {
        let installed: (String) -> Bool? = { ["claude": true, "codex": true, "gemini": false, "antigravity": false][$0] }
        let all = ["claude", "codex", "gemini", "antigravity", "local"]
        XCTAssertEqual(AgentPickerMenu.visible(all, selected: "claude", showAll: false, installed: installed),
                       ["claude", "codex", "local"], "unknown (local) fails open")
    }

    func testCurrentAgentIsAlwaysShownEvenWhenMissing() {
        let installed: (String) -> Bool? = { $0 == "gemini" ? false : true }
        let shown = AgentPickerMenu.visible(["claude", "gemini"], selected: "gemini", showAll: false, installed: installed)
        XCTAssertEqual(shown, ["claude", "gemini"])
        XCTAssertEqual(AgentPickerMenu.subtitle(for: "gemini", installed: false)?.hasPrefix("Not installed."), true)
    }

    func testShowAllRevealsEverything() {
        let installed: (String) -> Bool? = { _ in false }
        let all = ["claude", "codex", "gemini"]
        XCTAssertEqual(AgentPickerMenu.visible(all, selected: "claude", showAll: true, installed: installed), all)
        XCTAssertEqual(AgentPickerMenu.visible(all, selected: "claude", showAll: false, installed: installed), ["claude"])
    }

    func testUnknownEvidenceNeverHides() {
        let all = ["claude", "codex", "gemini"]
        XCTAssertEqual(AgentPickerMenu.visible(all, selected: "claude", showAll: false, installed: { _ in nil }), all)
    }

    func testMenuRowsCarrySubtitlesAndTheToggle() {
        let installed: (String) -> Bool? = { $0 == "gemini" ? false : true }
        let rows = AgentPickerMenu.items(preferencesRaw: "", selected: "claude", showAll: false,
                                         installed: installed) { _ in }
        let titles = rows.filter { !$0.isSeparator }.map(\.title)
        XCTAssertFalse(titles.contains("Gemini"), "missing agent hidden by default")
        XCTAssertEqual(titles.last, "Show all agents")
        XCTAssertEqual(rows.first { $0.title == "Antigravity" }?.subtitle, AgentDisplay.summary(for: "antigravity"))

        let all = AgentPickerMenu.items(preferencesRaw: "", selected: "claude", showAll: true,
                                        installed: installed) { _ in }
        let gemini = all.first { $0.title == "Gemini" }
        XCTAssertEqual(gemini?.subtitle?.hasPrefix("Not installed."), true)
        XCTAssertEqual(all.last?.checked, true)
    }

    func testNoToggleWhenNothingIsMissing() {
        let rows = AgentPickerMenu.items(preferencesRaw: "", selected: "claude", showAll: false,
                                         installed: { _ in true }) { _ in }
        XCTAssertFalse(rows.contains { $0.title == "Show all agents" })
    }

    func testInstallReportParsing() {
        let json = #"{"schema_version":1,"agents":[{"id":"claude","installed":true},{"id":"gemini","installed":false}]}"#
        XCTAssertEqual(AgentInstallCache.parse(json), ["claude": true, "gemini": false])
        XCTAssertNil(AgentInstallCache.parse("not json"))
        XCTAssertNil(AgentInstallCache.parse(#"{"agents":[]}"#))
    }

    func testShowAllPreferenceRoundTrips() {
        let before = AgentPickerPrefs.showAll
        defer { AgentPickerPrefs.setShowAll(before) }
        AgentPickerPrefs.setShowAll(true)
        XCTAssertTrue(AgentPickerPrefs.showAll)
        XCTAssertTrue(SettingsWindowView.resettableKeys.contains(AgentPickerPrefs.showAllKey))
    }

    // MARK: ACP preset agents (Mission 1138)

    func testACPPresetsAreFirstClassWithHonestLabels() {
        XCTAssertEqual(ChatAgentPrefs.label("acp:copilot"), "Copilot CLI (ACP, preview)")
        XCTAssertEqual(ChatAgentPrefs.label("acp:opencode"), "OpenCode (ACP, preview)")
        XCTAssertEqual(ChatAgentPrefs.label("acp:cursor"), "Cursor CLI (ACP, preview)")
        for id in ACPPresetAgents.ids {
            XCTAssertTrue(ChatAgentPrefs.all.contains(id), "\(id) is not selectable")
            XCTAssertFalse(ChatAgentPrefs.builtIn.contains(id), "\(id) must not join the built-in set")
            XCTAssertFalse(ACPPresetAgents.label(for: id)!.contains("\u{2014}"))
        }
    }

    func testInstalledSetupReportShowsEveryACPPresetWithoutShowAll() throws {
        let cache = AgentInstallCache()
        let report = #"{"agents":[{"id":"copilot","installed":true},{"id":"opencode","installed":true},{"id":"cursor","installed":true}]}"#
        cache.replace(try XCTUnwrap(AgentInstallCache.parse(report)))
        let rows = AgentPickerMenu.items(preferencesRaw: nil, selected: "claude", showAll: false,
                                         installed: cache.isInstalled) { _ in }
        for preset in ACPPresetAgents.all {
            let row = try XCTUnwrap(rows.first { $0.title == preset.label })
            XCTAssertFalse(row.subtitle?.hasPrefix("Not installed.") ?? true)
        }
    }

    func testACPPresetInstallComesFromTheSetupRowNotTheChatID() {
        // `setup agents` keys the row "cursor"; the chat id is "acp:cursor".
        let cache: (String) -> Bool? = { ["cursor": true, "copilot": false][$0] }
        XCTAssertEqual(ACPPresetAgents.installed("acp:cursor", cache: cache), true)
        XCTAssertEqual(ACPPresetAgents.installed("acp:copilot", cache: cache), false)
        XCTAssertNil(ACPPresetAgents.installed("acp:opencode", cache: cache))
        XCTAssertEqual(ACPPresetAgents.installed("claude", cache: { _ in true }), true)

        let rows = AgentPickerMenu.items(preferencesRaw: "", selected: "claude", showAll: true,
                                         installed: { ACPPresetAgents.installed($0, cache: cache) }) { _ in }
        XCTAssertEqual(rows.first { $0.title == "Copilot CLI (ACP, preview)" }?.subtitle?.hasPrefix("Not installed."), true)
        XCTAssertEqual(rows.first { $0.title == "Cursor CLI (ACP, preview)" }?.subtitle?.hasPrefix("Not installed."), false)
        let hidden = AgentPickerMenu.items(preferencesRaw: "", selected: "claude", showAll: false,
                                           installed: { ACPPresetAgents.installed($0, cache: cache) }) { _ in }
        XCTAssertFalse(hidden.contains { $0.title == "Copilot CLI (ACP, preview)" })
        XCTAssertTrue(hidden.contains { $0.title == "Cursor CLI (ACP, preview)" })
    }

    func testRegisteredProfilesParse() {
        XCTAssertEqual(ACPPresetAgents.registeredNames(#"{"agents":[{"name":"copilot"},{"name":"mine"}]}"#), ["copilot", "mine"])
        XCTAssertEqual(ACPPresetAgents.registeredNames(#"{"agents":[]}"#), [])
        XCTAssertNil(ACPPresetAgents.registeredNames("nope"))
    }

    // MARK: ACP agents launch with the chosen autonomy tier (Mission 1138)

    @MainActor func testACPPresetsAttachTheWatchedApprovalChannel() {
        for agent in ACPPresetAgents.ids + ["grok"] {
            for mode in ["default", "bypassPermissions"] {
                let args = CommandemChat.launchArguments(project: "Fixture", mode: mode,
                    resume: nil, fork: false, model: "default", effort: "default", agent: agent,
                    autonomy: "full")
                XCTAssertTrue(args.dropLast().contains("--approve"), "\(agent) \(mode)")
                XCTAssertEqual(args.last, "Fixture")
            }
        }
        let plan = CommandemChat.launchArguments(project: "Fixture", mode: "plan",
            resume: nil, fork: false, model: "default", effort: "default", agent: "acp:copilot")
        XCTAssertFalse(plan.contains("--approve"))
    }

    @MainActor func testACPAgentsLaunchWithTheSelectedAutonomyTier() {
        for agent in ACPPresetAgents.ids + ["acp:mycli"] {
            XCTAssertEqual(CommandemChat.launchAutonomy(agent: agent, configured: "full"), "full", agent)
            XCTAssertEqual(CommandemChat.launchAutonomy(agent: agent, configured: "standard"), "standard", agent)
            XCTAssertEqual(CommandemChat.launchAutonomy(agent: agent, configured: "guarded"), "guarded", agent)
            XCTAssertTrue(ChatAutonomyPrefs.isTierAgent(agent), "the picker must offer Full for \(agent)")
            XCTAssertEqual(AgentAutonomyChoice.fullAccess.mapping(for: agent),
                           .init(mode: "bypassPermissions", autonomy: "full"), agent)
        }
        // An agent that never honored a tier still gets none (grok and muse joined the tiers on main).
        XCTAssertNil(CommandemChat.launchAutonomy(agent: "antigravity", configured: "full"))
    }
}
