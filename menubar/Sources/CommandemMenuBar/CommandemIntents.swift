import AppIntents
import AppKit
import Foundation

// CommandemIntents provides App Intents (macOS 13+) so Siri and the
// Shortcuts app can query Commandem state and navigate to a project.
// The intents read the snapshot-cache.json that the Go CLI writes
// after every `commandem status` / stream tick, so they work even if
// the Commandem window is not open (the app is always running as a
// menubar item). No CommandemModel dependency -- pure file I/O.

// MARK: - Cache reading

/// Minimal decodable subset of internal/cache.Entry. Only the
/// project list is needed; source-level maps (git_data, etc.) are
/// already merged into each project by the time the cache is written.
private struct CacheEntry: Decodable {
    let projects: [CachedProject]
    let timestamp: String
}

/// Minimal project shape matching the fields the attention/active
/// bucketing needs. Mirrors CommandemProject's CodingKeys.
struct CachedProject: Decodable {
    let name: String
    let workingDir: String
    let isPeriodic: Bool?
    let checkOK: Bool?
    let error: String?
    let runningPID: Int?
    let lastCompletion: String?
    let gh: CachedGH?
    let agent: CachedAgent?
    let claude: CachedClaude?
    let vscodeOpen: Bool?

    enum CodingKeys: String, CodingKey {
        case name, error, gh, agent, claude
        case workingDir = "working_dir"
        case isPeriodic = "is_periodic"
        case checkOK = "check_ok"
        case runningPID = "running_pid"
        case lastCompletion = "last_completion"
        case vscodeOpen = "vscode_open"
    }
}

struct CachedGH: Decodable {
    let awaitingMyReview: Int?
    enum CodingKeys: String, CodingKey {
        case awaitingMyReview = "awaiting_my_review"
    }
}

struct CachedAgent: Decodable {
    let phase: String?
}

struct CachedClaude: Decodable {
    let waitingInput: Bool?
    enum CodingKeys: String, CodingKey {
        case waitingInput = "waiting_input"
    }
}

// MARK: - Bucket logic (mirrors CommandemModel)

/// Returns true if the project needs attention. Mirrors the
/// CommandemModel.isAttention decision tree so counts stay consistent
/// with the menubar badge.
func intentIsAttention(_ p: CachedProject) -> Bool {
    if let err = p.error, !err.isEmpty { return true }
    if let gh = p.gh, let r = gh.awaitingMyReview, r > 0 { return true }
    if AgentPhase.matches(p.agent?.phase, AgentPhase.needsApproval) {
        return true
    }
    if p.isPeriodic == true {
        if let ok = p.checkOK { return !ok }
        return false
    }
    if p.runningPID != nil { return false }
    if let last = p.lastCompletion, !last.isEmpty { return true }
    return false
}

/// Returns true if the project is active (not attention, but not
/// idle either). Mirrors CommandemModel.isActive.
func intentIsActive(_ p: CachedProject) -> Bool {
    if p.claude?.waitingInput == true { return true }
    if p.vscodeOpen == true { return true }
    if p.isPeriodic == true { return false }
    return p.runningPID != nil
}

// MARK: - Cache I/O

/// Read and decode the snapshot cache. Returns an empty array if the
/// file is missing, unreadable, or unparseable (graceful degradation
/// so the intents never throw on stale/absent data).
func readCachedProjects() -> [CachedProject] {
    let home = FileManager.default.homeDirectoryForCurrentUser
    let path = home
        .appendingPathComponent("Library/Application Support/commandem/snapshot-cache.json")
    guard let data = try? Data(contentsOf: path) else { return [] }
    guard let entry = try? JSONDecoder().decode(CacheEntry.self, from: data) else { return [] }
    return entry.projects
}

/// Build a human-readable status summary from the cached projects.
func buildStatusSummary(_ projects: [CachedProject]) -> String {
    var attention: [String] = []
    var activeCount = 0
    var idleCount = 0

    for p in projects {
        if intentIsAttention(p) {
            attention.append(p.name)
        } else if intentIsActive(p) {
            activeCount += 1
        } else {
            idleCount += 1
        }
    }

    if projects.isEmpty {
        return "No projects registered."
    }

    var parts: [String] = []
    if !attention.isEmpty {
        let names = attention.joined(separator: ", ")
        let label = attention.count == 1 ? "needs attention" : "need attention"
        parts.append("\(attention.count) \(label) (\(names))")
    }
    if activeCount > 0 {
        parts.append("\(activeCount) active")
    }
    if idleCount > 0 {
        parts.append("\(idleCount) idle")
    }
    return parts.joined(separator: ", ")
}

// MARK: - Intents

struct AttentionCountIntent: AppIntent {
    static var title: LocalizedStringResource = "Commandem Attention Count"
    static var description = IntentDescription(
        "Get the number of projects needing attention")

    func perform() async throws -> some IntentResult & ReturnsValue<Int> {
        let projects = readCachedProjects()
        let count = projects.filter { intentIsAttention($0) }.count
        return .result(value: count)
    }
}

struct StatusSummaryIntent: AppIntent {
    static var title: LocalizedStringResource = "Commandem Status"
    static var description = IntentDescription(
        "Get a summary of all project statuses")

    func perform() async throws -> some IntentResult & ReturnsValue<String> {
        let projects = readCachedProjects()
        let summary = buildStatusSummary(projects)
        return .result(value: summary)
    }
}

struct OpenProjectIntent: AppIntent {
    static var title: LocalizedStringResource = "Open Project in Commandem"
    static var description = IntentDescription(
        "Open a project in the Commandem window")

    @Parameter(title: "Project name")
    var projectName: String

    func perform() async throws -> some IntentResult {
        // Use the commandem:// URL scheme the app already handles
        // (see CommandemApp.handleCommandemURL). percent-encode so
        // project names with spaces survive the round-trip.
        let encoded = projectName.addingPercentEncoding(
            withAllowedCharacters: .urlPathAllowed) ?? projectName
        if let url = URL(string: "commandem://open/\(encoded)") {
            let _ = await MainActor.run {
                NSWorkspace.shared.open(url)
            }
        }
        return .result()
    }
}

// MARK: - Shortcuts registration

struct CommandemShortcuts: AppShortcutsProvider {
    static var appShortcuts: [AppShortcut] {
        AppShortcut(
            intent: AttentionCountIntent(),
            phrases: [
                "How many projects need attention in \(.applicationName)",
                "Count \(.applicationName) attention projects",
            ],
            shortTitle: "Attention Count",
            systemImageName: "exclamationmark.triangle")
        AppShortcut(
            intent: StatusSummaryIntent(),
            phrases: [
                "Show \(.applicationName) status",
                "What is the \(.applicationName) status",
            ],
            shortTitle: "Project Status",
            systemImageName: "list.bullet")
        AppShortcut(
            intent: OpenProjectIntent(),
            phrases: [
                "Open \(\.$projectName) in \(.applicationName)",
            ],
            shortTitle: "Open Project",
            systemImageName: "arrow.right.circle")
    }
}
