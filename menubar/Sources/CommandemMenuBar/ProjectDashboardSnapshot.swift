import Foundation

/// Additive dashboard schema adapter. This decodes Go-authored observations;
/// it does not join lanes/runs, classify urgency, authorize actions or probe a provider.
struct ProjectDashboardSnapshot: Decodable, Equatable, Sendable {
    let schemaVersion: Int
    let project: ProjectIdentity
    let observedAt: String
    let tracker: Section<TrackerRow>
    let accountSlots: AccountSlots
    let missions: Section<MissionRow>
    let missionCounts: MissionCounts?
    let chatChecks: ChatCheckSummary?
    let hasMissionCounts: Bool
    let news: Section<NewsRow>
    let needsYou: Section<OpaqueValue>
    let health: Health
    let usage: Section<OpaqueValue>
    let limits: [String]
    let sources: [String: Source]

    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", project, observedAt = "observed_at"
        case tracker, accountSlots = "account_slots", missions, news
        case missionCounts = "mission_counts"
        case chatChecks = "chat_checks"
        case needsYou = "needs_you", health, usage, limits, sources
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        schemaVersion = try c.decode(Int.self, forKey: .schemaVersion)
        guard schemaVersion == 1 else {
            throw DecodingError.dataCorruptedError(forKey: .schemaVersion, in: c,
                debugDescription: "Unsupported project dashboard schema")
        }
        project = try c.decode(ProjectIdentity.self, forKey: .project)
        observedAt = try c.decode(String.self, forKey: .observedAt)
        tracker = try c.decode(Section<TrackerRow>.self, forKey: .tracker)
        accountSlots = try c.decode(AccountSlots.self, forKey: .accountSlots)
        missions = try c.decode(Section<MissionRow>.self, forKey: .missions)
        chatChecks = try? c.decode(ChatCheckSummary.self, forKey: .chatChecks)
        hasMissionCounts = c.contains(.missionCounts)
        missionCounts = try? c.decode(MissionCounts.self, forKey: .missionCounts)
        news = try c.decode(Section<NewsRow>.self, forKey: .news)
        needsYou = try c.decode(Section<OpaqueValue>.self, forKey: .needsYou)
        health = try c.decode(Health.self, forKey: .health)
        usage = try c.decode(Section<OpaqueValue>.self, forKey: .usage)
        limits = try c.decode([String].self, forKey: .limits)
        sources = try c.decode([String: Source].self, forKey: .sources)
    }

    enum ScopeFailure: Error { case projectMismatch, workingDirectoryMismatch }

    /// String's canonical-equivalence equality is deliberately insufficient for
    /// an exact receiving scope. No case-folding, Unicode or path normalization.
    static func decode(_ data: Data, expectedProject: String,
                       expectedWorkingDirectory: String? = nil) throws -> Self {
        let value = try JSONDecoder().decode(Self.self, from: data)
        guard value.project.name.utf8.elementsEqual(expectedProject.utf8) else {
            throw ScopeFailure.projectMismatch
        }
        if let expectedWorkingDirectory,
           !value.project.workingDirectory.utf8.elementsEqual(expectedWorkingDirectory.utf8) {
            throw ScopeFailure.workingDirectoryMismatch
        }
        return value
    }

    struct ProjectIdentity: Decodable, Equatable, Sendable {
        let name: String
        let workingDirectory: String
        enum CodingKeys: String, CodingKey { case name, workingDirectory = "working_dir" }
    }

    /// Keep unknown future source states as authored data. A renderer may show
    /// Unknown, but must not reinterpret an unrecognized state as available/empty.
    struct SourceStatus: Decodable, Equatable, Sendable {
        let rawValue: String
        init(from decoder: Decoder) throws {
            rawValue = try decoder.singleValueContainer().decode(String.self)
        }
        var isAvailable: Bool { rawValue == "available" }
    }

    struct Section<Row: Decodable & Equatable & Sendable>: Decodable, Equatable, Sendable {
        let status: SourceStatus
        let asOf: String?
        let reason: String
        let rows: [Row]
        let hasMore: Bool
        enum CodingKeys: String, CodingKey { case status, asOf = "as_of", reason, rows, hasMore = "has_more" }
    }

    struct Source: Decodable, Equatable, Sendable {
        let status: SourceStatus
        let asOf: String?
        let reason: String
        enum CodingKeys: String, CodingKey { case status, asOf = "as_of", reason }
    }

    struct AccountSlots: Decodable, Equatable, Sendable {
        let status: SourceStatus
        let reason: String
        let used: Int?
        let limit: Int?
    }

    struct TrackerRow: Decodable, Equatable, Sendable {
        let kind: String
        let id: String
        let agent: String?
        let model: String?
        let account: String?
        let state: String
        let liveVerified: Bool
        let appOwnedState: Bool?
        let lastTurnEnd: String?
        let currentTask: String?
        // A stored/queued label is not evidence of current execution.
        let recordedTask: String?
        let runID: String?
        let sessionID: String?
        // Go supplied the exact join. Native code keeps current work separate.
        let lastCompleted: LastCompleted?
        let actions: TrackerActions
        enum CodingKeys: String, CodingKey {
            case kind, id, agent, model, account, state, liveVerified = "live_verified"
            case appOwnedState = "app_owned_state", lastTurnEnd = "last_turn_end"
            case currentTask = "current_task", recordedTask = "recorded_task"
            case runID = "run_id", sessionID = "session_id"
            case lastCompleted = "last_completed", actions
        }
    }

    struct LastCompleted: Decodable, Equatable, Sendable {
        let runID: String
        let task: String
        let reason: String
        let finishedAt: String
        enum CodingKeys: String, CodingKey { case runID = "run_id", task, reason, finishedAt = "finished_at" }
    }
    struct NewsRow: Decodable, Equatable, Sendable {
        let id: String
        let kind: String
        let project: String
        let ts: String
        let title: String
        let detail: String?
        let ok: Bool?
        let url: String?
        let significance: String?
        // Equal event IDs remain distinct array entries; this decoder does not
        // mint occurrence/seen tokens or infer exposure from a collection read.
    }
    struct CapabilityHint: Decodable, Equatable, Sendable {
        let available: Bool
        let reason: String
    }
    struct TrackerActions: Decodable, Equatable, Sendable {
        let open: CapabilityHint
        let steer: CapabilityHint
        let stop: CapabilityHint
    }
    struct ChatCheckSummary: Decodable, Equatable, Sendable {
        let status: SourceStatus
        let reason: String
        let linked: Int, verified: Int, failed: Int, unverified: Int
        var available: Bool {
            status.isAvailable && [linked, verified, failed, unverified].allSatisfy { $0 >= 0 && $0 <= 512 }
                && linked == verified + failed + unverified
        }
    }
    struct MissionCounts: Decodable, Equatable, Sendable {
        let status: SourceStatus
        let reason: String
        let done: Int, now: Int, next: Int, later: Int
        var overview: OverviewSource<OverviewMissionCounts> {
            guard status.isAvailable else { return .unavailable(reason.isEmpty ? "Mission counts unavailable" : reason) }
            guard [done, now, next, later].allSatisfy({ $0 >= 0 && $0 <= Int.max / 4 }) else {
                return .unavailable("Mission counts are invalid")
            }
            return .ok(.init(done: done, now: now, next: next, later: later))
        }
    }
    struct MissionRow: Decodable, Equatable, Sendable {
        let id: String
        let title: String
        let status: String
        let done: Int
        let total: Int
    }
    struct Health: Decodable, Equatable, Sendable {
        let status: SourceStatus
        let asOf: String?
        let reason: String
        let project: ProjectFacts?
        enum CodingKeys: String, CodingKey { case status, asOf = "as_of", reason, project }
    }

    struct ProjectFacts: Decodable, Equatable, Sendable {
        let git: GitFacts?
        let monitor: MonitorFacts?
        let lastAction: String
        let lastActionTime: String?
        let workbenchCount: Int
        enum CodingKeys: String, CodingKey {
            case git, monitor, lastAction = "last_action", lastActionTime = "last_action_time"
            case workbenchCount = "workbench_count"
        }
    }
    struct GitFacts: Decodable, Equatable, Sendable {
        let branch: String
        let dirty: Bool
        let ahead: Int
        let behind: Int
        let fetchedAt: String?
        let lastCommitTime: String?
        let lastCommitSubject: String?
        let dirtyFileCount: Int?
        enum CodingKeys: String, CodingKey {
            case branch, dirty, ahead, behind, fetchedAt = "fetched_at"
            case lastCommitTime = "last_commit_time", lastCommitSubject = "last_commit_subject"
            case dirtyFileCount = "dirty_file_count"
        }
    }
    struct MonitorFacts: Decodable, Equatable, Sendable {
        let url: String
        let status: String
        let latencyMS: Int64?
        let lastChecked: String?
        let consecutiveDown: Int?
        let environment: String?
        enum CodingKeys: String, CodingKey {
            case url, status, latencyMS = "latency_ms", lastChecked = "last_checked"
            case consecutiveDown = "consecutive_down", environment
        }
    }

    /// Draft sections with no published row shape remain opaque, not discarded
    /// or decoded as empty. This is not a lossless numeric re-encoder or a UI row.
    indirect enum OpaqueValue: Decodable, Equatable, Sendable {
        case null, bool(Bool), number(Double), string(String)
        case array([OpaqueValue]), object([String: OpaqueValue])
        init(from decoder: Decoder) throws {
            let c = try decoder.singleValueContainer()
            if c.decodeNil() { self = .null }
            else if let x = try? c.decode(Bool.self) { self = .bool(x) }
            else if let x = try? c.decode(String.self) { self = .string(x) }
            else if let x = try? c.decode(Double.self) { self = .number(x) }
            else if let x = try? c.decode([OpaqueValue].self) { self = .array(x) }
            else { self = .object(try c.decode([String: OpaqueValue].self)) }
        }
    }
}
