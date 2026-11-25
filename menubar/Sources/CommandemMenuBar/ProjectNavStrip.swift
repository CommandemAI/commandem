import SwiftUI

/// The small SECTION-SCOPED navigation strip atop the Plan, Monitor, Review and Code panes
/// (owner 2026-11-04, "FINAL v3"). It shows only the entries of the section the
/// current pane belongs to, in menu order, and nothing on Overview:
///
/// - Plan: Missions | Campaigns | Notes | Links
/// - Monitor: Control | Messages | Checks | Log | Config
/// - Review: News | History | Stats | Matrix
/// - Code: Files | Search | Diff
///
/// The toolbar's Plan, Monitor, Review and Code buttons are built from the SAME
/// `Section.entries`, so strip and buttons cannot drift. The strip only switches the existing tab (raw
/// values unchanged); Missions, Campaigns and News are the Roadmap tab's
/// sub-tabs, so those entries are `.roadmap(sub)`. It hosts nothing and owns no
/// pane state. Render doctrine: an equatable leaf, no @AppStorage and no chat
/// reads; the select closure is excluded from `==`.
struct ProjectNavStrip: View, Equatable {
    typealias Tab = ProjectDetailView.Tab

    enum Entry: Hashable {
        case tab(Tab)
        case roadmap(RoadmapTab)

        var title: String {
            switch self {
            case .tab(let t): return t.displayName
            case .roadmap(let r): return r.label
            }
        }
        /// The project tab this entry opens.
        var projectTab: Tab {
            switch self {
            case .tab(let t): return t
            case .roadmap: return .roadmap
            }
        }
        var roadmapSub: RoadmapTab? {
            if case .roadmap(let r) = self { return r }
            return nil
        }
    }

    enum Section: CaseIterable {
        case plan, monitor, review, code

        /// Stable identity: the saved tab-order key, the section-memory key and
        /// the shortcut id derive from it. Never shown; never renamed.
        var key: String {
            switch self {
            case .plan: return "Plan"
            case .monitor: return "Monitor"
            case .review: return "Review"
            case .code: return "Code"
            }
        }

        /// What the owner reads. The live section is the Bridge.
        var title: String {
            switch self {
            case .plan: return "Plan"
            case .monitor: return "Bridge"
            case .review: return "Review"
            case .code: return "Code"
            }
        }

        var entries: [Entry] {
            switch self {
            case .plan: return [.roadmap(.missions), .roadmap(.campaigns), .tab(.notes), .tab(.links)]
            case .monitor: return [.tab(.overview), .tab(.actions), .tab(.board), .tab(.activity), .tab(.log), .tab(.config)]
            case .review: return [.roadmap(.news), .tab(.history), .tab(.stats), .tab(.graph)]
            case .code: return [.tab(.files), .tab(.search), .tab(.diff), .tab(.design)]
            }
        }
    }

    /// The entry a pane selects, or nil when it shows no strip (Chat or
    /// Terminal). For the Roadmap tab pass its current sub-tab.
    static func entry(for tab: Tab, roadmapSub: RoadmapTab? = nil) -> Entry? {
        if tab == .roadmap {
            guard let sub = roadmapSub, RoadmapTab.allCases.contains(sub) else { return nil }
            return .roadmap(sub)
        }
        let e = Entry.tab(tab)
        return Section.allCases.contains { $0.entries.contains(e) } ? e : nil
    }

    static let roadmapEntries: [Entry] = RoadmapTab.allCases.map { .roadmap($0) }

    static func section(of entry: Entry) -> Section? {
        Section.allCases.first { $0.entries.contains(entry) }
    }

    let selected: Entry
    /// Unread News count, shown beside the News entry (0 = none). Supplied only
    /// by the Roadmap pane, which owns that count.
    var newsBadge: Int = 0
    /// Offer only Missions | Campaigns | News (the companion pane, which has no
    /// project toolbar to switch to the other panes).
    var roadmapOnly = false
    let select: (Entry) -> Void

    static func == (a: Self, b: Self) -> Bool { a.selected == b.selected && a.newsBadge == b.newsBadge && a.roadmapOnly == b.roadmapOnly }

    var body: some View {
        if let section = Self.section(of: selected) {
            HStack(spacing: 2) {
                ForEach(roadmapOnly ? Self.roadmapEntries : section.entries, id: \.self) { entry in
                    let on = entry == selected
                    Button { if !on { select(entry) } } label: {
                        HStack(spacing: 4) {
                            Text(entry.title)
                                .font(.caption.weight(on ? .semibold : .regular))
                                .lineLimit(1)
                                .fixedSize()
                            // The unread count is a badge, not a bare number in the label.
                            if entry == .roadmap(.news) { NewsCountBadge(count: newsBadge) }
                        }
                            .padding(.horizontal, 8).padding(.vertical, 3)
                            .background(Capsule().fill(on ? Color.accentColor.opacity(0.18) : Color.clear))
                            .foregroundStyle(on ? Color.accentColor : Color.secondary)
                            .contentShape(Capsule())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(entry == .roadmap(.news)
                        ? NewsBadge.accessibilityLabel(title: entry.title, count: newsBadge) : label(entry))
                    .accessibilityAddTraits(on ? .isSelected : [])
                }
                Spacer(minLength: 0)
            }
            .padding(.horizontal, Space.sm).padding(.vertical, Space.xs)
        }
    }

    private func label(_ entry: Entry) -> String { Self.label(entry, newsBadge: newsBadge) }

    /// The visible text of an entry (News carries its unread count).
    static func label(_ entry: Entry, newsBadge: Int) -> String {
        entry == .roadmap(.news) ? ProjectNewsBadge.label(entry.title, count: newsBadge) : entry.title
    }
}
