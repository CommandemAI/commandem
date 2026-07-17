import SwiftUI

// ProjectTabBar consolidates the eleven detail tabs into a compact, left-aligned
// menu toolbar. The old control was a full-width 11-segment `.segmented` Picker:
// each segment was a cramped, often-truncated sliver and it ate an entire row of
// width. Here the two primary tabs (Chat, Actions) stay direct buttons and the
// other nine fold into Code / Activity / Insights pull-down menus -- five compact
// items instead of eleven segments, so the row reads cleanly and the space is no
// longer wasted. The active tab stays visible: the group whose member is selected
// shows that member's name and an accent tint.
//
// It still isolates chat observation here (the `•` busy dot on Chat). Observing
// the chat at ProjectDetailView level re-evaluated the whole detail view on every
// 120Hz streaming flush (a NavigationSplitView layout cascade); keeping the
// @ObservedObject in this tiny view contains that blast radius.
struct ProjectTabBar: View {
    @ObservedObject var chat: CommandemChat
    @Binding var tab: ProjectDetailView.Tab

    private typealias Tab = ProjectDetailView.Tab

    private struct Group {
        let title: String
        let icon: String
        let tabs: [Tab]
    }

    // Logical groups. Single-tab groups render as plain buttons; multi-tab
    // groups as pull-down menus.
    private let groups: [Group] = [
        Group(title: "Chat", icon: "bubble.left.and.bubble.right",
              tabs: [.chat]),
        Group(title: "Code", icon: "chevron.left.forwardslash.chevron.right",
              tabs: [.files, .search, .diff, .shell]),
        Group(title: "Activity", icon: "clock",
              tabs: [.activity, .log, .history, .graph]),
        Group(title: "Insights", icon: "chart.bar",
              tabs: [.stats, .config]),
        Group(title: "Actions", icon: "bolt",
              tabs: [.actions]),
        Group(title: "Roadmap", icon: "map",
              tabs: [.roadmap]),
    ]

    var body: some View {
        HStack(spacing: 6) {
            ForEach(Array(groups.enumerated()), id: \.offset) { _, g in
                groupView(g)
            }
            Spacer(minLength: 0)
        }
        .background(shortcuts)
    }

    @ViewBuilder
    private func groupView(_ g: Group) -> some View {
        let active = g.tabs.contains(tab)
        if g.tabs.count == 1 {
            let t = g.tabs[0]
            Button { tab = t } label: {
                Label(buttonTitle(t), systemImage: g.icon)
                    .fontWeight(active ? .semibold : .regular)
            }
            .buttonStyle(.bordered)
            .tint(active ? .accentColor : nil)
            .fixedSize()
        } else {
            Menu {
                ForEach(g.tabs, id: \.self) { t in
                    Button { tab = t } label: {
                        // A checkmark marks the active member inside the menu.
                        if tab == t {
                            Label(t.rawValue, systemImage: "checkmark")
                        } else {
                            Text(t.rawValue)
                        }
                    }
                }
            } label: {
                // When a member is active, the menu shows ITS name (so the
                // toolbar reflects the current view), else the group name.
                Label(active ? tab.rawValue : g.title, systemImage: g.icon)
                    .fontWeight(active ? .semibold : .regular)
            }
            // DO NOT restore `.menuStyle(.button)` + `.buttonStyle(.bordered)`
            // here. A custom ButtonStyle on a `.button`-styled Menu makes SwiftUI
            // rebuild the ENTIRE menu item list on every layout pass, and because
            // both the label and the items are Label(systemImage:), each rebuild
            // re-resolves every SF-Symbol's localized accessibility description
            // (AXSwiftUIDescriptionForSymbolName -> CoreFoundation string tables).
            // That pegged the main thread at ~100% CPU -- AMPLIFIED because this
            // tab bar renders once PER open chat pane, so 3 pinned panes = 3
            // concurrent storms (root-caused from a live `sample`). Exact same
            // bug + fix as the "/" composer menu; `.borderlessButton` never
            // storms. Border parity with the single-tab buttons is traded away
            // deliberately -- a flat menu button beats a frozen app.
            .menuStyle(.borderlessButton)
            .tint(active ? .accentColor : nil)
            .fixedSize()
        }
    }

    // Chat shows a trailing dot while a turn is live; otherwise just its name.
    private func buttonTitle(_ t: Tab) -> String {
        if t == .chat,
           chat.busy || !chat.streaming.isEmpty || !chat.thinking.isEmpty {
            return t.rawValue + " •"
        }
        return t.rawValue
    }

    // Preserve Cmd-1..9 (first nine tabs in declaration order) as hidden
    // accelerators, unchanged from the old picker so muscle memory survives.
    private var shortcuts: some View {
        ForEach(Array(Tab.allCases.prefix(9).enumerated()), id: \.offset) { i, t in
            Button("") { tab = t }
                .keyboardShortcut(
                    KeyEquivalent(Character("\(i + 1)")), modifiers: .command)
                .hidden()
        }
    }
}
