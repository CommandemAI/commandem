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

    var id: String { name }

    enum CodingKeys: String, CodingKey {
        case name, bucket, summary, tags, suggest
        case workingDir = "working_dir"
        case gitBranch = "git_branch"
        case gitDirty = "git_dirty"
        case gitAhead = "git_ahead"
        case gitBehind = "git_behind"
    }
}

struct StatusResponse: Codable {
    let attention: [Project]
    let active: [Project]
    let idle: [Project]
    let ts: String?
    let refreshMs: Int?

    enum CodingKeys: String, CodingKey {
        case attention, active, idle, ts
        case refreshMs = "refresh_ms"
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
