import Foundation

// The Fleet section of the Bridge (Mission m-fd46e6ce): one card per project,
// grouped the way the sidebar groups them, showing what the sidebar row does
// not: the current Mission's progress and the project's checks. A project
// with items waiting on you shows a count badge rather than repeating them
// (they are already cards in Waiting on you).
//
// Sources, all already loaded by the app: the project snapshot
// (model.projects: bucket, group, identity, checks, last action) and the
// roadmap board Home used to load (`roadmap --board --json`). Pure: the pane
// maps those into BridgeFleetProject on its poll; nothing here reads a model.

/// The project's live state, from Go's bucket (contract/vocab.json `buckets`).
enum BridgeFleetState: String, Equatable {
    case needsYou, working, idle, error

    static func from(bucket: String?, error: Bool) -> BridgeFleetState {
        if error { return .error }
        switch bucket {
        case "attention": return .needsYou
        case "active": return .working
        default: return .idle
        }
    }

    var label: String {
        switch self {
        case .needsYou: return "Needs you"
        case .working: return "Working"
        case .idle: return "Idle"
        case .error: return "Error"
        }
    }

    var rank: Int {
        switch self {
        case .needsYou: return 0
        case .error: return 1
        case .working: return 2
        case .idle: return 3
        }
    }
}

struct BridgeMissionProgress: Equatable {
    let title: String
    let done: Int?
    let total: Int?
}

/// One project as the Bridge needs it (mapped from CommandemProject on the poll).
struct BridgeFleetProject: Equatable, Identifiable {
    let name: String
    /// The user's group, nil when ungrouped.
    var group: String? = nil
    var bucket: String? = nil
    var error = false
    var emoji: String? = nil
    var imagePath: String? = nil
    var colorHex: String? = nil
    var monogram: String? = nil
    /// RFC3339 of the freshest known activity (activityDate), nil when none.
    var lastActivity: String? = nil
    var lastSummary: String? = nil
    /// nil = the project declares no check or none ran.
    var checksPassing: Int? = nil
    var checksFailing: Int? = nil
    /// The first Mission in `now`, nil when the board has none for this project.
    var mission: BridgeMissionProgress? = nil
    var id: String { name }

    var state: BridgeFleetState { BridgeFleetState.from(bucket: bucket, error: error) }

    var avatar: ProjectAvatar {
        ProjectAvatar(emoji: emoji, imagePath: imagePath, colorHex: colorHex,
                      monogram: monogram ?? String(name.prefix(1)).uppercased(), size: 22)
    }
}

struct BridgeFleetCard: Equatable, Identifiable {
    let project: BridgeFleetProject
    /// Items of this project in Waiting on you.
    let waiting: Int
    var id: String { project.name }
}

struct BridgeFleetGroup: Equatable, Identifiable {
    let title: String
    let cards: [BridgeFleetCard]
    var id: String { title }
}

enum BridgeFleet {
    /// Project cards shown before "Show all" opens the projects list.
    static let cardCap = 12
    static let ungrouped = "Ungrouped"

    /// The first `now` Mission per project, in board order.
    static func currentMissions(_ missions: [CommandemRoadmapBoard.Mission]) -> [String: BridgeMissionProgress] {
        var out: [String: BridgeMissionProgress] = [:]
        for m in missions.sorted(by: { ($0.project, $0.index) < ($1.project, $1.index) })
        where m.status == "now" && out[m.project] == nil {
            out[m.project] = BridgeMissionProgress(title: m.title, done: m.tasksDone, total: m.tasksTotal)
        }
        return out
    }

    /// Groups in sidebar order and the capped cards. With user groups the
    /// groups are those names (Ungrouped last); without, the sidebar's bucket
    /// groups: Needs you, Active, Idle. Inside a group: waiting first, then
    /// state, then most recent activity, then name.
    static func groups(_ projects: [BridgeFleetProject], scope: BridgeScope, waiting: [String: Int],
                       cap: Int) -> (groups: [BridgeFleetGroup], total: Int, hidden: Int) {
        let scoped = projects.filter { scope.project == nil || $0.name == scope.project }
        let userGroups = scoped.contains { !($0.group ?? "").isEmpty }
        func groupTitle(_ p: BridgeFleetProject) -> String {
            if userGroups { return (p.group ?? "").isEmpty ? ungrouped : p.group! }
            switch p.state {
            case .needsYou, .error: return "Needs you"
            case .working: return "Active"
            case .idle: return "Idle"
            }
        }
        func order(_ title: String) -> (Int, String) {
            if userGroups { return (title == ungrouped ? 1 : 0, title) }
            return (["Needs you", "Active", "Idle"].firstIndex(of: title) ?? 3, title)
        }
        let cards = scoped.map { BridgeFleetCard(project: $0, waiting: waiting[$0.name] ?? 0) }
        let sorted = cards.sorted { a, b in
            let (ga, gb) = (order(groupTitle(a.project)), order(groupTitle(b.project)))
            if ga != gb { return ga < gb }
            if (a.waiting > 0) != (b.waiting > 0) { return a.waiting > 0 }
            if a.project.state.rank != b.project.state.rank { return a.project.state.rank < b.project.state.rank }
            let (ta, tb) = (a.project.lastActivity ?? "", b.project.lastActivity ?? "")
            if ta != tb { return ta > tb }
            return a.project.name < b.project.name
        }
        let shown = Array(sorted.prefix(cap))
        var groups: [BridgeFleetGroup] = []
        for card in shown {
            let title = groupTitle(card.project)
            if let i = groups.firstIndex(where: { $0.title == title }) {
                groups[i] = BridgeFleetGroup(title: title, cards: groups[i].cards + [card])
            } else {
                groups.append(BridgeFleetGroup(title: title, cards: [card]))
            }
        }
        return (groups, sorted.count, sorted.count - shown.count)
    }
}
