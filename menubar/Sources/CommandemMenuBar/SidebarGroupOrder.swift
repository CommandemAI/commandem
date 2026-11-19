import SwiftUI

/// Owner-chosen order of sidebar sections in the (owner request) and (owner request)
/// groupings. The stored value is a newline-separated list of names, one
/// preference per mode, written only when the owner reorders (the same
/// full-snapshot convention as the project tab bar's `TabLayoutPrefs`).
///
/// Rules (pure, unit-tested):
/// - listed names come first, in the stored order;
/// - unlisted names follow alphabetically, so a new group lands at the end;
/// - the fallback section ("Ungrouped" / "Untagged") is always last and is
///   never listed, moved or dropped onto except as the "move to end" target;
/// - a stored name that no longer exists is ignored when ordering and
///   dropped from the next written snapshot.
enum SidebarGroupOrder {
    enum Mode: String {
        case groups, tags

        /// The preference key holding this mode's order.
        var key: String { "commandem.sidebarOrder." + rawValue }
        /// The section that always sorts last in this mode.
        var fallbackName: String { self == .groups ? "Ungrouped" : "Untagged" }
    }

    static func parse(_ raw: String) -> [String] {
        raw.split(separator: "\n").map(String.init).filter { !$0.isEmpty }
    }

    static func serialize(_ names: [String]) -> String { names.joined(separator: "\n") }

    /// Sorts `items` by stored order, then alphabetically, fallback last.
    static func ordered<T>(_ items: [T], name: (T) -> String,
                           stored: [String], fallback: String) -> [T] {
        let rank = Dictionary(stored.enumerated().map { ($1, $0) }, uniquingKeysWith: { a, _ in a })
        return items.sorted { a, b in
            let na = name(a), nb = name(b)
            if na == fallback { return false }
            if nb == fallback { return true }
            switch (rank[na], rank[nb]) {
            case let (x?, y?): return x < y
            case (_?, nil): return true
            case (nil, _?): return false
            default: return na.localizedCaseInsensitiveCompare(nb) == .orderedAscending
            }
        }
    }

    /// The full order to store after the owner moves `name` by `delta` steps
    /// among `displayed` (names in current on-screen order). nil = no change.
    static func moving(_ name: String, by delta: Int, displayed: [String],
                       fallback: String) -> [String]? {
        var order = displayed.filter { $0 != fallback }
        guard let i = order.firstIndex(of: name) else { return nil }
        let to = i + delta
        guard to >= 0, to < order.count else { return nil }
        order.swapAt(i, to)
        return order
    }

    /// The full order after dropping `name` immediately before `target`
    /// (nil or the fallback = move to the end). nil = no change.
    static func reordering(_ name: String, before target: String?, displayed: [String],
                           fallback: String) -> [String]? {
        guard name != fallback, name != target else { return nil }
        var order = displayed.filter { $0 != fallback }
        guard let from = order.firstIndex(of: name) else { return nil }
        order.remove(at: from)
        if let target, target != fallback, let idx = order.firstIndex(of: target) {
            order.insert(name, at: idx)
        } else {
            order.append(name)
        }
        return order
    }

    /// Drag payload text. The mode is part of it so a Tags header cannot be
    /// dropped on a Groups header.
    static func payload(mode: Mode, name: String) -> String {
        "commandem-sidebar-section:\(mode.rawValue):\(name)"
    }

    static func name(fromPayload text: String, mode: Mode) -> String? {
        let prefix = "commandem-sidebar-section:\(mode.rawValue):"
        guard text.hasPrefix(prefix) else { return nil }
        let n = String(text.dropFirst(prefix.count))
        return n.isEmpty ? nil : n
    }
}

/// A group/tag section header with a drag handle and a Move menu. Rendering
/// only: the window supplies the actions and owns the preference write.
struct SidebarGroupHeader: View {
    let title: String
    let mode: SidebarGroupOrder.Mode
    /// False for the fallback section: no handle, no menu, but still a drop
    /// target meaning "move to the end".
    let movable: Bool
    let canMoveUp: Bool
    let canMoveDown: Bool
    let hasStoredOrder: Bool
    var onMove: (Int) -> Void = { _ in }
    var onDrop: (String) -> Bool = { _ in false }
    var onReset: () -> Void = {}

    var body: some View {
        HStack(spacing: 4) {
            Text(title)
            Spacer(minLength: 0)
            if movable {
                Image(systemName: "line.3.horizontal")
                    .font(.system(size: 9, weight: .semibold))
                    .foregroundStyle(.tertiary)
                    .frame(width: 18, height: 14)
                    .contentShape(Rectangle())
                    .help("Drag to reorder")
                    .accessibilityLabel("Reorder \(title)")
                    .draggable(SidebarGroupOrder.payload(mode: mode, name: title))
            }
        }
        .contentShape(Rectangle())
        .dropDestination(for: String.self) { items, _ in
            guard let text = items.first,
                  let dragged = SidebarGroupOrder.name(fromPayload: text, mode: mode) else { return false }
            return onDrop(dragged)
        }
        .contextMenu {
            if movable {
                Button("Move group up") { onMove(-1) }.disabled(!canMoveUp)
                Button("Move group down") { onMove(1) }.disabled(!canMoveDown)
            }
            Button("Reset to alphabetical") { onReset() }.disabled(!hasStoredOrder)
        }
    }
}
