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
/// - a stored name whose group no longer exists at all is ignored when
///   ordering and dropped from the next written snapshot;
/// - a group merely hidden (by search or a filter) keeps its slot: a move
///   among the visible groups is merged into the full order.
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

    /// Merges a new order of the VISIBLE names into the full order of every
    /// existing group (stored order applied): each visible name takes the
    /// next visible slot, every hidden name keeps its slot.
    static func merged(visible newVisible: [String], existing: [String],
                       stored: [String], fallback: String) -> [String] {
        let full = ordered(existing.filter { $0 != fallback }, name: { $0 },
                           stored: stored, fallback: fallback)
        let slots = Set(full)
        var it = newVisible.filter { slots.contains($0) }.makeIterator()
        let visibleSet = Set(newVisible)
        return full.map { visibleSet.contains($0) ? (it.next() ?? $0) : $0 }
    }

    /// The full order to store after the owner moves `name` by `delta` steps
    /// among `displayed` (names in current on-screen order). nil = no change.
    /// `existing`/`stored` (every group that exists, and the stored order)
    /// let hidden groups keep their slots; omitted, all are assumed visible.
    static func moving(_ name: String, by delta: Int, displayed: [String],
                       fallback: String, existing: [String]? = nil,
                       stored: [String] = []) -> [String]? {
        var order = displayed.filter { $0 != fallback }
        guard let i = order.firstIndex(of: name) else { return nil }
        let to = i + delta
        guard to >= 0, to < order.count else { return nil }
        order.swapAt(i, to)
        return merged(visible: order, existing: existing ?? displayed, stored: stored, fallback: fallback)
    }

    /// The full order after dropping `name` immediately before `target`
    /// (nil or the fallback = move to the end). nil = no change.
    static func reordering(_ name: String, before target: String?, displayed: [String],
                           fallback: String, existing: [String]? = nil,
                           stored: [String] = []) -> [String]? {
        guard name != fallback, name != target else { return nil }
        var order = displayed.filter { $0 != fallback }
        guard let from = order.firstIndex(of: name) else { return nil }
        order.remove(at: from)
        if let target, target != fallback, let idx = order.firstIndex(of: target) {
            order.insert(name, at: idx)
        } else {
            order.append(name)
        }
        return merged(visible: order, existing: existing ?? displayed, stored: stored, fallback: fallback)
    }

    // MARK: Drag feedback (pure)

    /// Where a dragged group would land. `.end` means after the last movable
    /// group (the fallback section, when shown, stays below).
    enum Slot: Equatable {
        case before(String)
        case end
    }

    /// The insertion slot for a pointer over `group`: its header, or the upper
    /// half of its rows, lands before it; the lower half of its rows lands
    /// before the next group (or at the end). The fallback section always
    /// means the end.
    static func slot(over group: String, lowerHalf: Bool, displayed: [String],
                     fallback: String) -> Slot {
        if group == fallback { return .end }
        guard lowerHalf else { return .before(group) }
        let movable = displayed.filter { $0 != fallback }
        guard let i = movable.firstIndex(of: group), i + 1 < movable.count else { return .end }
        return .before(movable[i + 1])
    }

    /// Rows are not measured: a row in the first half of its group's rows is
    /// the upper half. A single row reads as the upper half.
    static func lowerHalf(rowIndex: Int, count: Int) -> Bool {
        count > 1 && rowIndex * 2 >= count
    }

    /// The same full order `reordering` writes, for a slot.
    static func reordering(_ name: String, slot: Slot, displayed: [String], fallback: String,
                           existing: [String]? = nil, stored: [String] = []) -> [String]? {
        let target: String?
        switch slot {
        case .before(let t): target = t
        case .end: target = nil
        }
        return reordering(name, before: target, displayed: displayed, fallback: fallback,
                          existing: existing, stored: stored)
    }

    /// True when dropping at `slot` would not change the order, so no
    /// insertion line is drawn for it.
    static func isNoOp(_ name: String, _ slot: Slot, displayed: [String], fallback: String) -> Bool {
        guard let result = reordering(name, slot: slot, displayed: displayed, fallback: fallback) else { return true }
        return result == displayed.filter { $0 != fallback }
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

/// Drag state shared by the group headers and the rows under them, so the
/// insertion line and the dimmed source can render without the window body
/// reading it. Nothing is persisted here: the order is written only on a drop.
@MainActor
final class SidebarGroupDragModel: ObservableObject {
    struct Dragged: Equatable {
        let mode: SidebarGroupOrder.Mode
        let name: String
    }
    @Published private(set) var dragging: Dragged?
    @Published private(set) var slot: SidebarGroupOrder.Slot?
    private var poll: Timer?
    private var idleTicks = 0
    private var stamp = 0

    func begin(mode: SidebarGroupOrder.Mode, name: String) {
        dragging = Dragged(mode: mode, name: name)
        slot = nil
        idleTicks = 0
        poll?.invalidate()
        // A drag that ends outside every target reports nothing to SwiftUI, so
        // the model watches the mouse button itself (a hardware-state read, no
        // blocking work) and clears after it has been up for two ticks.
        let t = Timer(timeInterval: 0.15, repeats: true) { [weak self] _ in
            Task { @MainActor in self?.tick() }
        }
        RunLoop.main.add(t, forMode: .common)
        poll = t
    }

    func accepts(mode: SidebarGroupOrder.Mode) -> Bool { dragging?.mode == mode }

    func hover(_ s: SidebarGroupOrder.Slot?) {
        stamp += 1
        if slot != s { slot = s }
    }

    /// The pointer left a target. Deferred briefly so moving between two
    /// adjacent targets (header to row) does not flicker the line off.
    func exited() {
        let mark = stamp
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.06) { [weak self] in
            guard let self, self.stamp == mark else { return }
            self.hover(nil)
        }
    }

    func cancel() {
        poll?.invalidate()
        poll = nil
        if dragging != nil { dragging = nil }
        if slot != nil { slot = nil }
    }

    private func tick() {
        if NSEvent.pressedMouseButtons & 1 == 0 {
            idleTicks += 1
            if idleTicks >= 2 { cancel() }
        } else {
            idleTicks = 0
        }
    }
}

/// Drops on a group header (`rowIndex` nil) or on one of the rows under it.
struct SidebarGroupDropDelegate: DropDelegate {
    let mode: SidebarGroupOrder.Mode
    let group: String
    let rowIndex: Int?
    let rowCount: Int
    let displayed: [String]
    let drag: SidebarGroupDragModel
    let onDrop: (String, SidebarGroupOrder.Slot) -> Bool

    private var slot: SidebarGroupOrder.Slot {
        SidebarGroupOrder.slot(
            over: group,
            lowerHalf: rowIndex.map { SidebarGroupOrder.lowerHalf(rowIndex: $0, count: rowCount) } ?? false,
            displayed: displayed, fallback: mode.fallbackName)
    }

    func validateDrop(info: DropInfo) -> Bool {
        MainActor.assumeIsolated { drag.accepts(mode: mode) }
    }

    func dropEntered(info: DropInfo) { update() }

    func dropUpdated(info: DropInfo) -> DropProposal? {
        update()
        return DropProposal(operation: .move)
    }

    func dropExited(info: DropInfo) {
        MainActor.assumeIsolated { drag.exited() }
    }

    func performDrop(info: DropInfo) -> Bool {
        MainActor.assumeIsolated {
            guard let d = drag.dragging, d.mode == mode else { return false }
            let s = slot
            drag.cancel()
            return onDrop(d.name, s)
        }
    }

    private func update() {
        MainActor.assumeIsolated {
            guard let d = drag.dragging, d.mode == mode else { return }
            let s = slot
            drag.hover(SidebarGroupOrder.isNoOp(d.name, s, displayed: displayed, fallback: mode.fallbackName) ? nil : s)
        }
    }
}

/// The accent line showing where the dragged group will land.
struct SidebarGroupInsertionLine: View {
    var body: some View {
        HStack(spacing: 0) {
            Circle().fill(Color.accentColor).frame(width: 6, height: 6)
            Rectangle().fill(Color.accentColor).frame(height: 2)
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

/// What the drag carries: the group's title in a small pill.
struct SidebarGroupDragPill: View {
    let title: String
    var body: some View {
        Text(title)
            .font(.caption.weight(.semibold))
            .foregroundStyle(.white)
            .padding(.horizontal, 10).padding(.vertical, 4)
            .background(Capsule().fill(Color.accentColor))
    }
}

/// The header's look, with no gestures: the title, the handle affordance, the
/// dimmed source state and the insertion line above it.
struct SidebarGroupHeaderChrome: View {
    let title: String
    let movable: Bool
    var dimmed = false
    var lineAbove = false

    var body: some View {
        HStack(spacing: 4) {
            Text(title)
            Spacer(minLength: 0)
            if movable {
                Image(systemName: "line.3.horizontal")
                    .font(.system(size: 9, weight: .semibold))
                    .foregroundStyle(.tertiary)
                    .frame(width: 18, height: 14)
                    .help("Drag to reorder")
                    .accessibilityLabel("Reorder \(title)")
            }
        }
        .opacity(dimmed ? 0.35 : 1)
        .contentShape(Rectangle())
        .overlay(alignment: .top) { if lineAbove { SidebarGroupInsertionLine() } }
    }
}

/// Makes the whole header the drag source (the handle stays the visual cue).
private struct SidebarGroupDragSource: ViewModifier {
    let enabled: Bool
    let mode: SidebarGroupOrder.Mode
    let title: String
    let drag: SidebarGroupDragModel

    func body(content: Content) -> some View {
        if enabled {
            content
                .onDrag {
                    drag.begin(mode: mode, name: title)
                    return NSItemProvider(object: SidebarGroupOrder.payload(mode: mode, name: title) as NSString)
                } preview: {
                    SidebarGroupDragPill(title: title)
                }
                .onHover { inside in
                    if inside { NSCursor.openHand.push() } else { NSCursor.pop() }
                }
        } else {
            content
        }
    }
}

/// A group/tag section header: the whole header drags, with a Move menu.
/// Rendering only: the window supplies the actions and owns the preference
/// write, which happens on the drop.
struct SidebarGroupHeader: View {
    let title: String
    let mode: SidebarGroupOrder.Mode
    /// False for the fallback section: no handle, no menu, but still a drop
    /// target meaning "move to the end".
    let movable: Bool
    let canMoveUp: Bool
    let canMoveDown: Bool
    let hasStoredOrder: Bool
    let displayed: [String]
    @ObservedObject var drag: SidebarGroupDragModel
    var onMove: (Int) -> Void = { _ in }
    var onDrop: (String, SidebarGroupOrder.Slot) -> Bool = { _, _ in false }
    var onReset: () -> Void = {}

    var body: some View {
        let isSource = drag.dragging == SidebarGroupDragModel.Dragged(mode: mode, name: title)
        let line = drag.dragging?.mode == mode
            && (drag.slot == .before(title) || (!movable && drag.slot == .end))
        SidebarGroupHeaderChrome(title: title, movable: movable, dimmed: isSource, lineAbove: line)
            .modifier(SidebarGroupDragSource(enabled: movable, mode: mode, title: title, drag: drag))
            .onDrop(of: [.plainText], delegate: SidebarGroupDropDelegate(
                mode: mode, group: title, rowIndex: nil, rowCount: 0, displayed: displayed,
                drag: drag, onDrop: onDrop))
            .contextMenu {
                if movable {
                    Button("Move group up") { onMove(-1) }.disabled(!canMoveUp)
                    Button("Move group down") { onMove(1) }.disabled(!canMoveDown)
                }
                Button("Reset to alphabetical") { onReset() }.disabled(!hasStoredOrder)
            }
    }
}

/// A drop target on a project row inside a group: the upper half of the
/// group's rows means before the group, the lower half after it.
struct SidebarGroupRowDrop: ViewModifier {
    let mode: SidebarGroupOrder.Mode
    let group: String
    let index: Int
    let count: Int
    let displayed: [String]
    @ObservedObject var drag: SidebarGroupDragModel
    let onDrop: (String, SidebarGroupOrder.Slot) -> Bool

    func body(content: Content) -> some View {
        // With no fallback section, "end" is the bottom of the last group.
        let showEnd = drag.slot == .end && drag.dragging?.mode == mode
            && group == displayed.last && group != mode.fallbackName && index == count - 1
        content
            .overlay(alignment: .bottom) { if showEnd { SidebarGroupInsertionLine() } }
            .onDrop(of: [.plainText], delegate: SidebarGroupDropDelegate(
                mode: mode, group: group, rowIndex: index, rowCount: count, displayed: displayed,
                drag: drag, onDrop: onDrop))
    }
}
