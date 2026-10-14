import Foundation

// The wire models the iOS app decodes from the Go core's HTTP API
// (`commandem web` / `commandem control`). These mirror webProjectJSON /
// webStatusResponse exactly -- the app owns no business logic, it renders what
// the core computes (bucket, summary, suggest are all Go-side).

struct Project: Codable, Identifiable, Hashable {
    let name: String
    let workingDir: String?
    let bucket: String       // attention | active | idle
    let summary: String
    let tags: String?
    let suggest: String?
    let gitBranch: String?
    let gitDirty: Bool?
    let gitAhead: Int?
    let gitBehind: Int?
    // urgency/attentionReason/pendingApprovals are additive (the attention-
    // first mobile home, phase 2 of the 2026-10-13 iOS UX audit): the SAME
    // rules.Urgency/rules.AttentionReason the Go core's CLI stream already
    // carries, reused by /api/status so the phone ranks and explains "Needs
    // you" rows without re-deriving the heuristic. Present (non-nil/non-
    // zero) only for attention-bucket projects; nil/absent elsewhere.
    // Defaulted to nil (not just Optional) so every existing memberwise
    // Project(...) call site (DemoData, tests) keeps compiling unchanged.
    let urgency: Int? = nil
    let attentionReason: String? = nil
    let pendingApprovals: Int? = nil
    // workbenchOf is additive (mobile workbench-clutter fix, 2026-10-13
    // owner report: "why are workspaces included with chats on the mobile
    // app?"). Non-nil names the BASE project this entry is an agent
    // workbench LANE for (Go-computed, snapshot.mergeWorkbenchState --
    // "the shell owns no logic"); nil for an ordinary project. The Status
    // and Chat tabs hide a lane from the main list, folding it under its
    // base instead, mirroring what the Mac sidebar already does.
    let workbenchOf: String? = nil

    var id: String { name }
    var isWorkbenchLane: Bool { !(workbenchOf ?? "").isEmpty }

    enum CodingKeys: String, CodingKey {
        case name, bucket, summary, tags, suggest
        case workingDir = "working_dir"
        case gitBranch = "git_branch"
        case gitDirty = "git_dirty"
        case gitAhead = "git_ahead"
        case gitBehind = "git_behind"
        case urgency
        case attentionReason = "attention_reason"
        case pendingApprovals = "pending_approvals"
        case workbenchOf = "workbench_of"
    }
}

// FleetAttentionItem mirrors the Go core's fleetAttnItem (cmd/commandem/
// fleet.go): one registered Outpost node's run that needs you (failed or
// awaiting approval), namespaced <node>:<run_id> so `kill --run` targets it.
struct FleetAttentionItem: Codable, Identifiable, Hashable {
    let run: String
    let node: String
    let project: String
    let task: String?
    let phase: String
    let reason: String
    let err: String?

    var id: String { run }
}

struct StatusResponse: Codable {
    let attention: [Project]
    let active: [Project]
    let idle: [Project]
    let ts: String?
    let refreshMs: Int?
    // fleetAttention mirrors `status --json`'s additive top-level
    // fleet_attention key; absent/empty when no Outpost nodes are
    // registered (the common case). Defaulted so existing memberwise
    // StatusResponse(...) call sites (DemoData) keep compiling unchanged.
    let fleetAttention: [FleetAttentionItem]? = nil

    enum CodingKeys: String, CodingKey {
        case attention, active, idle, ts
        case refreshMs = "refresh_ms"
        case fleetAttention = "fleet_attention"
    }

    // visibleAttention/Active/Idle hide workbench LANES (Project.
    // isWorkbenchLane) from every display list by default -- the mobile
    // workbench-clutter fix: a repo with many `commandem workbench` agent
    // lanes registered (one "project" per lane) otherwise buries real
    // projects under ~100 lane entries in the Status and Chat tabs. The raw
    // attention/active/idle arrays stay available unfiltered for refresh/
    // equality comparisons that must see every server-reported change.
    var visibleAttention: [Project] { attention.filter { !$0.isWorkbenchLane } }
    var visibleActive: [Project] { active.filter { !$0.isWorkbenchLane } }
    var visibleIdle: [Project] { idle.filter { !$0.isWorkbenchLane } }
}

// Fresh per-project state from GET /api/project. Status list rows are a
// cross-project snapshot; this endpoint recomputes the selected project and
// includes its current check results.
struct ProjectCheck: Codable, Identifiable, Hashable {
    let name: String
    let ok: Bool
    var id: String { name }
}

struct ProjectDetail: Codable, Hashable {
    let name: String
    let workingDir: String?
    let bucket: String
    let summary: String
    let suggest: String?
    let gitBranch: String?
    let gitDirty: Bool
    let gitAhead: Int
    let gitBehind: Int
    let checks: [ProjectCheck]

    enum CodingKeys: String, CodingKey {
        case name, bucket, summary, suggest, checks
        case workingDir = "working_dir"
        case gitBranch = "git_branch"
        case gitDirty = "git_dirty"
        case gitAhead = "git_ahead"
        case gitBehind = "git_behind"
    }
}

// Read-only cross-project roadmap projection from GET /api/roadmap.
struct RoadmapProject: Codable, Identifiable, Hashable {
    let project: String
    let now: String?
    let missionsDone: Int
    let missionsTotal: Int
    var id: String { project }

}

extension RoadmapProject {
    private enum CodingKeys: String, CodingKey {
        case project, now, missionsDone = "missions_done", missionsTotal = "missions_total"
        case legacyMissionsDone = "phases_done", legacyMissionsTotal = "phases_total"
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decode(String.self, forKey: .project)
        now = try c.decodeIfPresent(String.self, forKey: .now)
        missionsDone = try c.decodeIfPresent(Int.self, forKey: .missionsDone)
            ?? c.decode(Int.self, forKey: .legacyMissionsDone)
        missionsTotal = try c.decodeIfPresent(Int.self, forKey: .missionsTotal)
            ?? c.decode(Int.self, forKey: .legacyMissionsTotal)
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(project, forKey: .project)
        try c.encodeIfPresent(now, forKey: .now)
        try c.encode(missionsDone, forKey: .missionsDone)
        try c.encode(missionsTotal, forKey: .missionsTotal)
    }
}

struct RoadmapMission: Codable, Identifiable, Hashable {
    let project: String
    let durableID: String?
    let index: Int
    let title: String
    let status: String
    let note: String?
    let issue: Int?
    let tasksDone: Int?
    let tasksTotal: Int?
    let due: String?
    let lastComment: String?
    let lastCommentAt: String?

    var id: String { "\(project)\u{1f}\(durableID ?? String(index))" }

    enum CodingKeys: String, CodingKey {
        case project, durableID = "id", index, title, status, note, issue, due
        case tasksDone = "tasks_done"
        case tasksTotal = "tasks_total"
        case lastComment = "last_comment"
        case lastCommentAt = "last_comment_at"
    }
}

struct RoadmapCampaign: Codable, Identifiable, Hashable {
    let project: String
    let durableID: String?
    let index: Int
    let title: String
    let status: String
    let why: String?
    let due: String?
    let missionsDone: Int?
    let missionsTotal: Int?

    var id: String { "\(project)\u{1f}\(durableID ?? String(index))" }

    enum CodingKeys: String, CodingKey {
        case project, durableID = "id", index, title, status, why, due
        case missionsDone = "missions_done"
        case missionsTotal = "missions_total"
    }
}

struct RoadmapResponse: Codable, Equatable {
    let projects: [RoadmapProject]
    let active: Int
    let missionsDone: Int
    let missionsTotal: Int
    let missions: [RoadmapMission]
    let campaigns: [RoadmapCampaign]

}

extension RoadmapResponse {
    private enum CodingKeys: String, CodingKey {
        case projects, active, missions, campaigns
        case legacyMissions = "cards" // legacy server compatibility
        case missionsDone = "missions_done", missionsTotal = "missions_total"
        case legacyMissionsDone = "phases_done", legacyMissionsTotal = "phases_total"
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        projects = try c.decode([RoadmapProject].self, forKey: .projects)
        active = try c.decode(Int.self, forKey: .active)
        missionsDone = try c.decodeIfPresent(Int.self, forKey: .missionsDone)
            ?? c.decode(Int.self, forKey: .legacyMissionsDone)
        missionsTotal = try c.decodeIfPresent(Int.self, forKey: .missionsTotal)
            ?? c.decode(Int.self, forKey: .legacyMissionsTotal)
        missions = try c.decodeIfPresent([RoadmapMission].self, forKey: .missions)
            ?? c.decodeIfPresent([RoadmapMission].self, forKey: .legacyMissions) ?? []
        campaigns = try c.decodeIfPresent([RoadmapCampaign].self, forKey: .campaigns) ?? []
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(projects, forKey: .projects)
        try c.encode(active, forKey: .active)
        try c.encode(missionsDone, forKey: .missionsDone)
        try c.encode(missionsTotal, forKey: .missionsTotal)
        try c.encode(missions, forKey: .missions)
        try c.encode(campaigns, forKey: .campaigns)
    }
}

// Local Comments are durable discussion threads attached only to planning
// objects. Their wire shape deliberately differs from Board Messages and
// Agent Chat so the mobile UI cannot accidentally imply delivery to an agent.
struct LocalCommentTarget: Codable, Hashable {
    let kind: String
    let projectID: String
    let objectID: String
    let displayPath: String?

    enum CodingKeys: String, CodingKey {
        case kind
        case projectID = "project_id"
        case objectID = "object_id"
        case displayPath = "display_path"
    }
}

struct LocalCommentAuthor: Codable, Hashable {
    let kind: String
    let id: String
    let displayName: String?

    enum CodingKeys: String, CodingKey {
        case kind, id
        case displayName = "display_name"
    }
}

struct LocalCommentProvenance: Codable, Hashable {
    let origin: String
    let provider: String?
}

struct LocalCommentEntry: Codable, Identifiable, Hashable {
    let id: String
    let threadID: String
    let parentID: String?
    let revision: String
    let body: String
    let author: LocalCommentAuthor
    let createdAt: String
    let editedAt: String?
    let tombstone: Bool?
    let provenance: LocalCommentProvenance

    enum CodingKeys: String, CodingKey {
        case id, revision, body, author, tombstone, provenance
        case threadID = "thread_id"
        case parentID = "parent_id"
        case createdAt = "created_at"
        case editedAt = "edited_at"
    }
}

struct LocalCommentThread: Codable, Hashable {
    let id: String
    let target: LocalCommentTarget
    let visibility: String
}

struct LocalCommentThreadView: Codable, Hashable {
    let exists: Bool
    let thread: LocalCommentThread
    let comments: [LocalCommentEntry]
}

struct LocalCommentsResponse: Codable, Hashable {
    let conversationKind: String
    let source: String
    let localComments: LocalCommentThreadView
    let posted: LocalCommentEntry?
    let total: Int?
    let truncated: Bool?

    enum CodingKeys: String, CodingKey {
        case source, posted, total, truncated
        case conversationKind = "conversation_kind"
        case localComments = "local_comments"
    }
}

// WebRun mirrors webRunJSON from GET /api/queue: one agent run (queued,
// in-flight, or finished). Phase, kind, and the live activity line are all
// computed Go-side; the fleet view renders them.
struct WebRun: Codable, Identifiable, Hashable {
    let runID: String
    let project: String
    let task: String
    let phase: String        // queued | planning | executing | done | failed | ...
    let kind: String?        // conduct | orchestrate | autopilot | ...
    let err: String?
    let outTokens: Int64?
    let startedAt: String?   // RFC3339; kept raw so Equatable stays synthesized
    let live: String?        // one-line current activity (in-flight runs only)

    var id: String { runID }
    var startedDate: Date? { parseRFC3339(startedAt) }

    enum CodingKeys: String, CodingKey {
        case project, task, phase, kind, err, live
        case runID = "run_id"
        case outTokens = "out_tokens"
        case startedAt = "started_at"
    }
}

// Receipt mirrors agents.Receipt: one finished run's summary. Everything is
// optional-tolerant -- older servers may omit fields.
struct Receipt: Codable, Hashable {
    let project: String?
    let task: String?
    let kind: String?
    let model: String?
    let reason: String?
    let turns: Int?
    let costUSD: Double?
    let durationS: Double?
    let verifyFails: Int?
    let branch: String?
    let diffStat: String?
    let finishedAt: String?  // RFC3339; kept raw so Equatable stays synthesized

    var finishedDate: Date? { parseRFC3339(finishedAt) }

    enum CodingKeys: String, CodingKey {
        case project, task, kind, model, reason, turns, branch
        case costUSD = "cost_usd"
        case durationS = "duration_s"
        case verifyFails = "verify_fails"
        case diffStat = "diff_stat"
        case finishedAt = "finished_at"
    }
}

struct QueueResponse: Codable, Equatable {
    let runs: [WebRun]?
    let receipts: [Receipt]?
}

// Read-only, server-redacted branch diff returned by /api/run/diff.
struct RunDiffResponse: Codable, Equatable {
    let project: String
    let branch: String
    let stat: String
    let diff: String
    let truncated: Bool
}

// parseRFC3339 decodes the Go core's RFC3339 timestamps tolerantly: fractional
// seconds optional, and a missing/zero time ("0001-01-01...") -> nil.
private func parseRFC3339(_ s: String?) -> Date? {
    guard let s, !s.isEmpty, !s.hasPrefix("0001-01-01") else { return nil }
    let f = ISO8601DateFormatter()
    if let d = f.date(from: s) { return d }
    f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
    return f.date(from: s)
}

enum APIError: LocalizedError {
    case badURL
    case status(Int)
    case message(String)

    var errorDescription: String? {
        switch self {
        case .badURL: return "That server address isn't a valid URL."
        case .status(401): return "Invalid token."
        case .status(let c): return "Server returned \(c)."
        case .message(let m): return m
        }
    }
}

// ConductAssign is one conductor plan entry: a project + its tailored task.
// The previewed plan is dispatched VERBATIM (the server's plan-binding
// contract), so this struct is both the preview model and the execute payload.
struct ConductAssign: Identifiable, Hashable {
    let project: String
    let task: String
    var id: String { project }
}

// GroupInfo mirrors GET /api/groups: the registry's project groups, backing
// the phone's conduct scope picker.
struct GroupInfo: Codable, Identifiable, Hashable {
    let name: String
    let emoji: String?
    let projects: Int
    var id: String { name }
}

struct GroupsResponse: Codable {
    let groups: [GroupInfo]?
}
