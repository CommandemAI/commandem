import Foundation

// The wire models the iOS app decodes from the Go core's HTTP API
// (`polaris web` / `polaris control`). These mirror webProjectJSON /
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
