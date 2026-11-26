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

    static func rows(items: [ChatTabStrip.Item], selected: Int) -> [Row] {
        items.map { item in
            let subtitle = subtitle(item)
            let hay = [item.title, item.displayTitle, ChatAgentPrefs.label(item.agent), item.agent,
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
    /// The highlighted tab id; arrow keys move it, Return switches to it.
    @Published private(set) var highlighted: Int?
    private var all: [ChatTabSearch.Row]
    let icons: [Int: NSImage]
    private let onSelect: (Int) -> Void
    private let onClose: (Int) -> Void
    private let onDismiss: () -> Void

    init(rows: [ChatTabSearch.Row], icons: [Int: NSImage],
         onSelect: @escaping (Int) -> Void, onClose: @escaping (Int) -> Void, onDismiss: @escaping () -> Void) {
        all = rows
        visible = rows
        self.icons = icons
        self.onSelect = onSelect
        self.onClose = onClose
        self.onDismiss = onDismiss
        highlighted = rows.first(where: \.selected)?.id ?? rows.first?.id
    }

    private func refilter() {
        visible = ChatTabSearch.filter(all, query: query)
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
        onSelect(id)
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
                            ForEach(model.visible) { row in
                                ChatTabSearchRowView(row: row, icon: model.icons[row.id],
                                                     highlighted: model.highlighted == row.id,
                                                     choose: { model.choose(row.id) },
                                                     close: { model.close(row.id) })
                                    .id(row.id)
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
        .frame(height: Self.height(rows: model.visible.count))
        .onAppear { searchFocused = true }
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

/// Finds the strip of a pane so a keyboard shortcut can open its tab search.
/// Containers register on apply; entries are weak.
@MainActor
enum ChatTabSearchRegistry {
    private final class Box { weak var container: ChatTabBarContainerView?; init(_ c: ChatTabBarContainerView) { container = c } }
    private static var boxes: [String: Box] = [:]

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
