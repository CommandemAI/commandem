import AppKit

/// The chat options menu keeps a short root and moves detail into submenus.
/// These helpers let a test look through a submenu without flattening away the
/// structure it asserts: use `allItems` for "is this action reachable" and
/// `submenu(_:)` for "is it under the right parent".
extension NSMenu {
    /// Every item, depth first, including the contents of nested submenus.
    var allItems: [NSMenuItem] {
        items.flatMap { [$0] + ($0.submenu?.allItems ?? []) }
    }

    /// The submenu of the root row whose title starts with `prefix`.
    func submenu(_ prefix: String) -> NSMenu? {
        items.first { $0.submenu != nil && $0.title.hasPrefix(prefix) }?.submenu
    }
}

extension NSMenu {
    /// What a user choosing a model sees: the root rows under the
    /// "Model (this chat)" header, then the rows of its "Pinned versions" or
    /// "More models" submenu, in order.
    func modelGroup() -> [NSMenuItem] {
        guard let start = items.firstIndex(where: { $0.isSectionHeader && $0.title == "Model (this chat)" }) else { return [] }
        let rootRows = Array(items.dropFirst(start + 1).prefix { !$0.isSeparatorItem })
        let nested = rootRows.filter { ["Pinned versions", "More models"].contains($0.title) }
            .flatMap { $0.submenu?.items ?? [] }
        return rootRows.filter { $0.submenu == nil } + nested
    }
}
