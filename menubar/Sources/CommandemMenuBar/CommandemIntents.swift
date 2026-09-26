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

// MARK: - Go-owned spoken summaries

private struct IntentQueueEnvelope: Decodable {
    let runs: [CommandemAgentRuns.Run]
}

private func spokenProjectSuffix(_ names: [String]) -> String {
    var seen = Set<String>()
    let bounded = names.filter { seen.insert($0).inserted }.prefix(3)
    guard !bounded.isEmpty else { return "" }
    return " Projects include " + bounded.joined(separator: ", ") + "."
}

private func countPhrase(_ count: Int, singular: String, plural: String? = nil) -> String? {
    guard count > 0 else { return nil }
    return "\(count) \(count == 1 ? singular : (plural ?? singular + "s"))"
}

func buildInboxSummary(_ items: [CommandemInbox.Item]) -> String {
    guard !items.isEmpty else { return "Nothing needs review in Commandem." }
    let approvals = items.filter { $0.kind == "approval" }.count
    let plans = items.filter { $0.kind == "plan" }.count
    let reviews = items.filter { $0.kind == "review" }.count
    let runs = items.filter { ["killed", "failed", "finished", "run"].contains($0.kind) }.count
    let known = approvals + plans + reviews + runs
    var parts = [
        countPhrase(approvals, singular: "tool approval"),
        countPhrase(plans, singular: "agent plan"),
        countPhrase(reviews, singular: "code review"),
        countPhrase(runs, singular: "run follow-up"),
        countPhrase(items.count - known, singular: "other item"),
    ].compactMap { $0 }
    if parts.isEmpty { parts = ["\(items.count) items"] }
    return "\(items.count) \(items.count == 1 ? "item needs" : "items need") review: "
        + parts.joined(separator: ", ") + "."
        + spokenProjectSuffix(items.map(\.project))
}

func buildQueueSummary(_ runs: [CommandemAgentRuns.Run]) -> String {
    let relevant = runs.filter { run in
        AgentPhase.matches(run.phase, AgentPhase.inFlight)
            || AgentPhase.matches(run.phase, AgentPhase.needsApproval)
            || run.phase == AgentPhase.queued.rawValue
            || run.phase == AgentPhase.failed.rawValue
            || run.phase == AgentPhase.killed.rawValue
    }
    guard !relevant.isEmpty else { return "No queued, active, or failed agent runs." }
    let active = relevant.filter { AgentPhase.matches($0.phase, AgentPhase.inFlight) }.count
    let waiting = relevant.filter {
        AgentPhase.matches($0.phase, AgentPhase.needsApproval) || $0.phase == AgentPhase.queued.rawValue
    }.count
    let failed = relevant.filter {
        $0.phase == AgentPhase.failed.rawValue || $0.phase == AgentPhase.killed.rawValue
    }.count
    let parts = [
        countPhrase(active, singular: "active run"),
        countPhrase(waiting, singular: "waiting run"),
        countPhrase(failed, singular: "failed or stopped run", plural: "failed or stopped runs"),
    ].compactMap { $0 }
    return parts.joined(separator: ", ") + "." + spokenProjectSuffix(relevant.map(\.project))
}

func decodeInboxSummary(_ data: Data) -> String? {
    guard let report = try? JSONDecoder().decode(CommandemInbox.Report.self, from: data) else { return nil }
    return buildInboxSummary(report.items)
}

func decodeQueueSummary(_ data: Data) -> String? {
    if let envelope = try? JSONDecoder().decode(IntentQueueEnvelope.self, from: data) {
        return buildQueueSummary(envelope.runs)
    }
    if let runs = try? JSONDecoder().decode([CommandemAgentRuns.Run].self, from: data) {
        return buildQueueSummary(runs)
    }
    return nil
}

private func runIntentSummary(arguments: [String], unavailable: String,
                              decode: @escaping (Data) -> String?) async -> String {
    guard let binary = CommandemExec.commandemBinaryPath() else { return unavailable }
    let result = await CommandemExec.captureRaw(binary: binary, args: arguments, cwd: nil, timeout: 15)
    guard result.ok, let data = result.output.data(using: .utf8), let summary = decode(data) else {
        return unavailable
    }
    return summary
}

// MARK: - Confirmed dispatch

/// The complete mutating authority exposed through Siri/Shortcuts. Keeping the
/// argv closed and typed prevents a recognized phrase from becoming an
/// arbitrary CLI or shell surface.
enum IntentDispatchAction: Equatable {
    case acknowledge(project: String)
    case snooze(project: String)
    case stopAll

    var arguments: [String] {
        switch self {
        case .acknowledge(let project): ["ack", project]
        case .snooze(let project): ["snooze", project]
        case .stopAll: ["kill", "--all"]
        }
    }

    var successMessage: String {
        switch self {
        case .acknowledge(let project): "Acknowledged \(project) in Commandem."
        case .snooze(let project): "Snoozed \(project) in Commandem."
        case .stopAll: "Stopped local Commandem agent runs and paused the local runner."
        }
    }

    var unavailableMessage: String {
        switch self {
        case .acknowledge: "Commandem could not acknowledge that project."
        case .snooze: "Commandem could not snooze that project."
        case .stopAll: "Commandem could not stop the local agent runs."
        }
    }
}

typealias IntentDispatchRunner = @Sendable ([String]) async -> CommandemExec.Result

/// Execute one closed action and return only Commandem-owned spoken text. Raw
/// CLI output may contain paths or operational detail and is never read aloud.
func performIntentDispatch(_ action: IntentDispatchAction,
                           using run: IntentDispatchRunner) async -> String {
    let result = await run(action.arguments)
    return result.ok ? action.successMessage : action.unavailableMessage
}

private func performIntentDispatch(_ action: IntentDispatchAction) async -> String {
    guard let binary = CommandemExec.commandemBinaryPath() else { return action.unavailableMessage }
    return await performIntentDispatch(action) { arguments in
        await CommandemExec.captureRaw(binary: binary, args: arguments, cwd: nil, timeout: 15)
    }
}

extension AppIntent {
    /// macOS 15 gained a dialog-bearing confirmation API. Commandem still
    /// supports macOS 14, whose nondeprecated API provides the system's generic
    /// confirmation prompt. Both paths stop before dispatch when declined.
    func requestCommandemConfirmation(_ dialog: IntentDialog,
                                      actionName: ConfirmationActionName) async throws {
        if #available(macOS 15.0, *) {
            try await requestConfirmation(actionName: actionName, dialog: dialog)
        } else {
            try await requestConfirmation()
        }
    }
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

struct ReviewInboxSummaryIntent: AppIntent {
    static var title: LocalizedStringResource = "Commandem Review Inbox"
    static var description = IntentDescription(
        "Summarize the items across your projects that need review")

    func perform() async throws -> some IntentResult & ReturnsValue<String> {
        let summary = await runIntentSummary(
            arguments: CommandemInbox.arguments(includePRs: true),
            unavailable: "The Commandem review inbox is unavailable right now.",
            decode: decodeInboxSummary)
        return .result(value: summary)
    }
}

struct AgentQueueSummaryIntent: AppIntent {
    static var title: LocalizedStringResource = "Commandem Agent Runs"
    static var description = IntentDescription(
        "Summarize active, waiting, and failed agent runs")

    func perform() async throws -> some IntentResult & ReturnsValue<String> {
        let summary = await runIntentSummary(
            arguments: ["queue", "--json"],
            unavailable: "Commandem agent runs are unavailable right now.",
            decode: decodeQueueSummary)
        return .result(value: summary)
    }
}

struct OpenProjectIntent: AppIntent {
    static var title: LocalizedStringResource = "Open Project in Commandem"
    static var description = IntentDescription(
        "Open a project in the Commandem window")

    @Parameter(title: "Project name")
    var projectName: String

    func perform() async throws -> some IntentResult & ProvidesDialog {
        try await requestCommandemConfirmation(
            "Open \(projectName) in Commandem?",
            actionName: .open)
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
        return .result(dialog: "Opening \(projectName) in Commandem.")
    }
}

struct AcknowledgeProjectIntent: AppIntent {
    static var title: LocalizedStringResource = "Acknowledge Project in Commandem"
    static var description = IntentDescription(
        "Acknowledge a project's current attention state after confirmation")

    @Parameter(title: "Project name")
    var projectName: String

    func perform() async throws -> some IntentResult & ReturnsValue<String> & ProvidesDialog {
        try await requestCommandemConfirmation(
            "Acknowledge the current attention state for \(projectName)?",
            actionName: .custom(
                acceptLabel: "Acknowledge",
                acceptAlternatives: ["Confirm"],
                denyLabel: "Cancel",
                denyAlternatives: ["Don't Acknowledge"]))
        let message = await performIntentDispatch(.acknowledge(project: projectName))
        return .result(value: message, dialog: IntentDialog(stringLiteral: message))
    }
}

struct SnoozeProjectIntent: AppIntent {
    static var title: LocalizedStringResource = "Snooze Project in Commandem"
    static var description = IntentDescription(
        "Snooze a project's attention using your Commandem default duration after confirmation")

    @Parameter(title: "Project name")
    var projectName: String

    func perform() async throws -> some IntentResult & ReturnsValue<String> & ProvidesDialog {
        try await requestCommandemConfirmation(
            "Snooze \(projectName) using the Commandem default duration?",
            actionName: .custom(
                acceptLabel: "Snooze",
                acceptAlternatives: ["Confirm"],
                denyLabel: "Cancel",
                denyAlternatives: ["Don't Snooze"]))
        let message = await performIntentDispatch(.snooze(project: projectName))
        return .result(value: message, dialog: IntentDialog(stringLiteral: message))
    }
}

struct StopAllAgentRunsIntent: AppIntent {
    static var title: LocalizedStringResource = "Stop Commandem Agent Runs"
    static var description = IntentDescription(
        "Stop local agent runs and pause the local Commandem runner after confirmation")

    func perform() async throws -> some IntentResult & ReturnsValue<String> & ProvidesDialog {
        try await requestCommandemConfirmation(
            "Stop every local Commandem agent run and pause the local runner? Remote Outposts are not affected.",
            actionName: .custom(
                acceptLabel: "Stop Runs",
                acceptAlternatives: ["Stop All"],
                denyLabel: "Cancel",
                denyAlternatives: ["Keep Running"],
                destructive: true))
        let message = await performIntentDispatch(.stopAll)
        return .result(value: message, dialog: IntentDialog(stringLiteral: message))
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
            intent: ReviewInboxSummaryIntent(),
            phrases: [
                "What needs review in \(.applicationName)",
                "Show the \(.applicationName) review inbox",
            ],
            shortTitle: "Review Inbox",
            systemImageName: "tray.full")
        AppShortcut(
            intent: AgentQueueSummaryIntent(),
            phrases: [
                "What are my agents doing in \(.applicationName)",
                "Show \(.applicationName) agent runs",
            ],
            shortTitle: "Agent Runs",
            systemImageName: "bolt.horizontal.circle")
        AppShortcut(
            intent: OpenProjectIntent(),
            phrases: [
                "Open \(\.$projectName) in \(.applicationName)",
            ],
            shortTitle: "Open Project",
            systemImageName: "arrow.right.circle")
        AppShortcut(
            intent: AcknowledgeProjectIntent(),
            phrases: [
                "Acknowledge \(\.$projectName) in \(.applicationName)",
            ],
            shortTitle: "Acknowledge Project",
            systemImageName: "checkmark.circle")
        AppShortcut(
            intent: SnoozeProjectIntent(),
            phrases: [
                "Snooze \(\.$projectName) in \(.applicationName)",
            ],
            shortTitle: "Snooze Project",
            systemImageName: "moon.zzz")
        AppShortcut(
            intent: StopAllAgentRunsIntent(),
            phrases: [
                "Stop all agent runs in \(.applicationName)",
            ],
            shortTitle: "Stop Agent Runs",
            systemImageName: "stop.circle")
    }
}
