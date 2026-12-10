import AppKit

// Small bounded descriptors for chrome. These accept canonical callbacks;
// construction never queries a provider, reads a file or performs an action.
enum TerminalMenuActionID: String, CaseIterable, ContextMenuActionID {
    case copy, paste, selectAll, find
    var menuIdentifier: String { "terminal.menu." + rawValue }
}

enum TerminalMenuActions {
    static func entries(validate: (TerminalMenuActionID) -> Bool,
                        perform: @escaping (TerminalMenuActionID) -> Void)
        -> [ContextMenuEntry<TerminalMenuActionID>] {
        let labels: [(TerminalMenuActionID, String)] = [
            (.copy, "Copy"), (.paste, "Paste"),
            (.selectAll, "Select All"), (.find, "Find…")
        ]
        return labels.map { id, title in
            .action(.init(id: id, title: title,
                disabledReason: validate(id) ? nil :
                    (id == .copy ? "Select terminal text to copy." : "This terminal action is unavailable.")) {
                perform(id)
            })
        }
    }
}

enum DiffMenuActionID: String, ContextMenuActionID {
    case worktree, staged, both, unified, split, filterPaths, review
    var menuIdentifier: String { "diff.menu." + rawValue }
}

enum DiffMenuActions {
    static func entries(mode: CommandemDiff.Mode, display: CommandemDiff.DisplayMode,
                        setMode: @escaping (CommandemDiff.Mode) -> Void,
                        setDisplay: @escaping (CommandemDiff.DisplayMode) -> Void,
                        filterPaths: @escaping () -> Void,
                        review: (() -> Void)? = nil) -> [ContextMenuEntry<DiffMenuActionID>] {
        // The same model setters used by the segmented pickers. Mode's existing
        // didSet owns refresh; nothing here reads or transforms patch bytes.
        var entries: [ContextMenuEntry<DiffMenuActionID>] = [
            .submenu(title: "Compare", items: [
                .action(.init(id: .worktree, title: "Worktree", checked: mode == .worktree) { setMode(.worktree) }),
                .action(.init(id: .staged, title: "Staged", checked: mode == .staged) { setMode(.staged) }),
                .action(.init(id: .both, title: "Both", checked: mode == .both) { setMode(.both) })
            ]),
            .submenu(title: "Display", items: [
                .action(.init(id: .unified, title: "Unified", checked: display == .unified) { setDisplay(.unified) }),
                .action(.init(id: .split, title: "Split", checked: display == .split) { setDisplay(.split) })
            ]),
            .separator,
            .action(.init(id: .filterPaths, title: "Filter changed file paths…", action: filterPaths))
        ]
        // Drafts /code-review in a Claude chat (never sends; see ReviewAction).
        if let review { entries.append(.action(.init(id: .review, title: ReviewAction.menuTitle, action: review))) }
        return entries
    }
}

enum InboxMenuActionID: String, ContextMenuActionID {
    case deny, allow, approveRun, openProject, openPR, reviewChanges, reviewed
    var menuIdentifier: String { "inbox.menu." + rawValue }
}

struct InboxFocusedAction {
    let action: ContextMenuAction<InboxMenuActionID>
    let prominent: Bool
    var destructive: Bool { action.id == .deny }
}

enum InboxFocusedActions {
    static func actions(kind: String, recovery: Bool = false, isCurrent: @escaping () -> Bool,
                        perform: @escaping (InboxMenuActionID) -> Void) -> [InboxFocusedAction] {
        // Keep the current focused bar's exact order, label and default action.
        let specs: [(InboxMenuActionID, String, Bool)]
        if recovery {
            specs = [(.openProject, "Open project", false), (.reviewed, "Reviewed", true)]
        } else {
            switch kind {
            case "approval": specs = [(.deny, "Deny", false), (.allow, "Allow", true)]
            case "plan": specs = [(.approveRun, "Approve run", true)]
            case "review": specs = [(.openProject, "Open project", false), (.openPR, "Open PR", true)]
            case "killed", "run": specs = [(.openProject, "Open project", false), (.reviewChanges, "Review changes", true)]
            default: specs = [(.openProject, "Open project", true)]
            }
        }
        return specs.map { id, title, prominent in
            InboxFocusedAction(action: .init(id: id, title: title,
                disabledReason: isCurrent() ? nil : "This item is no longer the current focused inbox item.") {
                // A native menu can outlive a refresh or focus change. Reuse
                // the captured observation only while it still owns focus.
                guard isCurrent() else { return }
                perform(id)
            }, prominent: prominent)
        }
    }
}
