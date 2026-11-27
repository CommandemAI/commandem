import SwiftUI
import AppKit

/// The sidebar row's right-click menu, built ONLY when the menu opens.
///
/// Why: SwiftUI evaluates a `.contextMenu` content builder on every update of
/// the hosting subtree (measured: MenuLazinessProbeTests, "builder runs
/// eagerly"). With ~57 rows and a "Hand off to" submenu listing every other
/// project, one sidebar pass built roughly 3,200 Buttons (incident
/// 2026-11-25 app-hang-restart, fix 6). This file keeps the same items in the
/// same order, but as plain values built by a closure that only the opened
/// menu calls, hosted by one transparent AppKit view per row.
enum SidebarRowMenu {
    /// Every verb a row menu can fire. The window performs these; the builder
    /// stays a pure function of `Input`, so tests can build menus with fixtures.
    enum Act {
        case selectLane(String)
        case dispatchCloud, closeSecondPane, openSecondPane
        case openAgent, openCode, openTerminal, openPathem
        case editFilesSideBySide
        case handoff(to: String)
        case dismiss, snooze(String)
        case saveCurrentView, manageSavedViews
        case openSavedView(ProjectSavedView), setSavedDefault(ProjectSavedView?), deleteSavedView(ProjectSavedView)
        case defaultLastUsed, defaultTab(ProjectDetailView.Tab)
        case group(String), newGroup, manageGroups, removeFromGroup(String)
        case toggleWorkspace(WorkspaceInfo, isMember: Bool)
        case tags, togglePin, toggleHide
        case rename, changeIcon, properties, remove
    }

    struct Input {
        var name: String
        /// Workbench lanes as (menu title, project to select); nil when the
        /// project has none (the section is omitted). Empty means loading.
        var lanes: [(title: String, select: String)]?
        var agentLabel: String
        var pathemInstalled: Bool
        var secondPaneShowsThisProject: Bool
        /// Every project name, sorted once per projects change by the window.
        /// The row's own name is filtered out here.
        var handoffNames: [String]
        var isSelected: Bool
        var savedViews: [ProjectSavedView]
        var defaultSavedView: ProjectSavedView?
        var defaultTab: ProjectDetailView.Tab?
        var groups: [String]
        var currentGroup: String?
        var workspaces: [WorkspaceInfo]
        var isPinned: Bool
        var isHidden: Bool
        var perform: (Act) -> Void
    }

    /// Instrument: item values constructed by `build`. Stays 0 while no menu
    /// is open; a test reads it across sidebar updates.
    @MainActor static var buildCount = 0
    @MainActor static var itemCount = 0

    private static let snoozeChoices = ["1h", "4h", "24h", "3d"]

    @MainActor
    static func build(_ i: Input) -> [DeferredMenu.Item] {
        buildCount += 1
        typealias Item = DeferredMenu.Item
        let act = i.perform
        var out: [Item] = []
        func add(_ title: String, checked: Bool = false, disabled: Bool = false,
                 toolTip: String? = nil, _ a: Act? = nil) {
            let it = Item(title: title, checked: checked, disabled: disabled,
                          action: a.map { a in { act(a) } }, toolTip: toolTip)
            out.append(it)
        }
        func sep() { out.append(.separator) }

        if let lanes = i.lanes {
            let sub: [Item] = lanes.isEmpty
                ? [Item(title: "Loading…")]
                : lanes.map { l in Item(title: l.title, action: { act(.selectLane(l.select)) }) }
            out.append(Item(title: "Workbenches", submenu: sub))
            sep()
        }
        add("Dispatch cloud session…", .dispatchCloud)
        sep()
        if i.secondPaneShowsThisProject { add("Close second pane", .closeSecondPane) }
        else { add("Open in second pane", .openSecondPane) }
        sep()
        add("Open in \(i.agentLabel)", .openAgent)
        add("Open in VS Code", .openCode)
        add("Open Terminal", .openTerminal)
        if i.pathemInstalled { add("Open with Pathem", .openPathem) }
        sep()
        add("Edit files side-by-side",
            toolTip: "Put this project's Files tab in the second pane (and the current project's in the first), so you can edit a file from each",
            .editFilesSideBySide)
        out.append(Item(title: "Hand off to", submenu: i.handoffNames.compactMap { n in
            n == i.name ? nil : Item(title: n, action: { act(.handoff(to: n)) })
        }))
        sep()
        add("Dismiss", .dismiss)
        out.append(Item(title: "Snooze", submenu: snoozeChoices.map { d in
            Item(title: d, action: { act(.snooze(d)) })
        }))
        sep()

        var saved: [Item] = []
        if i.isSelected {
            saved.append(Item(title: "Save current view…", action: { act(.saveCurrentView) }))
            saved.append(Item(title: "Manage Saved Views…", action: { act(.manageSavedViews) }))
            saved.append(.separator)
        }
        for v in i.savedViews {
            saved.append(Item(title: v.name, submenu: [
                Item(title: "Open", action: { act(.openSavedView(v)) }),
                Item(title: "Set as project default", disabled: v.isLegacy,
                     action: { act(.setSavedDefault(v)) }),
                destructive(Item(title: "Delete", action: { act(.deleteSavedView(v)) })),
            ]))
        }
        if i.savedViews.isEmpty { saved.append(Item(title: "No Saved Views for this project")) }
        if i.defaultSavedView != nil {
            saved.append(Item(title: "Use ordinary default view", action: { act(.setSavedDefault(nil)) }))
        }
        out.append(Item(title: "Saved Views", submenu: saved))

        var def: [Item] = []
        if let s = i.defaultSavedView {
            def.append(Item(title: "Saved View: \(s.name)"))
            def.append(.separator)
        }
        def.append(Item(title: "Last used",
                        checked: i.defaultTab == nil && i.defaultSavedView == nil,
                        action: { act(.defaultLastUsed) }))
        def.append(.separator)
        for t in ProjectDetailView.Tab.allCases {
            def.append(Item(title: t.displayName, checked: i.defaultTab == t,
                            action: { act(.defaultTab(t)) }))
        }
        out.append(Item(title: "Default view", submenu: def))

        var grp: [Item] = []
        if i.groups.isEmpty { grp.append(Item(title: "No groups yet")) }
        for g in i.groups {
            grp.append(Item(title: g, checked: i.currentGroup == g, action: { act(.group(g)) }))
        }
        grp.append(.separator)
        grp.append(Item(title: "New group…", action: { act(.newGroup) }))
        grp.append(Item(title: "Manage groups…", action: { act(.manageGroups) }))
        if let g = i.currentGroup, !g.isEmpty {
            grp.append(destructive(Item(title: "Remove from \(g)", action: { act(.removeFromGroup(g)) })))
        }
        out.append(Item(title: "Group", submenu: grp))

        var ws: [Item] = []
        if i.workspaces.isEmpty { ws.append(Item(title: "No workspaces yet")) }
        for w in i.workspaces {
            let member = (w.projects ?? []).contains(i.name)
            ws.append(Item(title: w.name, checked: member,
                           action: { act(.toggleWorkspace(w, isMember: member)) }))
        }
        out.append(Item(title: "Workspaces", submenu: ws))

        add("Tags…", .tags)
        sep()
        add(i.isPinned ? "Unpin" : "Pin to top", .togglePin)
        add(i.isHidden ? "Unhide from list" : "Hide from list", .toggleHide)
        sep()
        add("Rename…", .rename)
        add("Change icon…", .changeIcon)
        add("Properties…", .properties)
        add("Remove from commandem…", .remove)
        out[out.count - 1].isDestructive = true
        itemCount += Self.flatCount(out)
        return out
    }

    /// Every verb the whole-selection menu can fire.
    enum BulkAct {
        case dismiss, snooze, openAgent, openCode, openCodeTogether, openTerminal
        case group(String), newGroup, queueTask, clear, remove
    }

    /// The menu for a right-click on a row inside a multi-selection of 2+:
    /// the checkbox bar's actions plus Remove. Pure, like `build`.
    @MainActor
    static func buildBulk(count: Int, groups: [String], perform act: @escaping (BulkAct) -> Void) -> [DeferredMenu.Item] {
        typealias Item = DeferredMenu.Item
        var out: [Item] = []
        out.append(Item(title: "\(count) projects selected"))
        out.append(.separator)
        out.append(Item(title: "Dismiss \(count)", action: { act(.dismiss) }))
        out.append(Item(title: "Snooze \(count) 24h", action: { act(.snooze) }))
        out.append(.separator)
        out.append(Item(title: "Open", submenu: [
            Item(title: "In agent chat", action: { act(.openAgent) }),
            Item(title: "In VS Code", action: { act(.openCode) }),
            Item(title: "In VS Code (one window)", action: { act(.openCodeTogether) }),
            Item(title: "In Terminal", action: { act(.openTerminal) }),
        ]))
        var grp: [Item] = groups.map { g in Item(title: g, action: { act(.group(g)) }) }
        if grp.isEmpty { grp.append(Item(title: "No groups yet")) }
        grp.append(.separator)
        grp.append(Item(title: "New group…", action: { act(.newGroup) }))
        out.append(Item(title: "Add to group", submenu: grp))
        out.append(Item(title: "Queue a task…", action: { act(.queueTask) }))
        out.append(.separator)
        out.append(Item(title: "Clear selection", action: { act(.clear) }))
        out.append(destructive(Item(title: SidebarMultiSelect.removeTitle(count: count), action: { act(.remove) })))
        return out
    }

    private static func destructive(_ i: DeferredMenu.Item) -> DeferredMenu.Item {
        var i = i; i.isDestructive = true; return i
    }

    private static func flatCount(_ items: [DeferredMenu.Item]) -> Int {
        items.reduce(0) { $0 + 1 + flatCount($1.submenu ?? []) }
    }
}

// MARK: - Hosting

/// A transparent overlay that answers ONLY secondary clicks, so ordinary
/// clicks, drags and hover reach the row beneath untouched. It vends the menu
/// on demand through `DeferredMenu.Coordinator`, the same builder the
/// composer menus use.
struct RowContextMenuHost: NSViewRepresentable {
    let items: () -> [DeferredMenu.Item]

    func makeNSView(context: Context) -> RowContextMenuView {
        let v = RowContextMenuView()
        v.coordinator = DeferredMenu.Coordinator(items: items, contextItems: nil)
        return v
    }

    func updateNSView(_ v: RowContextMenuView, context: Context) {
        // Closure swap only: no item is built here.
        v.coordinator?.items = items
    }
}

final class RowContextMenuView: NSView {
    @MainActor var coordinator: DeferredMenu.Coordinator?
    /// Tests substitute the event the hit test consults (a unit test has no
    /// real current event).
    nonisolated(unsafe) static var eventProvider: () -> NSEvent? = { NSApp?.currentEvent }

    override var isOpaque: Bool { false }

    private static func isSecondaryClick(_ e: NSEvent?) -> Bool {
        guard let e else { return false }
        switch e.type {
        case .rightMouseDown: return true
        case .leftMouseDown: return e.modifierFlags.contains(.control)
        default: return false
        }
    }

    override func hitTest(_ point: NSPoint) -> NSView? {
        guard Self.isSecondaryClick(Self.eventProvider()) else { return nil }
        return super.hitTest(point)
    }

    @MainActor override func menu(for event: NSEvent) -> NSMenu? {
        coordinator?.makePrimaryMenu()
    }

    @MainActor override func mouseDown(with event: NSEvent) {
        // Control-click arrives as a left mouse-down; show the menu ourselves.
        if event.modifierFlags.contains(.control), let m = menu(for: event) {
            NSMenu.popUpContextMenu(m, with: event, for: self)
        } else {
            super.mouseDown(with: event)
        }
    }
}

extension View {
    /// Deferred replacement for `.contextMenu { ... }` on a hot row: `items`
    /// is called only when the menu opens.
    func deferredContextMenu(_ items: @escaping () -> [DeferredMenu.Item]) -> some View {
        overlay(RowContextMenuHost(items: items))
    }
}
