import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Mission "Model picker: unique labels for Claude aliases and pinned versions".
/// Covers the root rows, the selected-model shortcut, other-account rows and
/// literal IDs. No two selectable entries anywhere in the Claude model picker (root and the
/// Pinned versions submenu) may share a label. Needs no window.
@MainActor
final class ClaudeModelPickerUniqueLabelsTests: XCTestCase {
    private func selectable(_ items: [DeferredMenu.Item]) -> [String] {
        items.flatMap { item -> [String] in
            if item.isSeparator || item.isHeader { return [] }
            if let sub = item.submenu { return selectable(sub) }
            return item.action != nil && !item.disabled ? [item.title] : []
        }
    }

    private func titles(selected: String) -> [String] {
        let state = ClaudeModelCatalog.shared, saved = state.snapshotForTesting()
        state.resetForTesting(directory: nil)
        defer { state.restoreForTesting(saved) }
        _ = state.accept(Data(#"{"catalog":[{"id":"claude-opus-4-1-20250805"},{"id":"claude-sonnet-4-5"}],"alias_targets":{"sonnet":{"id":"claude-sonnet-4-5","name":"Sonnet 4.5"},"opus":{"id":"claude-opus-4-1-20250805","name":"Opus 4.1"}}}"#.utf8))
        var c = ComposerProviderPill.MenuContext(agent: "claude", model: selected, account: "default", preferencesRaw: "")
        c.installed = { _ in true }
        c.showAllAgents = true
        c.supportsCustomModel = true
        return selectable(ComposerProviderPill.menuItems(c))
    }

    func testNoTwoPickerEntriesShareALabel() {
        for selected in ["default", "sonnet", "opus", "claude-sonnet-4-5", "claude-opus-4-1-20250805"] {
            let all = titles(selected: selected)
            let dupes = Dictionary(grouping: all, by: { $0 }).filter { $0.value.count > 1 }.keys.sorted()
            XCTAssertTrue(dupes.isEmpty, "selected=\(selected): duplicate picker labels \(dupes)")
        }
    }

    /// The selected pinned model is also offered only by another account: the
    /// shortcut row and the Pinned versions row must still differ.
    func testSelectedModelFromAnotherAccountKeepsDistinctLabels() {
        let state = ClaudeModelCatalog.shared, saved = state.snapshotForTesting()
        state.resetForTesting(directory: nil); defer { state.restoreForTesting(saved) }
        _ = state.accept(Data(#"{"catalog":[{"id":"claude-opus-4-1-20250805"}]}"#.utf8))
        _ = state.accept(Data(#"{"catalog":[{"id":"claude-sonnet-4-5"}]}"#.utf8), account: "other")
        var c = ComposerProviderPill.MenuContext(agent: "claude", model: "claude-sonnet-4-5", account: "default", preferencesRaw: "")
        c.installed = { _ in true }; c.showAllAgents = true; c.supportsCustomModel = true
        let all = selectable(ComposerProviderPill.menuItems(c))
        let dupes = Dictionary(grouping: all, by: { $0 }).filter { $0.value.count > 1 }.keys.sorted()
        XCTAssertTrue(dupes.isEmpty, "duplicate picker labels \(dupes) in \(all)")
    }

    func testSelectedCustomIDStaysUniqueAcrossRootAndSubmenu() {
        let all = titles(selected: "owned-custom-model")
        let dupes = Dictionary(grouping: all, by: { $0 }).filter { $0.value.count > 1 }.keys.sorted()
        XCTAssertTrue(dupes.isEmpty, "duplicate picker labels \(dupes)")
    }
}
