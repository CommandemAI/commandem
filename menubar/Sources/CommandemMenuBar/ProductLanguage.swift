import Foundation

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

    var title: String {
        switch self {
        case .commandCenter: "Command Center"
        case .matrix: "Matrix"
        case .monitor: "Monitor"
        case .replay: "Replay"
        case .experiments: "Experiments"
        case .automations: "Automations"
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
        }
    }
}
