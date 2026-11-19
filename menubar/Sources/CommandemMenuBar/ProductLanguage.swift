import Foundation

/// One name per pane, used by its menu item, its pane title and its row in the
/// shortcut list. Three spellings of each had drifted apart ("Git rollup",
/// "Git Rollup…", "Git across projects"; "Directives", "Standing Directives");
/// ProductPaneNameTests fails when a site stops reading from here. Internal
/// ids (gitRollup, brief) and commands are unchanged.
enum ProductPaneName {
    static let gitAcrossProjects = "Git across projects"
    static let standingDirectives = "Standing Directives"
}

/// Canonical names and first-use explanations for Commandem's distinctive
/// workspaces. Routes and stored identifiers deliberately live elsewhere:
/// product language may evolve without orphaning a shortcut or preference.
enum ProductWorkspace: String, CaseIterable {
    case commandCenter
    case matrix
    case monitor
    case replay
    case experiments
    case automations
    // Mission m-7aaf3a41 (Swarms workspace, S13): the standing capacity view
    // (nodes, surfaces) peered with the per-launch Swarm record view. See
    // docs/design-swarms-workspace.md section 1 for why Swarm and Fleet are
    // distinct concepts rendered on one surface.
    case fleet
    case bridge
    case review

    var title: String {
        switch self {
        case .commandCenter: "Command Center"
        case .matrix: "Matrix"
        case .monitor: "All signals"
        case .replay: "Replay"
        case .experiments: "Experiments"
        case .automations: "Automations"
        case .fleet: "Fleet"
        case .bridge: "Bridge"
        case .review: "Review"
        }
    }

    var explanation: String {
        switch self {
        case .commandCenter: "Home and work that needs you"
        case .matrix: "Conversations and handoffs across projects and agents"
        case .monitor: "Health, activity, and recovery"
        case .replay: "What happened and why it is known"
        case .experiments: "Test agents, gates, and workflows"
        case .automations: "Why work starts and what it may affect"
        case .fleet: "Capacity across nodes, and bounded fan-outs you launched"
        case .bridge: "What is waiting, broken, running and queued"
        case .review: "Finished work to merge, reject or debrief"
        }
    }

    var systemImage: String {
        switch self {
        case .commandCenter: "square.stack.3d.up"
        case .matrix: "point.3.connected.trianglepath.dotted"
        case .monitor: "antenna.radiowaves.left.and.right"
        case .replay: "timeline.selection"
        case .experiments: "flask"
        case .automations: "bolt.badge.clock"
        case .fleet: "gauge.with.dots.needle.67percent"
        case .bridge: "dial.medium"
        case .review: "checkmark.rectangle.stack"
        }
    }
}
