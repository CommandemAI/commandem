import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Mission "Model picker: unique labels for Claude aliases and pinned versions".
/// No two selectable entries anywhere in the Claude model picker (root and the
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
}
