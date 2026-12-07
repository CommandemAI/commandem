import AppKit
import SwiftUI

/// Chrome-style tab search for one chat pane (owner decision 2026-11-25: the
/// strip shows readable tabs and overflows instead of squeezing, and the
/// overflow control opens a searchable list of every tab). This file holds the
/// pure matching and wording, the list model, and the SwiftUI list; the
/// container (ChatTabBarAppKit.swift) owns the popover.
///
/// Render rules: the list is one lazily built column of light rows (an icon
/// image, two text lines, a time, a hover close button). Status and times come
/// from fields the strip items already carry (busy, needsYou, last stream
/// event, last error), read once when the window builds the items. Opening the
/// list starts no subprocess and reads no file.
enum ChatTabSearch {
    enum Status: Equatable {
        case idle, working, needsYou, failed

        /// The word shown in the subtitle; nil for an idle tab.
        var label: String? {
            switch self {
            case .idle: return nil
            case .working: return "Working"
            case .needsYou: return "Waiting on you"
            case .failed: return "Failed"
            }
        }
    }

    struct Row: Identifiable, Equatable {
        let id: Int
        /// The full caption, never the strip's shortened one.
        let caption: String
        /// Agent and model, or a file tab's path.
        let subtitle: String
        let status: Status
        let lastActive: Date?
        let selected: Bool
        /// Lower-cased text the filter matches against.
        let haystack: String
        let item: ChatTabStrip.Item
        /// Set only for a tab of ANOTHER project (the "Other projects" section).
        var project: String? = nil
        var paneKey: String? = nil
        /// The tab's id inside its own pane; `id` is a negative, list-unique
        /// number for these rows so it cannot collide with this pane's ids.
        var tabID: Int? = nil
        var avatar: ProjectAvatar? = nil
        var isOther: Bool { paneKey != nil }
    }

    /// One tab of another project, as the window's data source reports it.
    /// Built only from in-memory state (tab store, chat registry, prefs).
    struct OtherTab: Equatable {
        let project: String
        let paneKey: String
        let tabID: Int
        let item: ChatTabStrip.Item
        var avatar: ProjectAvatar? = nil
    }

    /// Owner decision 2026-11-26: other projects list every live tab plus
    /// tabs used in the last seven days, newest first, about 50 of them.
    static let recentWindow: TimeInterval = 7 * 86_400
    static let otherCap = 50

    /// `shown` is the default list (live always, recent up to the cap,
    /// grouped by project); `pool` is every candidate in memory, searched
    /// when the user types. Row ids are -1, -2, ... in newest-first order.
    static func otherRows(_ tabs: [OtherTab], now: Date = Date(), cap: Int = otherCap)
        -> (shown: [Row], pool: [Row]) {
        func activity(_ tab: OtherTab) -> Date {
            tab.item.lastActive ?? (status(tab.item) == .idle ? .distantPast : now)
        }
        let sorted = tabs.enumerated().sorted { a, b in
            let (x, y) = (activity(a.element), activity(b.element))
            return x != y ? x > y : a.offset < b.offset
        }.map(\.element)
        var pool: [Row] = []
        var shown: [Row] = []
        var recentCount = 0
        for (index, tab) in sorted.enumerated() {
            let sub = subtitle(tab.item)
            let hay = [tab.project, tab.item.title, tab.item.displayTitle, ChatAgentPrefs.label(tab.item.agent),
                       tab.item.agent, tab.item.modelLabel ?? ""].joined(separator: " ").lowercased()
            let row = Row(id: -(index + 1), caption: tab.item.title, subtitle: sub, status: status(tab.item),
                          lastActive: tab.item.lastActive, selected: false, haystack: hay, item: tab.item,
                          project: tab.project, paneKey: tab.paneKey, tabID: tab.tabID, avatar: tab.avatar)
            pool.append(row)
            let live = row.status != .idle
            let recent = activity(tab) >= now.addingTimeInterval(-recentWindow)
            if live { shown.append(row) } else if recent && recentCount < max(0, cap - shown.count) {
                shown.append(row); recentCount += 1
            }
        }
        return (groupedByProject(shown), pool)
    }

    /// Stable grouping: projects in order of their newest tab, tabs inside a
    /// project keep their order.
    static func groupedByProject(_ rows: [Row]) -> [Row] {
        var order: [String] = []
        var groups: [String: [Row]] = [:]
        for row in rows {
            let key = row.project ?? ""
            if groups[key] == nil { order.append(key) }
            groups[key, default: []].append(row)
        }
        return order.flatMap { groups[$0] ?? [] }
    }

    /// What the list draws: this project's rows, then a labeled separator,
    /// then each other project's header and rows.
    enum Entry: Identifiable, Equatable {
        case divider
        case project(name: String, avatar: ProjectAvatar?)
        case row(Row)
        var id: String {
            switch self {
            case .divider: return "divider"
            case .project(let name, _): return "project:" + name
            case .row(let row): return "row:\(row.id)"
            }
        }
        var height: CGFloat {
            switch self {
            case .divider: return 28
            case .project: return 24
            case .row: return ChatTabSearchView.rowHeight
            }
        }
    }

    static func entries(for visible: [Row]) -> [Entry] {
        var out: [Entry] = []
        var lastProject: String?
        var seenOther = false
        for row in visible {
            if row.isOther {
                if !seenOther { out.append(.divider); seenOther = true }
                if row.project != lastProject {
                    out.append(.project(name: row.project ?? "", avatar: row.avatar))
                    lastProject = row.project
                }
            }
            out.append(.row(row))
        }
        return out
    }

    /// A gate the owner must answer outranks a failure, which outranks plain
    /// work: the one status that matters most is the one shown.
    static func status(_ item: ChatTabStrip.Item) -> Status {
        if item.needsYou { return .needsYou }
        if item.failed { return .failed }
        if item.busy { return .working }
        return .idle
    }

    static func subtitle(_ item: ChatTabStrip.Item) -> String {
        if let path = item.filePath { return path }
        var parts = [ChatAgentPrefs.label(item.agent)]
        if let model = item.modelLabel?.trimmingCharacters(in: .whitespacesAndNewlines), !model.isEmpty {
            parts.append(model)
        }
        return parts.joined(separator: " \u{00B7} ")
    }

    static func rows(items: [ChatTabStrip.Item], selected: Int, project: String = "") -> [Row] {
        items.map { item in
            let subtitle = subtitle(item)
            let hay = [project, item.title, item.displayTitle, ChatAgentPrefs.label(item.agent), item.agent,
                       item.modelLabel ?? "", item.filePath ?? ""].joined(separator: " ").lowercased()
            return Row(id: item.id, caption: item.title, subtitle: subtitle, status: status(item),
                       lastActive: item.lastActive, selected: item.id == selected, haystack: hay, item: item)
        }
    }

    /// Every whitespace-separated term must appear in the caption, agent or
    /// model text (case-insensitive). An empty query keeps every row.
    static func filter(_ rows: [Row], query: String) -> [Row] {
        let terms = query.lowercased().split(whereSeparator: { $0.isWhitespace }).map(String.init)
        guard !terms.isEmpty else { return rows }
        return rows.filter { row in terms.allSatisfy { row.haystack.contains($0) } }
    }

    /// "now", "5m ago", "3h ago", "2d ago"; a tab with no activity reads
    /// "not started".
    static func since(_ date: Date?, now: Date = Date()) -> String {
        guard let date else { return "not started" }
        let seconds = max(0, Int(now.timeIntervalSince(date)))
        if seconds < 60 { return "now" }
        if seconds < 3600 { return "\(seconds / 60)m ago" }
        if seconds < 86_400 { return "\(seconds / 3600)h ago" }
        return "\(seconds / 86_400)d ago"
    }

    /// The next highlighted index after an arrow key, wrapping at both ends.
    static func moved(from index: Int?, by delta: Int, count: Int) -> Int? {
        guard count > 0 else { return nil }
        guard let index else { return delta >= 0 ? 0 : count - 1 }
        return ((index + delta) % count + count) % count
    }
}

/// The list's state. Callbacks are the container's: switch to a tab, close a
/// tab, dismiss the popover.
@MainActor
final class ChatTabSearchModel: ObservableObject {
    @Published var query = "" { didSet { refilter() } }
    @Published private(set) var visible: [ChatTabSearch.Row]
    @Published private(set) var entries: [ChatTabSearch.Entry] = []
    /// The highlighted tab id; arrow keys move it, Return switches to it.
    @Published private(set) var highlighted: Int?
    private var all: [ChatTabSearch.Row]
    private let otherShown: [ChatTabSearch.Row]
    private let otherPool: [ChatTabSearch.Row]
    let icons: [Int: NSImage]
    private let onSelect: (Int) -> Void
    private let onClose: (Int) -> Void
    private let onDismiss: () -> Void
    private let onSelectOther: ((ChatTabSearch.Row) -> Void)?

    /// `otherShown` is the default Other projects section, `otherPool` what a
    /// typed query searches; both are already in memory, so typing does no
    /// I/O and asks no data source for anything.
    init(rows: [ChatTabSearch.Row], icons: [Int: NSImage],
         otherShown: [ChatTabSearch.Row] = [], otherPool: [ChatTabSearch.Row] = [],
         onSelect: @escaping (Int) -> Void, onClose: @escaping (Int) -> Void, onDismiss: @escaping () -> Void,
         onSelectOther: ((ChatTabSearch.Row) -> Void)? = nil) {
        all = rows
        self.otherShown = otherShown
        self.otherPool = otherPool
        visible = rows + otherShown
        self.icons = icons
        self.onSelect = onSelect
        self.onClose = onClose
        self.onDismiss = onDismiss
        self.onSelectOther = onSelectOther
        highlighted = rows.first(where: \.selected)?.id ?? visible.first?.id
        entries = ChatTabSearch.entries(for: visible)
    }

    private func refilter() {
        let others = query.trimmingCharacters(in: .whitespaces).isEmpty ? otherShown
            : ChatTabSearch.groupedByProject(Array(ChatTabSearch.filter(otherPool, query: query).prefix(ChatTabSearch.otherCap)))
        visible = ChatTabSearch.filter(all, query: query) + others
        entries = ChatTabSearch.entries(for: visible)
        if let highlighted, visible.contains(where: { $0.id == highlighted }) { return }
        highlighted = visible.first?.id
    }

    func move(_ delta: Int) {
        let index = highlighted.flatMap { id in visible.firstIndex { $0.id == id } }
        guard let next = ChatTabSearch.moved(from: index, by: delta, count: visible.count) else { return }
        highlighted = visible[next].id
    }

    /// Return: switch to the highlighted tab and close the list.
    func commit() {
        guard let highlighted else { return }
        choose(highlighted)
    }

    func choose(_ id: Int) {
        if id < 0 {
            if let row = otherPool.first(where: { $0.id == id }) { onSelectOther?(row) }
        } else {
            onSelect(id)
        }
        onDismiss()
    }

    /// The row's close button: the list stays open, like Chrome's.
    func close(_ id: Int) {
        onClose(id)
        all.removeAll { $0.id == id }
        refilter()
    }

    func dismiss() { onDismiss() }
}

struct ChatTabSearchView: View {
    @ObservedObject var model: ChatTabSearchModel
    @FocusState private var searchFocused: Bool

    static let width: CGFloat = 360
    static let rowHeight: CGFloat = 46

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 6) {
                Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                TextField("Search tabs", text: $model.query)
                    .textFieldStyle(.plain)
                    .focused($searchFocused)
                    .onKeyPress(.downArrow) { model.move(1); return .handled }
                    .onKeyPress(.upArrow) { model.move(-1); return .handled }
                    .onKeyPress(.return) { model.commit(); return .handled }
                    .onKeyPress(.escape) { model.dismiss(); return .handled }
                    .accessibilityLabel("Search tabs")
            }
            .padding(.horizontal, 10).padding(.vertical, 8)
            Divider()
            if model.visible.isEmpty {
                Text("No matching tabs").foregroundStyle(.secondary).font(.callout)
                    .frame(maxWidth: .infinity).padding(.vertical, 18)
            } else {
                ScrollViewReader { proxy in
                    ScrollView {
                        LazyVStack(spacing: 0) {
                            ForEach(model.entries) { entry in
                                switch entry {
                                case .divider:
                                    ChatTabSearchDividerView()
                                case .project(let name, let avatar):
                                    ChatTabSearchProjectHeader(name: name, avatar: avatar)
                                case .row(let row):
                                    ChatTabSearchRowView(row: row, icon: model.icons[row.id],
                                                         highlighted: model.highlighted == row.id,
                                                         choose: { model.choose(row.id) },
                                                         close: { model.close(row.id) })
                                        .id(row.id)
                                }
                            }
                        }
                    }
                    .onChange(of: model.highlighted) { _, id in
                        if let id { proxy.scrollTo(id) }
                    }
                    .onAppear { if let id = model.highlighted { proxy.scrollTo(id, anchor: .center) } }
                }
            }
        }
        .frame(width: Self.width)
        .frame(height: Self.height(entries: model.entries, empty: model.visible.isEmpty))
        .onAppear { searchFocused = true }
    }

    static func height(entries: [ChatTabSearch.Entry], empty: Bool) -> CGFloat {
        let content = entries.reduce(CGFloat(0)) { $0 + $1.height }
        return 38 + (empty ? 56 : min(content, 8 * rowHeight))
    }

    static func height(rows: Int) -> CGFloat {
        let list = rows == 0 ? 56 : CGFloat(min(rows, 8)) * rowHeight
        return 38 + list
    }
}

private struct ChatTabSearchRowView: View {
    let row: ChatTabSearch.Row
    let icon: NSImage?
    let highlighted: Bool
    let choose: () -> Void
    let close: () -> Void
    @State private var hovering = false

    private var statusColor: Color {
        switch row.status {
        case .needsYou: return .orange
        case .failed: return .red
        default: return .secondary
        }
    }

    var body: some View {
        HStack(spacing: 8) {
            Group {
                if let icon { Image(nsImage: icon).resizable().scaledToFit() } else { Color.clear }
            }
            .frame(width: 16, height: 16)
            VStack(alignment: .leading, spacing: 1) {
                Text(row.caption).font(.system(size: 12, weight: row.selected ? .semibold : .regular))
                    .lineLimit(1).truncationMode(.tail)
                HStack(spacing: 4) {
                    Text(row.subtitle).foregroundStyle(.secondary)
                        .lineLimit(1).truncationMode(.middle)
                    if let status = row.status.label {
                        Text("\u{00B7} " + status).foregroundStyle(statusColor).lineLimit(1).fixedSize()
                    }
                }
                .font(.system(size: 11))
            }
            Spacer(minLength: 4)
            ZStack(alignment: .trailing) {
                Text(ChatTabSearch.since(row.lastActive)).font(.system(size: 11)).foregroundStyle(.secondary)
                    .opacity(hovering ? 0 : 1)
                if !row.isOther {
                    Button(action: close) {
                        Image(systemName: "xmark").font(.system(size: 10, weight: .semibold))
                            .frame(width: 18, height: 18)
                    }
                    .buttonStyle(.plain)
                    .foregroundStyle(.secondary)
                    .opacity(hovering ? 1 : 0)
                    .accessibilityLabel("Close \(row.caption)")
                }
            }
        }
        .padding(.horizontal, 10)
        .frame(height: ChatTabSearchView.rowHeight)
        .background(highlighted ? Color.accentColor.opacity(0.18) : Color.clear)
        .contentShape(Rectangle())
        .onTapGesture(perform: choose)
        .onHover { hovering = $0 }
        .accessibilityElement(children: .combine)
        .accessibilityLabel(row.caption + ", " + row.subtitle + (row.status.label.map { ", " + $0 } ?? ""))
    }
}

/// The labeled separator between this project's tabs and the others.
private struct ChatTabSearchDividerView: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Divider()
            Text("Other projects").font(.system(size: 11, weight: .semibold)).foregroundStyle(.secondary)
                .padding(.horizontal, 10).padding(.top, 6)
        }
        .frame(height: 28, alignment: .top)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }
}

/// A project's badge and name above its tabs.
private struct ChatTabSearchProjectHeader: View {
    let name: String
    let avatar: ProjectAvatar?
    var body: some View {
        HStack(spacing: 6) {
            (avatar ?? ProjectAvatar(monogram: String(name.prefix(1)).uppercased(), size: 14))
            Text(name).font(.system(size: 11, weight: .medium)).foregroundStyle(.secondary).lineLimit(1)
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 10)
        .frame(height: 24)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }
}

/// Finds the strip of a pane so a keyboard shortcut can open its tab search.
/// Containers register on apply; entries are weak.
@MainActor
enum ChatTabSearchRegistry {
    private final class Box { weak var container: ChatTabBarContainerView?; init(_ c: ChatTabBarContainerView) { container = c } }
    private static var boxes: [String: Box] = [:]

    /// Window-level hooks (set once by the window): the other projects' tabs
    /// as seen from a pane, and what choosing one does. Read when the list
    /// opens, never while typing.
    static var crossProject: ((_ pane: String) -> [ChatTabSearch.OtherTab])?
    static var openOther: ((ChatTabSearch.Row) -> Void)?

    static func register(_ container: ChatTabBarContainerView, pane: String) {
        guard !pane.isEmpty else { return }
        boxes[pane] = Box(container)
    }

    /// Opens the pane's tab search; false when no mounted strip owns the pane.
    @discardableResult
    static func open(pane: String) -> Bool {
        boxes = boxes.filter { $0.value.container != nil }
        guard let container = boxes[pane]?.container else { return false }
        return container.presentTabSearch()
    }
}

/// The File-menu commands for moving between chat tabs. The strip's "+" and search buttons left the Tab
/// order (they no longer take focus), so each action needs a menu command; the chords live in KeyBindings.
enum ChatTabMenuItems {
    struct Item { let title: String; let command: String }
    static let all: [Item] = [
        Item(title: "Previous Chat Tab", command: "chatTab:prev"),
        Item(title: "Next Chat Tab", command: "chatTab:next"),
        Item(title: "Search Chat Tabs\u{2026}", command: "chatTab:search"),
    ]
}
