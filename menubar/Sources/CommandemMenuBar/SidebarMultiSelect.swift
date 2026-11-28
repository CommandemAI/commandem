import AppKit
import SwiftUI

/// Pure logic for sidebar Cmd-click / Shift-click selection (m-8879fbac).
/// The window owns the state (`bulkSelected`); this decides what a click means,
/// which right-click menu applies, and how a bulk Remove reads and runs. No
/// defaults, no subprocess and no view code here, so tests stay hermetic.
enum SidebarMultiSelect {
    enum Click: Equatable { case plain, toggle, range }
    enum MenuScope: Equatable { case single, selection(Int) }

    /// Shift wins over Command (Finder extends with Cmd+Shift). Any other
    /// modifier is an ordinary click.
    static func click(flags: NSEvent.ModifierFlags) -> Click {
        if flags.contains(.shift) { return .range }
        if flags.contains(.command) { return .toggle }
        return .plain
    }

    /// Cmd-click. With nothing multi-selected yet, the project you are looking
    /// at joins first, so Cmd-clicking a second row yields two, not one.
    static func toggle(_ selection: Set<String>, name: String, current: String?) -> Set<String> {
        var s = selection
        if s.isEmpty, let current { s.insert(current) }
        if s.contains(name) { s.remove(name) } else { s.insert(name) }
        return s
    }

    /// Shift-click: everything between the anchor and the click, inclusive, in
    /// the order the sidebar paints. No usable anchor selects only the click
    /// (when it is visible).
    static func range(order: [String], anchor: String?, to name: String) -> Set<String> {
        guard let end = order.firstIndex(of: name) else { return [] }
        guard let anchor, let start = order.firstIndex(of: anchor) else { return [name] }
        return Set(order[min(start, end)...max(start, end)])
    }

    /// Which menu a right-click opens: the whole-selection menu only when the
    /// row is inside a selection of two or more.
    static func menuScope(row: String, selection: Set<String>) -> MenuScope {
        selection.count >= 2 && selection.contains(row) ? .selection(selection.count) : .single
    }

    /// Selected names in sidebar order, unknown names dropped.
    static func ordered(_ selection: Set<String>, in order: [String]) -> [String] {
        order.filter { selection.contains($0) }
    }

    // MARK: Copy

    static func removeTitle(count: Int) -> String {
        "Remove \(count) project\(count == 1 ? "" : "s") from commandem…"
    }

    static func removeConfirmTitle(names: [String]) -> String {
        "Remove \(names.count) project\(names.count == 1 ? "" : "s") from commandem?"
    }

    static let confirmListCap = 12

    static func removeConfirmBody(names: [String]) -> String {
        let shown = names.prefix(confirmListCap).joined(separator: "\n")
        let more = names.count > confirmListCap ? "\nand \(names.count - confirmListCap) more" : ""
        return shown + more
            + "\n\nDeletes each registry entry. The in-repo manifests are kept, so you can re-add them later. Won't stop any running job."
    }
}

/// Sequential bulk Remove. `remove` returns nil on success or a one-line
/// reason; the window supplies the real `commandem remove` call (off the main
/// thread via CommandemExec) so this stays testable.
enum BulkRemove {
    struct Summary: Equatable {
        var removed: [String]
        var failed: [(name: String, reason: String)]

        static func == (a: Summary, b: Summary) -> Bool {
            a.removed == b.removed && a.failed.map(\.name) == b.failed.map(\.name)
                && a.failed.map(\.reason) == b.failed.map(\.reason)
        }

        var message: String {
            let total = removed.count + failed.count
            let list = failed.map { "\($0.name) (\($0.reason))" }.joined(separator: ", ")
            if failed.isEmpty {
                return removed.count == 1 ? "Removed \(removed[0])" : "Removed \(removed.count) projects"
            }
            if removed.isEmpty { return "Remove failed for \(total): \(list)" }
            return "Removed \(removed.count) of \(total). Failed: \(list)"
        }
    }

    static func run(names: [String], remove: (String) async -> String?) async -> Summary {
        var out = Summary(removed: [], failed: [])
        for n in names {
            if let reason = await remove(n) { out.failed.append((n, reason)) } else { out.removed.append(n) }
        }
        return out
    }
}

/// The single confirmation for a bulk Remove (destructive: prompt once).
@MainActor
enum BulkRemovePrompt {
    static func confirm(names: [String]) -> Bool {
        let a = NSAlert()
        a.messageText = SidebarMultiSelect.removeConfirmTitle(names: names)
        a.informativeText = SidebarMultiSelect.removeConfirmBody(names: names)
        a.alertStyle = .warning
        let remove = a.addButton(withTitle: "Remove")
        remove.hasDestructiveAction = true
        a.addButton(withTitle: "Cancel")
        return a.runModal() == .alertFirstButtonReturn
    }
}

/// Tint behind a row that is part of a 2+ multi-selection.
struct SidebarMultiSelectTint: View {
    let on: Bool
    var body: some View {
        RoundedRectangle(cornerRadius: 6).fill(on ? Color.accentColor.opacity(0.28) : Color.clear)
    }
}
