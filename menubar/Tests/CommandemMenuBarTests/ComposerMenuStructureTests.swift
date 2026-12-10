import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The restructured chat options menu: a short root, with detail in submenus.
/// Owner-approved redesign 2026-11-29 (Mission "Chat options menu redesign").
@MainActor
final class ComposerMenuStructureTests: XCTestCase {
    private let inventory = ComposerMenuInventoryTests()

    private func withClaudeCatalog(_ body: () throws -> Void) rethrows {
        let state = ClaudeModelCatalog.shared, saved = state.snapshotForTesting()
        state.resetForTesting(directory: nil)
        defer { state.restoreForTesting(saved) }
        let ids = ["claude-fable-5-2", "claude-fable-5-1", "claude-opus-4-1-20250805", "claude-opus-4-5",
                   "claude-sonnet-4-5", "claude-sonnet-4-5-20250929", "claude-haiku-4-5", "claude-3-7-sonnet-20250219",
                   "owned-unknown-model"]
        _ = state.accept(Data((#"{"catalog":["# + ids.map { #"{"id":"\#($0)"}"# }.joined(separator: ",") + "]}").utf8))
        try body()
    }

    /// The model block of the root: everything between its header and the next rule.
    private func modelRows(_ items: [DeferredMenu.Item]) -> [DeferredMenu.Item] {
        Array(items.dropFirst().prefix { !$0.isSeparator })
    }

    private func titles(_ items: [DeferredMenu.Item]) -> [String] { items.map(\.title) }

    func testClaudeRootStaysShortWithAFullCatalog() {
        withClaudeCatalog {
            let items = ComposerProviderPill.menuItems(inventory.context(agent: "claude"))
            XCTAssertLessThanOrEqual(items.count, 20, "root rows: \(titles(items))")
            XCTAssertEqual(items.first?.title, "Model (this chat)")
            XCTAssertTrue(items.first?.isHeader == true)
            for expected in ["Effort: High", "Agent: Claude", "Account: default", "Access: "] {
                XCTAssertNotNil(items.first { $0.title.hasPrefix(expected) && $0.submenu != nil }, "\(expected) is a submenu row")
            }
            XCTAssertNotNil(items.first { $0.title == "Pinned versions" && $0.submenu != nil })
            XCTAssertLessThanOrEqual(modelRows(items).count, 7, "default, four latest, at most one selected, Pinned versions")
            for tail in ["Continue this conversation with…", "Auto-continue settings"] {
                XCTAssertNotNil(items.first { $0.title == tail && $0.submenu != nil }, tail)
            }
            XCTAssertNotNil(items.first { $0.title == "Auto-continue" })
            XCTAssertNotNil(items.first { $0.title == "Resume after limit (this tab)" })
            XCTAssertNil(items.first { $0.title == "Show thinking updates" }, "display prefs live in the / menu")
            // Pinned rows are not on the root while the selection is a latest alias.
            XCTAssertNil(items.first { $0.title.contains("(pinned") })
        }
    }

    func testPinnedVersionsHoldFamiliesUnknownIdsAndTheEntryCommand() throws {
        try withClaudeCatalog {
            let items = ComposerProviderPill.menuItems(inventory.context(agent: "claude"))
            let pinned = try XCTUnwrap(items.first { $0.title == "Pinned versions" }?.submenu)
            let headers = pinned.filter(\.isHeader).map(\.title)
            XCTAssertEqual(headers, ["Fable", "Opus", "Sonnet", "Haiku", "Other IDs"])
            XCTAssertNotNil(pinned.first { $0.title == "owned-unknown-model" })
            XCTAssertEqual(pinned.last { $0.action != nil }?.title, "Other model…")
        }
    }

    func testASelectedPinnedModelStaysVisibleAndCheckedOnTheRoot() throws {
        try withClaudeCatalog {
            for selected in ["claude-opus-4-1-20250805", "owned-unknown-model"] {
                let items = ComposerProviderPill.menuItems(inventory.context(agent: "claude", model: selected))
                let rootChecked = modelRows(items).filter { $0.checked && $0.submenu == nil }
                XCTAssertEqual(rootChecked.count, 1, "exactly one checked model row on the root for \(selected)")
                let row = try XCTUnwrap(rootChecked.first)
                XCTAssertTrue(row.title.contains("Opus 4.1") || row.title == selected, row.title)
                XCTAssertLessThanOrEqual(items.count, 20)
            }
            let alias = ComposerProviderPill.menuItems(inventory.context(agent: "claude", model: "sonnet"))
            XCTAssertEqual(modelRows(alias).filter { $0.checked && $0.submenu == nil }.map(\.title), ["Sonnet (latest)"])
        }
    }

    private func gemini(models: Int, selected: String = "default") -> [DeferredMenu.Item] {
        var config = AgentModelCatalogConfig()
        var provider = AgentModelCatalogConfig.Provider()
        provider.customModels = (1...models).map { "owned-model-\($0)" }
        config.providers["gemini"] = provider
        var c = inventory.context(agent: "gemini", model: selected)
        c.preferencesRaw = AgentModelPreferences.encode(config)
        return ComposerProviderPill.menuItems(c)
    }

    func testOtherAgentsShowTheFirstEightModelsThenMoreModels() throws {
        let items = gemini(models: 12)
        let flat = items.prefix { !$0.isSeparator }.dropFirst().filter { $0.submenu == nil }
        XCTAssertEqual(flat.count, ComposerProviderPill.flatModelCap, titles(Array(flat)).description)
        let more = try XCTUnwrap(items.first { $0.title == "More models" }?.submenu)
        let moreModels = more.filter { $0.action != nil && $0.title.hasPrefix("owned-model-") }
        XCTAssertGreaterThan(moreModels.count, 0)
        XCTAssertNotNil(more.first { $0.title == "Other model…" })
        XCTAssertNotNil(more.first { $0.title == "Refresh models" })
        // Every model is still reachable, exactly once.
        let all = (Array(flat) + more).filter { $0.title.hasPrefix("owned-model-") }.map(\.title)
        XCTAssertEqual(Set(all).count, 12)
        XCTAssertEqual(all.count, 12)
    }

    func testTheSelectedModelNeverHidesBehindMoreModels() throws {
        let items = gemini(models: 12, selected: "owned-model-12")
        let checked = modelRows(items).filter { $0.checked && $0.submenu == nil }
        XCTAssertEqual(checked.map(\.title), ["owned-model-12"], "the current choice stays on the root")
    }

    func testFewModelsStillGetMoreModelsForTheEntryCommand() throws {
        let items = gemini(models: 2)
        let more = try XCTUnwrap(items.first { $0.title == "More models" }?.submenu)
        XCTAssertEqual(more.filter { $0.action != nil }.map(\.title).first, "Other model…")
    }

    func testEffortHasAKeyboardReachablePathBesideTheSlider() throws {
        var effort = "high"
        var c = inventory.context(agent: "claude")
        c.effort = Binding(get: { effort }, set: { effort = $0 })
        c.liveAgent = { "claude" }; c.liveModel = { "default" }; c.liveAccount = { "default" }
        let items = withClaudeCatalogReturning { ComposerProviderPill.menuItems(c) }
        let submenu = try XCTUnwrap(items.first { $0.title == "Effort: High" }?.submenu)
        XCTAssertNotNil(submenu.first { $0.customView != nil }, "the slider remains for pointer users")
        let radios = submenu.filter { $0.action != nil && $0.customView == nil }
        XCTAssertEqual(radios.map(\.title).first, "Provider default")
        XCTAssertEqual(radios.filter(\.checked).map(\.title), ["High"])
        try XCTUnwrap(radios.first { $0.title == "Low" }?.action)()
        XCTAssertEqual(effort, "low", "a plain menu action changes effort; no pointer needed")
    }

    private func withClaudeCatalogReturning<T>(_ body: () -> T) -> T {
        var result: T?
        withClaudeCatalog { result = body() }
        return result!
    }

    func testAgentSubmenuListsPreviewsUnderTheirOwnHeader() throws {
        let items = ComposerProviderPill.menuItems(inventory.context(agent: "claude"))
        let agents = try XCTUnwrap(items.first { $0.title == "Agent: Claude" }?.submenu)
        let index = try XCTUnwrap(agents.firstIndex { $0.isHeader && $0.title == "Previews" })
        let after = agents.dropFirst(index + 1).prefix { !$0.isSeparator }.map(\.title)
        // Owner, 2026-12-10: Grok is no longer a preview agent, so it sits
        // with the supported agents; only the ACP presets stay under Previews.
        XCTAssertFalse(after.contains("Grok Build"))
        XCTAssertTrue(after.contains { $0.contains("(ACP, preview)") })
        let before = agents.prefix(index).map(\.title)
        XCTAssertTrue(before.contains("Codex") && before.contains("Gemini") && before.contains("Grok Build"))
        XCTAssertNotNil(agents.first { $0.title == "Show all agents" })
        XCTAssertNotNil(agents.first { $0.title == "Claude" }?.subtitle, "agent rows keep their subtitles")
    }

    func testAccessSubmenuKeepsGeminiCaptions() throws {
        let items = ComposerProviderPill.menuItems(inventory.context(agent: "gemini"))
        let access = try XCTUnwrap(items.first { $0.title.hasPrefix("Access:") }?.submenu)
        XCTAssertTrue(access.contains { $0.customView != nil && $0.disabled },
                      "Gemini's access captions stay beside the modes they describe")
        XCTAssertNil(access.first { $0.title.hasPrefix("Access:") }, "the submenu does not repeat its own title")
    }
}
