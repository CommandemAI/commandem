import Foundation

// Bridge command view (Mission m-e1371166): what every lane, squadron,
// Campaign and Mission across the fleet is doing, on the main Bridge.
// Trigger: the owner asked (2026-11-25) for this at a glance instead of the
// coordinator compiling it by hand. Data: one verb,
// `commandem projects dashboard --fleet --json` (contract/bridge-view.md),
// read off the main actor by BridgeCommandLoader on the Bridge's existing
// refresh cadence. This file is pure: wire shapes, the derived rows, the
// ordering and the caps. Nothing here shells out or reads a file.
//
// Honesty rules held here: every wire field is optional, so a partial or
// older payload still decodes; a missing fact prints "Not reported", never a
// guess; a partial source is named next to the counts it can lower.

// MARK: wire (contract/bridge-view.md, schema_version 1)

struct FleetSourceJSON: Decodable, Equatable {
    var status: String? = nil
    var as_of: String? = nil
    var reason: String? = nil
}

struct FleetLaneJSON: Decodable, Equatable {
    var id: String? = nil
    var kind: String? = nil
    var name: String? = nil
    var project: String? = nil
    var agent: String? = nil
    var model: String? = nil
    var status: String? = nil
    var current_task: String? = nil
    var mission_ref: String? = nil
    var last_result: String? = nil
    var last_update: String? = nil
    var age_seconds: Int? = nil
    var chat_address: String? = nil
    var workbench: String? = nil
}

struct FleetSquadronJSON: Decodable, Equatable {
    var id: String? = nil
    var title: String? = nil
    var project: String? = nil
    var mission_ref: String? = nil
    var summary: SquadronSummaryJSON? = nil
    var overlaps: [SquadronOverlapJSON]? = nil
}

struct FleetCampaignJSON: Decodable, Equatable {
    var id: String? = nil
    var title: String? = nil
    var project: String? = nil
    var done: Int? = nil
    var total: Int? = nil
    var due: String? = nil
    var deadline_state: String? = nil
    var at_risk: Bool? = nil
}

struct FleetMissionJSON: Decodable, Equatable {
    var id: String? = nil
    var title: String? = nil
    var project: String? = nil
    var done: Int? = nil
    var total: Int? = nil
    var owning_lane: String? = nil
    var last_update: String? = nil
}

struct FleetUpdateJSON: Decodable, Equatable {
    var at: String? = nil
    var kind: String? = nil
    var project: String? = nil
    var ref: String? = nil
    var summary: String? = nil
}

struct BridgeFleetViewJSON: Decodable, Equatable {
    var lanes: [FleetLaneJSON]? = nil
    var squadrons: [FleetSquadronJSON]? = nil
    var campaigns: [FleetCampaignJSON]? = nil
    var missions: [FleetMissionJSON]? = nil
    var updates: [FleetUpdateJSON]? = nil
    var updates_has_more: Bool? = nil
    var busy: Int? = nil
    var waiting_on_you: Int? = nil
    var sources: [String: FleetSourceJSON]? = nil
}

struct BridgeFleetPayloadJSON: Decodable, Equatable {
    var schema_version: Int? = nil
    var observed_at: String? = nil
    var bridge_view: BridgeFleetViewJSON? = nil
}

/// One read of the fleet view. nil on the input means not read yet (loading).
enum BridgeCommandSource: Equatable {
    case ok(BridgeFleetViewJSON)
    case unavailable(String)

    static let supportedSchema = 1

    /// Decode `projects dashboard --fleet --json` output. A newer schema or an
    /// undecodable payload is unavailable, never an empty fleet.
    static func decode(ok: Bool, output: String) -> BridgeCommandSource {
        guard ok else { return .unavailable("the fleet view could not be read") }
        guard let data = output.data(using: .utf8),
              let payload = try? JSONDecoder().decode(BridgeFleetPayloadJSON.self, from: data),
              let view = payload.bridge_view else { return .unavailable("the fleet view could not be decoded") }
        if let v = payload.schema_version, v > supportedSchema {
            return .unavailable("the fleet view is schema \(v); this app reads schema \(supportedSchema)")
        }
        return .ok(view)
    }
}

extension BridgeCommandSource {
    /// A failed refresh keeps the last good fleet view; with none, it says so.
    static func merged(fresh: BridgeCommandSource, previous: BridgeCommandSource?) -> BridgeCommandSource {
        if case .unavailable = fresh, case .ok? = previous { return previous! }
        return fresh
    }
}

/// The read itself. Runs the CLI through the shared capture helper and decodes
/// off the main actor, so a render path never waits on it.
enum BridgeCommandLoader {
    static func load(commandemPath: String?) async -> BridgeCommandSource {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                            ["projects", "dashboard", "--fleet", "--json"], timeout: 30)
        return await Task.detached(priority: .utility) {
            BridgeCommandSource.decode(ok: r.ok, output: r.output)
        }.value
    }
}

// MARK: derived rows

enum BridgeCommandSection: String, Equatable, CaseIterable {
    case lanes, campaigns, missions, updates
    var title: String {
        switch self {
        case .lanes: return "Lanes"
        case .campaigns: return "Active Campaigns"
        case .missions: return "Current Missions"
        case .updates: return "Updates"
        }
    }
}

enum BridgeLaneStatus: Equatable {
    case waitingOwner, running, blocked, waitingBuildSlot, stale, dead, idle, done, stopped, notReported
    case other(String)

    init(_ raw: String?) {
        switch raw {
        case "waiting_owner"?: self = .waitingOwner
        case "running"?: self = .running
        case "blocked"?: self = .blocked
        case "waiting_build_slot"?: self = .waitingBuildSlot
        case "stale"?: self = .stale
        case "dead"?: self = .dead
        case "idle"?: self = .idle
        case "done"?: self = .done
        case "stopped"?: self = .stopped
        case nil, "not_reported"?, ""?: self = .notReported
        case let other?: self = .other(other)
        }
    }

    var label: String {
        switch self {
        case .waitingOwner: return "Waiting on you"
        case .running: return "Running"
        case .blocked: return "Blocked"
        case .waitingBuildSlot: return "Waiting for a build slot"
        case .stale: return "Stale"
        case .dead: return "Not responding"
        case .idle: return "Idle"
        case .done: return "Done"
        case .stopped: return "Stopped"
        case .notReported: return "Not reported"
        case .other(let s): return s.replacingOccurrences(of: "_", with: " ").capitalized
        }
    }

    var tone: DashTone {
        switch self {
        case .waitingOwner, .blocked, .stale: return .needsYou
        case .dead: return .failed
        case .running: return .info
        default: return .neutral
        }
    }

    /// A live lane is one that reported a state other than finished or silent.
    var isLive: Bool {
        switch self {
        case .done, .stopped, .notReported: return false
        default: return true
        }
    }

    var order: Int {
        switch self {
        case .waitingOwner: return 0
        case .running: return 1
        case .blocked: return 2
        case .waitingBuildSlot: return 3
        case .stale: return 4
        case .dead: return 5
        case .idle: return 6
        default: return 7
        }
    }
}

struct BridgeLaneRow: Equatable, Identifiable {
    let id: String
    let name: String
    let project: String
    let agentLine: String
    let status: BridgeLaneStatus
    let task: String
    /// Durable `Project@m-xxxxxxxx`, or nil when no Mission is linked.
    let missionRef: String?
    let result: String
    let age: String
    var actions: [BridgeAction] = []
    /// "Skipper (claude-4)" when the lane has a profile; nil keeps `name`.
    var displayName: String? = nil
    /// The profile's full tag set, for hover and the profile page.
    var tagHelp: String? = nil
    var shownName: String { displayName ?? name }
    /// Show-all document line.
    var documentLine: String {
        "\(shownName) · \(project) · \(status.label) · \(task) · Mission \(missionRef ?? "not linked") · Last \(result) · \(age)"
    }
}

struct BridgeCampaignRow: Equatable, Identifiable {
    enum Risk: Equatable { case none, atRisk, late, notReported }
    let id: String
    let title: String
    let project: String
    let done: Int
    let total: Int
    let due: String?
    let risk: Risk
    var fraction: Double { total > 0 ? min(1, Double(done) / Double(total)) : 0 }
    var progressText: String { "\(done) of \(total) Missions done" }
    var dueText: String { due.map { "Due " + $0 } ?? "No due date" }
    var documentLine: String {
        var parts = [title, project, progressText, dueText]
        switch risk {
        case .atRisk: parts.append("At risk")
        case .late: parts.append("Late")
        case .notReported: parts.append("Risk not reported")
        case .none: break
        }
        return parts.joined(separator: " · ")
    }
}

struct BridgeMissionRow: Equatable, Identifiable {
    let id: String
    let title: String
    let project: String
    let done: Int
    let total: Int
    /// Lane id (`sq-xxxx/claude-2`) of the unique explicit owner, or nil.
    let owningLane: String?
    let updateAge: String?
    var fraction: Double { total > 0 ? min(1, Double(done) / Double(total)) : 0 }
    var progressText: String { total > 0 ? "\(done) of \(total) tasks done" : "No tasks recorded" }
    var ownerText: String {
        guard let lane = owningLane, !lane.isEmpty else { return "No lane linked" }
        return "Lane " + (lane.split(separator: "/").last.map(String.init) ?? lane)
    }
    var updateText: String { updateAge.map { "Updated " + $0 } ?? "Update time not reported" }
    var documentLine: String { [title, project, progressText, ownerText, updateText].joined(separator: " · ") }
}

struct BridgeUpdateRow: Equatable, Identifiable {
    let id: String
    let age: String
    let kind: String
    let project: String
    let summary: String
    var line: String { "\(age) · \(project) · \(kind): \(summary)" }
}

/// The fleet view as the Bridge draws it. Built once per input change.
struct BridgeCommand: Equatable {
    var laneHeader: String
    var laneNote: String?
    var lanes: [BridgeLaneRow]
    var notReporting: Int
    var campaigns: [BridgeCampaignRow]
    var atRisk: Int
    var late: Int
    var missions: [BridgeMissionRow]
    var updates: [BridgeUpdateRow]
    var updatesHasMore: Bool
    var updatesNote: String?

    /// Cards before "Show all" for each list; the Updates document line cap.
    static let cardCap = 6
    static let updatesShown = 20
    /// Hard cap of the Show all document, so it stays bounded.
    static let documentCap = 80
    static let laneSources = ["chat_lanes", "squadrons", "workbenches", "approvals", "runs"]

    static func clip(_ s: String, _ n: Int) -> String {
        let one = s.replacingOccurrences(of: "\n", with: " ").trimmingCharacters(in: .whitespaces)
        return one.count > n ? String(one.prefix(n - 1)) + "\u{2026}" : one
    }

    private static func text(_ s: String?) -> String? {
        guard let s = s?.trimmingCharacters(in: .whitespacesAndNewlines), !s.isEmpty else { return nil }
        return s
    }

    static func displayAgent(_ agent: String?) -> String? {
        guard let a = text(agent) else { return nil }
        return ChatAgentPrefs.label(a)
    }

    static func build(_ view: BridgeFleetViewJSON, scope: BridgeScope, now: Date,
                      names: AgentNameIndex = .empty) -> BridgeCommand {
        func inScope(_ project: String?) -> Bool { scope.project == nil || project == scope.project }

        // Lanes
        let allLanes = (view.lanes ?? []).filter { inScope($0.project) }
        let liveLanes = allLanes.map { (lane: $0, status: BridgeLaneStatus($0.status)) }.filter { $0.status.isLive }
            .sorted { a, b in
                (a.status.order, a.lane.project ?? "", a.lane.name ?? "", a.lane.id ?? "")
                    < (b.status.order, b.lane.project ?? "", b.lane.name ?? "", b.lane.id ?? "")
            }
        let laneRows = liveLanes.map { laneRow($0.lane, status: $0.status, now: now, names: names) }
        let notReporting = allLanes.filter { BridgeLaneStatus($0.status) == .notReported }.count
        let busy: Int
        let waiting: Int
        if scope.project == nil, let b = view.busy, let w = view.waiting_on_you {
            busy = b; waiting = w
        } else {
            busy = allLanes.filter { BridgeLaneStatus($0.status) == .running }.count
            waiting = allLanes.filter { BridgeLaneStatus($0.status) == .waitingOwner }.count
        }
        let partial = laneSources.compactMap { name -> String? in
            guard let s = view.sources?[name], let status = s.status, status != "available" else { return nil }
            return name.replacingOccurrences(of: "_", with: " ")
        }
        var laneNote: String?
        if !partial.isEmpty {
            laneNote = "Not fully read (" + partial.joined(separator: ", ") + "), so counts may be low."
        } else if view.sources == nil {
            laneNote = "Source reports were not included, so counts may be incomplete."
        }

        // Campaigns
        let camps = (view.campaigns ?? []).filter { inScope($0.project) }.map(campaignRow)
            .sorted { a, b in
                (riskRank(a.risk), a.due ?? "9999", a.project, a.title) < (riskRank(b.risk), b.due ?? "9999", b.project, b.title)
            }

        // Missions: an owned Mission first, then the freshest update.
        let missions = (view.missions ?? []).filter { inScope($0.project) }
            .sorted { a, b in
                let ao = a.owning_lane != nil ? 0 : 1, bo = b.owning_lane != nil ? 0 : 1
                if ao != bo { return ao < bo }
                let au = a.last_update ?? "", bu = b.last_update ?? ""
                if au != bu { return au > bu }
                return ((a.project ?? ""), (a.title ?? "")) < ((b.project ?? ""), (b.title ?? ""))
            }
            .map { missionRow($0, now: now) }

        // Updates: Go sorts newest first; keep its order, filter by scope.
        let updates = (view.updates ?? []).filter { inScope($0.project) }.enumerated().map { i, u in
            BridgeUpdateRow(id: "\(i):" + (u.ref ?? "") + (u.at ?? ""), age: dashAge(u.at, now: now) ?? "time not reported",
                            kind: updateKind(u.kind), project: u.project ?? "Fleet",
                            summary: clip(text(u.summary) ?? "No summary reported", 200))
        }
        var updatesNote: String?
        if let s = view.sources?["landings"], let status = s.status, status != "available" {
            updatesNote = "Some repository histories could not be read, so recent landings may be missing."
        }
        return BridgeCommand(
            laneHeader: "\(busy) busy, \(waiting) waiting on you", laneNote: laneNote, lanes: laneRows,
            notReporting: notReporting, campaigns: camps,
            atRisk: camps.filter { $0.risk == .atRisk }.count, late: camps.filter { $0.risk == .late }.count,
            missions: missions, updates: Array(updates),
            updatesHasMore: view.updates_has_more == true, updatesNote: updatesNote)
    }

    private static func riskRank(_ r: BridgeCampaignRow.Risk) -> Int {
        switch r { case .late: return 0; case .atRisk: return 1; case .notReported: return 2; case .none: return 3 }
    }

    static func updateKind(_ raw: String?) -> String {
        switch raw {
        case "landing"?: return "Landed"
        case "mission_comment"?: return "Mission note"
        case "lane_beat"?: return "Lane update"
        case "needs_you"?: return "Needs you"
        case let other?: return other.replacingOccurrences(of: "_", with: " ").capitalized
        case nil: return "Update"
        }
    }

    static func laneRow(_ l: FleetLaneJSON, status: BridgeLaneStatus, now: Date,
                        names: AgentNameIndex = .empty) -> BridgeLaneRow {
        let agent = displayAgent(l.agent)
        let model = text(l.model)
        let who: String
        if let agent, let model { who = agent + " · " + model }
        else if let agent { who = agent + " · model not reported" }
        else { who = "Agent not reported" }
        let id = l.id ?? ((l.project ?? "") + "/" + (l.name ?? ""))
        var actions: [BridgeAction] = []
        switch l.kind {
        case "squadron_member"?:
            actions.append(BridgeAction(verb: .openSquadronChat, targetID: id, label: "Open chat"))
            if text(l.workbench) != nil {
                actions.append(BridgeAction(verb: .openSquadronWorkbench, targetID: id, label: "Open workbench"))
            }
        case "chat_lane"?:
            if let project = text(l.project) {
                actions.append(BridgeAction(verb: .openChat, targetID: project, label: "Open chat"))
            }
        default: break
        }
        var age = dashAge(l.last_update, now: now)
        if age == nil, let s = l.age_seconds { age = ProjectDashboardPresentation.age(now.addingTimeInterval(-Double(s)).ISO8601Format(), now: now) }
        var row = BridgeLaneRow(id: id, name: text(l.name) ?? id, project: text(l.project) ?? "Fleet", agentLine: who,
                             status: status, task: clip(text(l.current_task) ?? "Task not reported", 120),
                             missionRef: text(l.mission_ref),
                             result: clip(text(l.last_result) ?? "Not reported", 100),
                             age: age ?? "update time not reported", actions: actions)
        // A squadron member is keyed by its stable id, a chat lane by its current
        // address; a workbench slot or any miss keeps its own name.
        let profile: AgentProfileRow? = l.kind == "squadron_member" ? names.member(text(l.name) ?? "")
            : l.kind == "chat_lane" ? names.lane(address: text(l.chat_address)) : nil
        if let profile {
            row.displayName = AgentNameIndex.label(name: profile.name, handle: row.name)
            row.tagHelp = profile.hoverText
        }
        return row
    }

    static func campaignRow(_ c: FleetCampaignJSON) -> BridgeCampaignRow {
        let state = c.deadline_state ?? ""
        let risk: BridgeCampaignRow.Risk
        if state == "late" { risk = .late }
        else if c.at_risk == true { risk = .atRisk }
        else if c.at_risk == nil, !state.isEmpty, state != "noDeadline" { risk = .notReported }
        else { risk = .none }
        return BridgeCampaignRow(id: (c.project ?? "") + "/" + (c.id ?? c.title ?? ""),
                                 title: clip(text(c.title) ?? "Untitled Campaign", 100), project: text(c.project) ?? "Fleet",
                                 done: max(0, c.done ?? 0), total: max(0, c.total ?? 0), due: text(c.due), risk: risk)
    }

    static func missionRow(_ m: FleetMissionJSON, now: Date) -> BridgeMissionRow {
        BridgeMissionRow(id: (m.project ?? "") + "/" + (m.id ?? m.title ?? ""),
                         title: clip(text(m.title) ?? "Untitled Mission", 100), project: text(m.project) ?? "Fleet",
                         done: max(0, m.done ?? 0), total: max(0, m.total ?? 0), owningLane: text(m.owning_lane),
                         updateAge: dashAge(m.last_update, now: now))
    }
}
