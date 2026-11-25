import SwiftUI

/// The Fleet Overview's tiles and cards (Mission m-8ec4342f), computed in
/// pure functions over the decoded `fleet --json` rows so no body derives
/// anything. Unknown is never drawn as zero: before the first read the value
/// is "...", after a failed read with nothing cached it is "Unknown".
enum FleetOverview {
    enum Read: Equatable { case loading, loaded, failed }

    static func tiles(nodes: [FleetAreaNode], squadrons: [FleetAreaActiveSwarm], read: Read) -> [OverviewTile] {
        func value(_ n: Int) -> (String, Bool) {
            switch read {
            case .loading: return ("...", true)
            case .failed: return nodes.isEmpty && squadrons.isEmpty ? ("Unknown", true) : (String(n), false)
            case .loaded: return (String(n), false)
            }
        }
        let up = nodes.filter { $0.reachable == true }.count
        let down = nodes.filter { $0.reachable == false }.count
        let runs = nodes.reduce(0) { $0 + ($1.runs ?? 0) }
        let upV = value(up), downV = value(down), runsV = value(runs), sqV = value(squadrons.count)
        let failedHelp = read == .failed ? "The fleet read failed, so this may be out of date." : nil
        return [
            OverviewTile(id: "outposts-up", label: "Outposts up", value: upV.0,
                         detail: nodes.isEmpty ? "Runs execute on This Mac" : "of \(nodes.count)",
                         systemImage: "network", tone: .neutral, unknown: upV.1 || up == 0, help: failedHelp),
            OverviewTile(id: "outposts-down", label: "Outposts down", value: downV.0,
                         detail: down == 0 ? "none unreachable" : "unreachable",
                         systemImage: "exclamationmark.triangle", tone: down > 0 ? .failed : .neutral,
                         unknown: downV.1 || down == 0, help: failedHelp),
            OverviewTile(id: "outpost-runs", label: "Runs on Outposts", value: runsV.0,
                         detail: "running now", systemImage: "waveform",
                         tone: .neutral, unknown: runsV.1 || runs == 0, help: failedHelp),
            OverviewTile(id: "squadrons", label: "Active squadrons", value: sqV.0,
                         detail: squadrons.isEmpty ? "none running" : "open the Squadrons tab",
                         systemImage: "person.3", tone: .neutral, unknown: sqV.1 || squadrons.isEmpty,
                         destinationLabel: squadrons.isEmpty ? nil : "Squadrons", help: failedHelp),
        ]
    }

    /// One card per Outpost that has an error or a run; the rest fold into a
    /// quiet line. Capped at six, the shared card cap.
    static let cardCap = 6

    static func cardNodes(_ nodes: [FleetAreaNode]) -> (cards: [FleetAreaNode], hidden: Int, quiet: Int) {
        let busy = nodes.filter { ($0.error ?? "").isEmpty == false || ($0.runs ?? 0) > 0 || $0.reachable == false }
        return (Array(busy.prefix(cardCap)), max(0, busy.count - cardCap), nodes.count - busy.count)
    }
}
