import AppIntents
import AppKit
import Foundation

// CommandemIntents provides App Intents so Siri and Shortcuts can query and
// dispatch through the same Go core as every other shell. The Swift layer owns
// spoken phrasing only; status bucketing, muting, urgency, and decay stay in Go.

// MARK: - Go-owned status summary

struct IntentStatusSummary: Codable, Equatable {
    let attention: Int
    let active: Int
    let quiet: Int
    let attentionProjects: [String]
    let mutedAcked: Int
    let mutedSnoozed: Int
    let stateAvailable: Bool

    enum CodingKeys: String, CodingKey {
        case attention, active, quiet
        case attentionProjects = "attention_projects"
        case mutedAcked = "muted_acked"
        case mutedSnoozed = "muted_snoozed"
        case stateAvailable = "state_available"
    }
}

private struct IntentStatusEnvelope: Decodable {
    let summary: IntentStatusSummary
}

func decodeStatusSummary(_ data: Data) -> IntentStatusSummary? {
    try? JSONDecoder().decode(IntentStatusEnvelope.self, from: data).summary
}

func buildStatusSpokenSummary(_ summary: IntentStatusSummary, cached: Bool = false) -> String {
    let total = summary.attention + summary.active + summary.quiet
    let prefix: String
    if cached {
        prefix = "Last known Commandem status: "
    } else if !summary.stateAvailable {
        prefix = "Partial Commandem status: "
    } else {
        prefix = ""
    }
    if total == 0 {
        return prefix.isEmpty ? "No projects registered." : prefix + "no projects registered."
    }

    var parts: [String] = []
    if summary.attention > 0 {
        let names = summary.attentionProjects.prefix(3).joined(separator: ", ")
        let label = summary.attention == 1 ? "needs attention" : "need attention"
        let suffix = names.isEmpty ? "" : " (\(names))"
        parts.append("\(summary.attention) \(label)\(suffix)")
    }
    if summary.active > 0 { parts.append("\(summary.active) active") }
    if summary.quiet > 0 { parts.append("\(summary.quiet) idle") }
    let body = parts.joined(separator: ", ")
    return prefix.isEmpty ? body : prefix + body + "."
}

enum IntentStatusCache {
    static func url(home: URL? = nil) -> URL {
        // Explicit home injection remains available for isolated tests; the
        // application's default cache shares every other support consumer.
        let support = home.map { $0.appendingPathComponent("Library/Application Support/commandem") }
            ?? CommandemSupportDir.resolved
        return support.appendingPathComponent("intent-status-summary.json")
    }

    static func load(home: URL? = nil) -> IntentStatusSummary? {
        guard let data = try? Data(contentsOf: url(home: home)) else { return nil }
        return try? JSONDecoder().decode(IntentStatusSummary.self, from: data)
    }

    static func save(_ summary: IntentStatusSummary,
                     home: URL? = nil) {
        let target = url(home: home)
        do {
            try FileManager.default.createDirectory(
                at: target.deletingLastPathComponent(), withIntermediateDirectories: true)
            try JSONEncoder().encode(summary).write(to: target, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: target.path)
        } catch {
            // A cache write must never turn a successful spoken status read
            // into a failed intent. The live summary is still returned.
        }
    }
}

private func loadIntentStatusSummary() async -> (summary: IntentStatusSummary, cached: Bool)? {
    if let binary = CommandemExec.commandemBinaryPath() {
        let result = await CommandemExec.captureRaw(
            binary: binary, args: ["status", "--json"], cwd: nil, timeout: 15)
        if result.ok, let data = result.output.data(using: .utf8),
           let summary = decodeStatusSummary(data) {
            IntentStatusCache.save(summary)
            return (summary, false)
        }
    }
    guard let cached = IntentStatusCache.load() else { return nil }
    return (cached, true)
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

// Siri/AppIntent runs a separate process and reports the persistent CLI Inbox
// only. It cannot observe private notices held in the desktop model's memory.
func decodeInboxSummary(_ data: Data) -> String? {
    guard let report = try? JSONDecoder().decode(CommandemInbox.Report.self, from: data), report.isComplete else { return nil }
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
        case .stopAll: "Stopped local Commandem agent work and paused the local runner."
        }
    }

    var unavailableMessage: String {
        switch self {
        case .acknowledge: "Commandem could not acknowledge that project."
        case .snooze: "Commandem could not snooze that project."
        case .stopAll: "Commandem could not stop the local agent work."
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
        let resolved = await loadIntentStatusSummary()
        return .result(value: resolved?.summary.attention ?? 0)
    }
}

struct StatusSummaryIntent: AppIntent {
    static var title: LocalizedStringResource = "Commandem Status"
    static var description = IntentDescription(
        "Get a summary of all project statuses")

    func perform() async throws -> some IntentResult & ReturnsValue<String> {
        guard let resolved = await loadIntentStatusSummary() else {
            return .result(value: "The Commandem status summary is unavailable right now.")
        }
        return .result(value: buildStatusSpokenSummary(
            resolved.summary, cached: resolved.cached))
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
    static var title: LocalizedStringResource = "Commandem Agent Work"
    static var description = IntentDescription(
        "Summarize active, waiting, and failed agent work")

    func perform() async throws -> some IntentResult & ReturnsValue<String> {
        let summary = await runIntentSummary(
            arguments: ["queue", "--json"],
            unavailable: "Commandem agent work is unavailable right now.",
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
                WindowFocusEvidence.request("open-commandem-url", because: "shortcut.project-link")
                return NSWorkspace.shared.open(url)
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
    static var title: LocalizedStringResource = "Stop Commandem Agent Work"
    static var description = IntentDescription(
        "Stop local agent work and pause the local Commandem runner after confirmation")

    func perform() async throws -> some IntentResult & ReturnsValue<String> & ProvidesDialog {
        try await requestCommandemConfirmation(
            "Stop all local Commandem agent work and pause the local runner? Remote Outposts are not affected.",
            actionName: .custom(
                acceptLabel: "Stop Work",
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
                "Show \(.applicationName) agent work",
                "Show \(.applicationName) agent runs",
            ],
            shortTitle: "Agent Work",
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
                "Stop all agent work in \(.applicationName)",
                "Stop all agent runs in \(.applicationName)",
            ],
            shortTitle: "Stop Agent Work",
            systemImageName: "stop.circle")
    }
}
