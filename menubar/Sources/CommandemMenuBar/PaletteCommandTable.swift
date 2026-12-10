import Foundation

/// One static command-palette row: a visible title and the window command it
/// sends. The window turns each row into a `PaletteCommand` that queues the
/// command, so every row goes through the same dispatch as menus and saved
/// shortcuts. Command strings are frozen (saved shortcuts use them).
struct PaletteRow: Equatable {
    let title: String
    let command: String
}

/// The app-level palette rows, in display order. The window appends workspace
/// and user-defined commands after these. `PaletteTableTests` pins that every
/// routable work pane and every sheet command has a row here.
enum PaletteTable {
    static let rows: [PaletteRow] = [
        PaletteRow(title: "All projects", command: "palette:overview"),
        PaletteRow(title: "Notifications (everything that needs you)", command: "notifications"),
        PaletteRow(title: "Week (weekly review)", command: "week"),
        PaletteRow(title: "Peer review workspace", command: "reviews"),
        PaletteRow(title: "Credentials", command: "credentials"),
        PaletteRow(title: "Fleet terminal (⌥⌘T)", command: "fleetTerminal"),
        PaletteRow(title: "Plan", command: "roadmapBoard"),
        PaletteRow(title: "Bots", command: WorkPane.bots.command),
        PaletteRow(title: ProductWorkspace.bridge.title, command: "bridge"),
        PaletteRow(title: ProductWorkspace.review.title, command: "review"),
        PaletteRow(title: "Runner settings", command: "runner"),
        // Review C3: "Broadcast" IS the home inlet -- one canonical
        // broadcast surface, so every entry point focuses it.
        PaletteRow(title: "Broadcast (run/queue/goal across projects)", command: "broadcast"),
        PaletteRow(title: "Announce to active chats", command: "announce"),
        PaletteRow(title: "Run signals", command: "runMonitor"),
        PaletteRow(title: ProductPaneName.gitAcrossProjects, command: "gitRollup"),
        PaletteRow(title: ProductPaneName.standingDirectives, command: "brief"),
        PaletteRow(title: "Engineering health (\(ProductWorkspace.monitor.title))", command: "health"),
        PaletteRow(title: ProductWorkspace.monitor.title, command: "monitor"),
        PaletteRow(title: ProductWorkspace.automations.title, command: "automations"),
        PaletteRow(title: ProductWorkspace.experiments.title, command: "experiments"),
        PaletteRow(title: "Discover recipes", command: "discover"),
        PaletteRow(title: ProductWorkspace.fleet.title + " (nodes, swarms)", command: "fleet"),
        PaletteRow(title: ProductWorkspace.matrix.title + " (cross-project relationships)", command: "allGraph"),
        PaletteRow(title: "Provider usage", command: "usage"),
        PaletteRow(title: "Configure Profiles", command: ConfigurationDestination.profiles.windowCommand),
        PaletteRow(title: "Configure Loadouts", command: ConfigurationDestination.loadouts.windowCommand),
        PaletteRow(title: "Launch squadron…", command: "launchSquadron"),
        PaletteRow(title: "Configure Security", command: ConfigurationDestination.security.windowCommand),
        PaletteRow(title: "All Settings", command: ConfigurationDestination.allSettings.windowCommand),
        PaletteRow(title: "Activity chart", command: "insights"),
        PaletteRow(title: "Log", command: "activity"),
        PaletteRow(title: "Tool approvals", command: "approvals"),
        PaletteRow(title: "Review inbox", command: "inbox"),
        PaletteRow(title: "Run receipts", command: "receipts"),
        PaletteRow(title: "Add project…", command: "add"),
        PaletteRow(title: "Import from a folder…", command: "importFolder"),
        PaletteRow(title: "New group…", command: "newGroup"),
        PaletteRow(title: "Manage groups…", command: "manageGroups"),
        PaletteRow(title: "Save current view…", command: "saveWorkspace"),
        PaletteRow(title: "Saved Views…", command: "savedViews"),
        PaletteRow(title: "New project (guided)", command: "guidedNew"),
        PaletteRow(title: "What's new", command: "changelog"),
        PaletteRow(title: "Guide (help / concepts)", command: "help"),
        PaletteRow(title: "Keyboard shortcuts", command: "shortcuts"),
        PaletteRow(title: "Toggle current / condensed sidebar", command: "sidebar:toggle"),
        PaletteRow(title: "Toggle second pane", command: "toggleSecondPane"),
        PaletteRow(title: "Maximize or restore the focused pane", command: "pane:toggleMaximize"),
        PaletteRow(title: "Next active Guard member", command: "guard:next"),
        PaletteRow(title: "Previous active Guard member", command: "guard:prev"),
    ]

    /// Work panes with no palette row of their own, each with the reason.
    static let paneExemptions: [WorkPane: String] = [
        .agents: "alias: the command routes to the Bridge, which has a row",
        .usage: "reached from Provider usage (Bridge > Providers > Usage details)",
        .branchReview: "replaced by Review; the frozen reviewMerge command is for deep links",
        .replay: "needs a run id; opened from a run, never bare",
        .context: "needs a run id; opened from a run, never bare",
    ]

    /// Commands that open a sheet or dialog rather than a pane. Every one needs
    /// a palette row. Each must still be a real `case` in the window handler
    /// (the test checks), so this list cannot drift into fiction.
    static let sheetCommands: [String] = [
        "add", "importFolder", "guidedNew", "launchSquadron", "changelog",
        "manageGroups", "newGroup", "shortcuts", "help", "savedViews", "saveWorkspace",
    ] + ConfigurationDestination.allCases.map(\.windowCommand)
}
