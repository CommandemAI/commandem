import Foundation

// Squadron data for the Bridge (docs/design-squadron-view.md section 3, unit 3).
//
// Go derives everything shown here (`commandem squadron ls --json`: staleness,
// overlap, grade, wait position). Swift decodes it and lays it out. The one
// thing Swift does is the fold: matching a run to a member so the run shows once.
// Receipts' `squadron_ref` is not available yet, so the match is by run id, then
// by branch, the same keys units 1 and 2 use.

/// One member of `squadron ls --json` (internal/squadron MemberView).
struct SquadronMemberJSON: Decodable, Equatable, Identifiable {
    struct Commit: Decodable, Equatable {
        var sha: String = ""
        var subject: String? = nil
        var at: String? = nil
        enum CodingKeys: String, CodingKey { case sha, subject, at }
        init(from d: Decoder) throws {
            let c = try d.container(keyedBy: CodingKeys.self)
            sha = try c.decodeIfPresent(String.self, forKey: .sha) ?? ""
            subject = try c.decodeIfPresent(String.self, forKey: .subject)
            at = try c.decodeIfPresent(String.self, forKey: .at)
        }
    }
    struct Grade: Decodable, Equatable {
        var state: String = ""
        var label: String = ""
        enum CodingKeys: String, CodingKey { case state, label }
        init(from d: Decoder) throws {
            let c = try d.container(keyedBy: CodingKeys.self)
            state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
            label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        }
    }
    let id: String
    var role: String? = nil
    var agent: String? = nil
    var model: String? = nil
    var task: String? = nil
    var status: String? = nil
    var staleness: String? = nil
    var why: String? = nil
    var silent_seconds: Int? = nil
    var model_source: String? = nil
    var session_id: String? = nil
    var chat_address: String? = nil
    var workbench_dir: String? = nil
    var account: String? = nil
    var track: [TrackSpan]? = nil

    struct TrackSpan: Decodable, Equatable {
        let from: String
        let to: String
        let status: String
    }
    var heartbeat_at: String? = nil
    var ahead: Int? = nil
    var behind: Int? = nil
    var dirty: Bool? = nil
    var stop_mode: String? = nil
    var blocked_reason: String? = nil
    /// Go-decided "needs me" (internal/squadron MemberView.NeedsOwner; additive).
    var needs_owner: Bool? = nil
    var run_id: String? = nil
    var branch: String? = nil
    var git_branch: String? = nil
    var in_process: Bool? = nil
    var wait_position: Int? = nil
    var wait_of: Int? = nil
    var last_commit: Commit? = nil
    var grade: Grade? = nil
    var fail_first: String? = nil
    var claimed_done: Bool? = nil
    var dismissed: Bool? = nil
    var left_at: String? = nil
    var departure_head: String? = nil
    /// Workbench facts gathered in Go (`squadron show --json` only; additive).
    var workspace: Workspace? = nil
    /// Standing-squadron duty (additive, schema 15): active, standby or parked;
    /// empty reads active. Since when, and why, as Go recorded them.
    var duty: String? = nil
    var duty_since: String? = nil
    var duty_reason: String? = nil

    struct Workspace: Decodable, Equatable {
        struct Commit: Decodable, Equatable { var subject: String = ""; var at: String? = nil }
        struct Build: Decodable, Equatable { var label: String? = nil; var running: Bool = false }
        var dir: String? = nil
        var branch: String? = nil
        var ahead: Int? = nil
        var behind: Int? = nil
        var dirty_count: Int? = nil
        var last_commit: Commit? = nil
        var build: Build? = nil
        var reason: String? = nil
        var state: String? = nil
    }

    var statusVocab: SquadronMemberStatusVocab { SquadronMemberStatusVocab.from(status) }
    var dutyVocab: SquadronMemberDutyVocab { SquadronMemberDutyVocab.from(duty) }
    var stalenessVocab: SquadronStalenessVocab? { staleness.flatMap(SquadronStalenessVocab.init(rawValue:)) }
    /// A member that has not left and has not been dismissed.
    var isLive: Bool { (left_at ?? "").isEmpty && dismissed != true }
}

struct SquadronOverlapJSON: Decodable, Equatable {
    var members: [String] = []
    var claims: [String]? = nil
    var paths: [String]? = nil
    var reserved: [String]? = nil
    enum CodingKeys: String, CodingKey { case members, claims, paths, reserved }
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        members = try c.decodeIfPresent([String].self, forKey: .members) ?? []
        claims = try c.decodeIfPresent([String].self, forKey: .claims)
        paths = try c.decodeIfPresent([String].self, forKey: .paths)
        reserved = try c.decodeIfPresent([String].self, forKey: .reserved)
    }
}

struct SquadronOverlapFileJSON: Decodable, Equatable {
    let path: String
    let members: [String]
    let reserved: Bool?
}

struct SquadronLandingStepJSON: Decodable, Equatable {
    let member: String
    let rank: Int
    let shared_files: Int
    let ready: Bool
    let why: String
}

struct SquadronSummaryJSON: Decodable, Equatable {
    var members: Int = 0
    var live: Int = 0
    var running: Int = 0
    var waiting_build_slot: Int = 0
    var waiting_owner: Int = 0
    var blocked: Int = 0
    var done: Int = 0
    var stopped: Int = 0
    var stale: Int = 0
    var dead: Int = 0
    var overlaps: Int = 0
    /// Off-duty members of a standing squadron (additive, schema 15).
    var standby: Int = 0
    var parked: Int = 0
    init() {}
    enum CodingKeys: String, CodingKey {
        case members, live, running, waiting_build_slot, waiting_owner, blocked, done, stopped, stale, dead, overlaps, standby, parked
    }
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        func n(_ k: CodingKeys) throws -> Int { try c.decodeIfPresent(Int.self, forKey: k) ?? 0 }
        members = try n(.members); live = try n(.live); running = try n(.running)
        waiting_build_slot = try n(.waiting_build_slot); waiting_owner = try n(.waiting_owner)
        blocked = try n(.blocked); done = try n(.done); stopped = try n(.stopped)
        stale = try n(.stale); dead = try n(.dead); overlaps = try n(.overlaps)
        standby = try n(.standby); parked = try n(.parked)
    }
}

struct SquadronPlannedTaskJSON: Decodable, Equatable, Identifiable {
    let ref: String
    let task_id: String?
    let title: String
    let state: String?
    let claimed_by: String?
    let claimed_at: String?
    let attempts: Int?
    let done_at: String?
    let result: String?

    var id: String { ref }
    var boardState: SquadronTaskStateVocab { state.flatMap(SquadronTaskStateVocab.init(rawValue:)) ?? .pending }
}

struct SquadronQueueJSON: Decodable, Equatable {
    let enabled: Bool
    let paused_at: String?
    let pause_reason: String?
    let consecutive_failures: Int?
    let finished_at: String?
}

struct SquadronOriginMoveJSON: Decodable, Equatable {
    let from_address: String?
    let from_tab: String?
    let to_tab: String?
    let to_label: String?
}

struct SquadronEventJSON: Decodable, Equatable {
    let seq: Int?
    let kind: String
    let detail: String?
    let origin_move: SquadronOriginMoveJSON?
    var eventKind: SquadronEventVocab? { SquadronEventVocab(rawValue: kind) }
}

/// One squadron of `squadron ls --json` (internal/squadron View).
struct SquadronJSON: Decodable, Equatable, Identifiable {
    let id: String
    var title: String = ""
    var project: String = ""
    var mission_ref: String? = nil
    var coordinator: String? = nil
    /// Go-resolved coordinator now (internal/squadron View.CurrentCoordinator): the latest
    /// hand-off's target. `coordinator` stays the frozen creation-time value.
    var current_coordinator: String? = nil
    var origin_chat: String? = nil
    var origin_chat_tab: String? = nil
    var created_at: String? = nil
    var finished_at: String? = nil
    var open: Bool? = nil
    /// The Admiral's staff board: kept open until explicitly closed (additive Go field).
    var standing: Bool? = nil
    var queue: SquadronQueueJSON? = nil
    var planned_tasks: [SquadronPlannedTaskJSON] = []
    var events: [SquadronEventJSON] = []
    var members: [SquadronMemberJSON] = []
    var overlaps: [SquadronOverlapJSON]? = nil
    var summary: SquadronSummaryJSON? = nil
    var overlap_files: [SquadronOverlapFileJSON] = []
    var landing_order: [SquadronLandingStepJSON] = []
    var coordinator_silent: String? = nil
    struct AutoCloseBlocker: Decodable, Equatable {
        let member: String
        let reason: String
    }
    struct AutoCloseDeferral: Decodable, Equatable {
        let whole_tick: Bool
        let load_per_core: Double?
        let reconciliation_limit_per_core: Double?
    }
    var auto_close_deferred: AutoCloseDeferral? = nil
    var auto_close_ready: Bool? = nil
    var auto_close_queue_pending: Bool? = nil
    var auto_close_blockers: [AutoCloseBlocker]? = nil
    enum CodingKeys: String, CodingKey {
        case overlap_files, landing_order, origin_chat_tab, queue, planned_tasks, events
        case auto_close_ready, auto_close_queue_pending, auto_close_blockers
        case auto_close_deferred
        case id, title, project, mission_ref, coordinator, current_coordinator, origin_chat, created_at, finished_at, open, standing, members, overlaps, summary, coordinator_silent
    }
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        mission_ref = try c.decodeIfPresent(String.self, forKey: .mission_ref)
        coordinator = try c.decodeIfPresent(String.self, forKey: .coordinator)
        current_coordinator = try c.decodeIfPresent(String.self, forKey: .current_coordinator)
        origin_chat = try c.decodeIfPresent(String.self, forKey: .origin_chat)
        origin_chat_tab = try c.decodeIfPresent(String.self, forKey: .origin_chat_tab)
        created_at = try c.decodeIfPresent(String.self, forKey: .created_at)
        finished_at = try c.decodeIfPresent(String.self, forKey: .finished_at)
        open = try c.decodeIfPresent(Bool.self, forKey: .open)
        standing = try c.decodeIfPresent(Bool.self, forKey: .standing)
        queue = try c.decodeIfPresent(SquadronQueueJSON.self, forKey: .queue)
        planned_tasks = try c.decodeIfPresent([SquadronPlannedTaskJSON].self, forKey: .planned_tasks) ?? []
        events = try c.decodeIfPresent([SquadronEventJSON].self, forKey: .events) ?? []
        members = try c.decodeIfPresent([SquadronMemberJSON].self, forKey: .members) ?? []
        overlaps = try c.decodeIfPresent([SquadronOverlapJSON].self, forKey: .overlaps)
        summary = try c.decodeIfPresent(SquadronSummaryJSON.self, forKey: .summary)
        overlap_files = try c.decodeIfPresent([SquadronOverlapFileJSON].self, forKey: .overlap_files) ?? []
        landing_order = try c.decodeIfPresent([SquadronLandingStepJSON].self, forKey: .landing_order) ?? []
        coordinator_silent = try c.decodeIfPresent(String.self, forKey: .coordinator_silent)
        auto_close_ready = try c.decodeIfPresent(Bool.self, forKey: .auto_close_ready)
        auto_close_deferred = try c.decodeIfPresent(AutoCloseDeferral.self, forKey: .auto_close_deferred)
        auto_close_queue_pending = try c.decodeIfPresent(Bool.self, forKey: .auto_close_queue_pending)
        auto_close_blockers = try c.decodeIfPresent([AutoCloseBlocker].self, forKey: .auto_close_blockers)
    }
}

extension SquadronJSON {
    /// Who coordinates now. Reads the Go-provided `current_coordinator`; a record from
    /// before hand-offs lacks it and falls back to the creation-time `coordinator`.
    var effectiveCoordinator: String? {
        if let c = current_coordinator, !c.isEmpty { return c }
        return coordinator
    }
}

struct SquadronListJSON: Decodable {
    var squadrons: [SquadronJSON] = []
    enum CodingKeys: String, CodingKey { case squadrons }
    init(from d: Decoder) throws {
        squadrons = try d.container(keyedBy: CodingKeys.self).decodeIfPresent([SquadronJSON].self, forKey: .squadrons) ?? []
    }
}

enum SquadronBridge {
    /// The run each live member owns, if it is among `runs`. By run id first,
    /// then by branch (a member records `branch`; a run records `worktree_branch`).
    /// Dismissed and departed members own nothing: their run is not hidden.
    static func ownedRuns(_ squadrons: [SquadronJSON], runs: [AgentRunJSON]) -> [String: String] {
        var owner: [String: String] = [:]   // run id -> squadron id
        let byID = Dictionary(runs.map { ($0.run_id, $0) }, uniquingKeysWith: { a, _ in a })
        for sq in squadrons where sq.open != false {
            for m in sq.members where m.isLive {
                if let rid = m.run_id, !rid.isEmpty, byID[rid] != nil {
                    owner[rid] = owner[rid] ?? sq.id
                    continue
                }
                let branches = Set([m.branch, m.git_branch].compactMap { $0 }.filter { !$0.isEmpty })
                guard !branches.isEmpty else { continue }
                for r in runs where branches.contains(r.worktree_branch ?? "") {
                    owner[r.run_id] = owner[r.run_id] ?? sq.id
                }
            }
        }
        return owner
    }
}

/// How the app asks the CLI to stop. One way to stop (design 5.0): every
/// surface calls `squadron stop`.
enum SquadronStopCommand {
    /// A member stop. In-process members get a stop note to the coordinator from
    /// the CLI; process-owned members have their recorded pid tree stopped.
    /// Never a pattern kill.
    static func member(project: String, squadron: String, member: String) -> [String] {
        ["squadron", "stop", project, squadron, "--member", member]
    }

    /// Stop the whole squadron. `--yes` is sent only after the app's own
    /// confirmation, or when the remembered preference says never ask.
    static func whole(project: String, squadron: String, confirmed: Bool) -> [String] {
        var args = ["squadron", "stop", project, squadron, "--all"]
        if confirmed { args.append("--yes") }
        return args
    }

    /// "Always stop without asking": saved through the CLI so the CLI and the
    /// app share one answer.
    static let rememberArguments = ["prefs", "--set", "squadron_stop_without_asking", "true"]

    static func needsConfirmation(stopWithoutAsking: Bool) -> Bool { !stopWithoutAsking }
}

struct SquadronChatIdentity: Equatable {
    var address: String
    var session: String?
    var workbench: String?
    var tab: String?
}

struct SquadronChatMatch: Equatable {
    enum Source: Equatable { case address, session, workbench }
    enum Role: Equatable { case coordinator, member, host }
    let squadron: SquadronJSON
    let member: SquadronMemberJSON
    let source: Source
    let role: Role
    var hostedMembers: Int = 0

    static func resolve(_ identity: SquadronChatIdentity, in squadrons: [SquadronJSON]) -> Self? {
        resolveAll(identity, in: squadrons).first
    }

    static func resolveAll(_ identity: SquadronChatIdentity, in squadrons: [SquadronJSON]) -> [Self] {
        func same(_ lhs: String?, _ rhs: String?) -> Bool {
            guard let lhs, !lhs.isEmpty else { return false }
            return lhs == rhs
        }
        let selectors: [(Source, (SquadronMemberJSON) -> Bool)] = [
            (.address, { same(identity.address, $0.chat_address) }),
            (.session, { same(identity.session, $0.session_id) || same(identity.address, $0.session_id) }),
            (.workbench, { same(identity.workbench, $0.workbench_dir) }),
        ]
        var results: [Self] = []
        var matchedIDs = Set<String>()
        for (source, matches) in selectors {
            for squadron in squadrons where squadron.open != false && !matchedIDs.contains(squadron.id) {
                let matching = squadron.members.filter { $0.isLive && matches($0) }
                guard let first = matching.first else { continue }
                matchedIDs.insert(squadron.id)
                if let coordinator = matching.first(where: { $0.id == squadron.effectiveCoordinator && $0.in_process != true }) {
                    results.append(Self(squadron: squadron, member: coordinator, source: source, role: .coordinator))
                } else if let member = matching.first(where: { $0.in_process != true }) {
                    results.append(Self(squadron: squadron, member: member, source: source, role: .member))
                } else {
                    results.append(Self(squadron: squadron, member: first, source: source, role: .host, hostedMembers: matching.count))
                }
            }
        }
        return results
    }

    var description: String {
        let match = source == .workbench ? ", matched by workbench" : ""
        if role == .host { return "This chat hosts \(hostedMembers) \(hostedMembers == 1 ? "lane" : "lanes")" + match }
        let title = role == .coordinator ? "coordinator" : (member.role ?? "member")
        return "This chat: \(member.id), \(title)" + match
    }

    var tone: DashTone {
        if role == .member { return BridgeSquadronCard.tone(member) }
        let tones = squadron.members.filter { $0.dismissed != true }.map(BridgeSquadronCard.tone)
        return [.failed, .needsYou, .info, .good].first { tones.contains($0) } ?? .neutral
    }
}

struct SquadronActivity: Equatable {
    struct Lane: Equatable {
        let id: String
        let spans: [SquadronMemberJSON.TrackSpan]
    }
    static func lanes(_ members: [BridgeSquadronMember]) -> [Lane] {
        Array(members.lazy.compactMap { entry -> Lane? in
            guard let track = entry.member.track, !track.isEmpty else { return nil }
            return Lane(id: entry.id, spans: Array(track.suffix(48)))
        }.prefix(24))
    }
}

enum SquadronStopReceipt {
    private struct Result: Decodable {
        struct Stop: Decodable {
            struct Member: Decodable {
                let member: String
                let action: String
                let detail: String?
            }
            let members: [Member]
        }
        let stop: Stop
    }

    static func lines(_ output: String) -> [String]? {
        guard let reply = try? JSONDecoder().decode(Result.self, from: Data(output.utf8)) else { return nil }
        return reply.stop.members.map { member in
            [member.member, member.action, member.detail].compactMap { $0 }.joined(separator: " · ")
        }
    }
}
