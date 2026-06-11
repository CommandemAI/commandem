import Foundation
import SwiftUI

// PolarisModel is the observable state SwiftUI views read from. Stream
// events update it on the main actor; bucketing logic mirrors the Go
// CLI's attentionBucket in cmd/polaris/main.go so the menubar stays in
// lockstep with `polaris status`.
@MainActor
final class PolarisModel: ObservableObject {
    @Published var projects: [PolarisProject] = [] {
        didSet {
            reconcileGroupOverrides()
            recomputeBuckets()
        }
    }

    // O(1) bucket membership for per-row sidebar lookups (statusColor).
    // Recomputed once in projects.didSet so a sidebar render doesn't
    // re-filter all projects AND .contains(where:) per row (was O(N^2)).
    private(set) var attentionNames: Set<String> = []
    private(set) var activeNames: Set<String> = []

    private func recomputeBuckets() {
        var att = Set<String>()
        var act = Set<String>()
        for p in projects {
            if isAttention(p) {
                att.insert(p.name)
            } else if isActive(p) {
                act.insert(p.name)
            }
        }
        attentionNames = att
        activeNames = act
    }
    @Published var streamConnected: Bool = false
    @Published var lastError: String? = nil
    @Published var polarisPath: String? = nil
    @Published var lastUpdated: Date? = nil
    // Transient, auto-clearing status line for fire-and-forget actions.
    @Published var toast: String? = nil
    @Published var pendingNavigation: String? = nil
    // Cross-project approval inbox: pending tool approvals from every
    // live chat, fed by the stream's `approvals` event (replaced
    // wholesale each time it changes).
    @Published var pendingApprovals: [ApprovalItem] = []

    // An undoable action just ran (a bulk dismiss/snooze/group change):
    // shows an "… · Undo" banner that reverses it. Auto-clears after a
    // few seconds. The closure captures whatever's needed to undo.
    @Published var undoBanner: UndoBanner? = nil
    private var undoClearTask: Task<Void, Never>?

    struct UndoBanner: Identifiable {
        let id = UUID()
        let message: String
        let undo: () -> Void
    }

    func showUndo(_ message: String, undo: @escaping () -> Void) {
        undoBanner = UndoBanner(message: message, undo: undo)
        undoClearTask?.cancel()
        undoClearTask = Task { @MainActor [weak self] in
            try? await Task.sleep(nanoseconds: 6_000_000_000)
            self?.undoBanner = nil
        }
    }

    func performUndo() {
        guard let b = undoBanner else { return }
        undoBanner = nil
        undoClearTask?.cancel()
        b.undo()
    }

    // Optimistic group membership: a sidebar group edit moves the row
    // instantly while the CLI runs and the stream catches up. Keyed by
    // project name; value is the group name, or "" for "ungrouped".
    // Reconciled (and dropped) once a snapshot's real group matches.
    @Published var groupOverrides: [String: String] = [:]

    // effectiveGroup is a project's group with the optimistic override
    // applied; "" / nil means ungrouped. Use this everywhere the sidebar
    // groups or labels by group so an edit shows immediately.
    func effectiveGroup(_ p: PolarisProject) -> String? {
        if let o = groupOverrides[p.name] {
            return o.isEmpty ? nil : o
        }
        return (p.group?.isEmpty == false) ? p.group : nil
    }

    // setGroupOverride records an optimistic move (nil = ungrouped).
    func setGroupOverride(_ project: String, to group: String?) {
        groupOverrides[project] = group ?? ""
    }

    private func reconcileGroupOverrides() {
        guard !groupOverrides.isEmpty else { return }
        for p in projects {
            if let o = groupOverrides[p.name], (p.group ?? "") == o {
                groupOverrides.removeValue(forKey: p.name)
            }
        }
    }

    private var toastClear: Task<Void, Never>?

    // flash shows a brief status message. Optimistic — dispatch is
    // fire-and-forget, so this confirms the action was *sent*, not its
    // exit; the stream surfaces the actual state change.
    func flash(_ message: String) {
        toast = message
        toastClear?.cancel()
        toastClear = Task { [weak self] in
            try? await Task.sleep(nanoseconds: 2_600_000_000)
            if !Task.isCancelled { self?.toast = nil }
        }
    }

    // runCaptured runs a polaris verb to completion and flashes the
    // REAL result — for destructive/important verbs (remove, register,
    // run, stop) where an optimistic "done" toast would lie if the
    // command actually failed. (open/ack/snooze stay fire-and-forget:
    // the stream reflects those, and they rarely fail.)
    func runCaptured(_ args: [String], path: String?,
                     success: String, failure: String) {
        Task {
            let r = await PolarisExec.capture(polarisPath: path, args)
            if r.ok {
                flash(success)
            } else {
                let line = r.output.split(separator: "\n").first
                    .map(String.init) ?? "failed"
                flash("\(failure): \(line.prefix(90))")
            }
        }
    }

    var attentionProjects: [PolarisProject] {
        projects.filter { isAttention($0) }
    }

    var activeProjects: [PolarisProject] {
        projects.filter { !isAttention($0) && isActive($0) }
    }

    var quietProjects: [PolarisProject] {
        projects.filter { !isAttention($0) && !isActive($0) }
    }

    private func isAttention(_ p: PolarisProject) -> Bool {
        if let err = p.error, !err.isEmpty { return true }
        if let gh = p.gh, let r = gh.awaitingMyReview, r > 0 { return true }
        if p.isPeriodic == true {
            if let ok = p.checkOK { return !ok }
            return false
        }
        if p.runningPID != nil { return false }
        if let last = p.lastCompletion, !last.isEmpty { return true }
        return false
    }

    private func isActive(_ p: PolarisProject) -> Bool {
        // Mirrors rules.Bucket's focus promotion: a project you're
        // working on right now (open in VS Code / recent Claude or
        // chat) is active, not quiet. isAttention is checked first by
        // the callers, so an actionable project still wins.
        if focusMarker(p) != nil { return true }
        // A live chat waiting for user input is active (you're in a
        // conversation), mirroring rules.Bucket's WaitingInput promotion.
        if p.claude?.waitingInput == true { return true }
        if p.isPeriodic == true { return false }
        return p.runningPID != nil
    }
}

// PolarisProject mirrors the Go side's project.Project type with
// matching JSON tags. Decodes directly from snapshot payloads.
struct PolarisProject: Codable, Identifiable, Hashable {
    let name: String
    let workingDir: String
    let isPeriodic: Bool?
    let checkOK: Bool?
    let checkResults: [CheckResult]?
    let error: String?
    let runningPID: Int?
    let runningElapsed: String?
    let progressDone: Int?
    let progressTotal: Int?
    let lastCompletion: String?
    let git: GitStatus?
    let gh: GHStatus?
    let agent: AgentStatus?
    let claude: ClaudeStatus?
    let vscodeOpen: Bool?  // omitempty on the Go side -> nil when not open
    let tags: [String]?   // from polaris.toml tags = ["work", "backend"]
    let group: String?    // first-class group name (nil when ungrouped)

    var id: String { name }

    enum CodingKeys: String, CodingKey {
        case name, error, git, gh, agent, claude, tags, group
        case vscodeOpen = "vscode_open"
        case workingDir = "working_dir"
        case isPeriodic = "is_periodic"
        case checkOK = "check_ok"
        case checkResults = "check_results"
        case runningPID = "running_pid"
        case runningElapsed = "running_elapsed"
        case progressDone = "progress_done"
        case progressTotal = "progress_total"
        case lastCompletion = "last_completion"
    }
}

// ApprovalItem is one pending tool approval in the cross-project inbox,
// decoded from the stream's `approvals` event. Only the display + the id
// (to answer it) are needed; the proxy owns the socket/routing.
struct ApprovalItem: Codable, Identifiable, Hashable {
    let id: String
    let project: String
    let tool: String
    let preview: String
    var diff: String? = nil   // bounded -/+ preview for Edit/Write
}

struct CheckResult: Codable, Hashable {
    let name: String
    let ok: Bool
}

struct GitStatus: Codable, Hashable {
    let branch: String?
    let dirty: Bool?
    let ahead: Int?
    let behind: Int?
}

struct ClaudeStatus: Codable, Hashable {
    let sessionCount: Int?
    let lastActivity: String?  // ISO-8601; used for "Recent" sort
    let waitingInput: Bool?    // true when chat awaits user turn
    enum CodingKeys: String, CodingKey {
        case sessionCount = "session_count"
        case lastActivity = "last_activity"
        case waitingInput = "waiting_input"
    }
}

struct AgentStatus: Codable, Hashable {
    let task: String?
    // legacy: planned|running|executed|failed
    // 15b runtime: queued|planning|awaiting-approval|executing|done|killed
    let phase: String?
    let runID: String?  // set for runtime AgentRuns -> `approve --run`

    enum CodingKeys: String, CodingKey {
        case task, phase
        case runID = "run_id"
    }
}

struct GHStatus: Codable, Hashable {
    let openPRs: Int?
    let myOpenPRs: Int?
    let awaitingMyReview: Int?

    enum CodingKeys: String, CodingKey {
        case openPRs = "open_prs"
        case myOpenPRs = "my_open_prs"
        case awaitingMyReview = "awaiting_my_review"
    }
}
