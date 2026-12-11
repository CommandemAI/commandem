import Foundation
import SwiftUI

// CommandemModel is the observable state SwiftUI views read from. Stream
// events update it on the main actor; bucketing logic mirrors the Go
// CLI's attentionBucket in cmd/commandem/main.go so the menubar stays in
// lockstep with `commandem status`.
@Observable
@MainActor
final class CommandemModel {
    // App-lifetime unified notification state. It is deliberately owned by the
    // model rather than the Notifications pane so unread counts exist before
    // that pane is opened and remain available when every window is closed.
    let notificationCenter: NotificationCenterStore
    /// The ONE "what needs you" read (see NeedsYouStore.swift). Every count
    /// and every project's needs-you rows derive from `needsYou`.
    let needsYouStore = NeedsYouStore()
    let privacyRecoveryInbox: PrivacyRecoveryInboxStore
    @ObservationIgnored var privacyRecoveryReviewer: PrivacyRecoveryInboxStore.ReviewReceiver?
    @ObservationIgnored var privacyRecoveryStatusChecker: PrivacyRecoveryInboxStore.StatusReceiver?
    @ObservationIgnored private var inboxFetchGeneration: UInt64 = 0
    @ObservationIgnored private var inboxAcceptedGeneration: UInt64 = 0
    private let synchronizeManifestPreferences: Bool
    private let manifestMirrorSync: ([(name: String, agentCli: String?)]) -> Void
    /// One explicit projection drives the window bell, menu-bar count, and
    /// Dock badge. Keeping it on the root model avoids relying on nested
    /// Observation propagation across SwiftUI's separate scene graphs.
    private(set) var notificationCount = 0
    /// App-wide approval claims. A run can be visible in Home, Notifications,
    /// Monitor, the sidebar, the project banner, and the Agents window at the
    /// same time; view-local `working` flags cannot serialize those surfaces.
    private(set) var approvingAgentRuns: Set<String> = []

    init() {
        synchronizeManifestPreferences = true
        manifestMirrorSync = ChatAgentPrefs.syncManifestMirrors
        let center = NotificationCenterStore()
        notificationCenter = center
        privacyRecoveryInbox = PrivacyRecoveryInboxStore()
        ChatRegistry.shared.bindPrivacyRecoveryInbox(privacyRecoveryInbox)
        privacyRecoveryReviewer = { [weak self] episode in
            await PrivacyRecoveryReceiver.review(episode, executable: self?.commandemPath)
        }
        privacyRecoveryStatusChecker = { [weak self] episode in
            await PrivacyRecoveryReceiver.status(of: episode, executable: self?.commandemPath)
        }
        center.onPresentationChange = { [weak self] in
            self?.refreshNotificationCount()
        }
        self.privacyRecoveryInbox.onChange = { [weak self] in
            self?.refreshNotificationCount()
        }
    }

    init(notificationCenter center: NotificationCenterStore,
         privacyRecoveryInbox: PrivacyRecoveryInboxStore? = nil,
         synchronizeManifestPreferences: Bool = true,
         manifestMirrorSync: @escaping ([(name: String, agentCli: String?)]) -> Void = ChatAgentPrefs.syncManifestMirrors) {
        self.synchronizeManifestPreferences = synchronizeManifestPreferences
        self.manifestMirrorSync = manifestMirrorSync
        notificationCenter = center
        self.privacyRecoveryInbox = privacyRecoveryInbox ?? PrivacyRecoveryInboxStore()
        center.onPresentationChange = { [weak self] in
            self?.refreshNotificationCount()
        }
        self.privacyRecoveryInbox.onChange = { [weak self] in
            self?.refreshNotificationCount()
        }
    }

    /// The one needs-you value: Home's card, the title-bar badge, the sidebar
    /// line, the Inbox tab and project Overviews all read this.
    var needsYou: NeedsYouSummary { needsYouStore.currentSummary(model: self) }

    /// The title-bar badge: the needs-you item count once the list is known;
    /// until then the older approvals/review figure so it is never blank.
    var needsYouBadgeCount: Int {
        let s = needsYou
        return s.isKnown ? s.itemCount
            : NeedsYouCount.badge(pendingApprovals: pendingApprovals.count, reviewTotal: effectiveReviewTotal)
    }

    /// Projects with something waiting, in needs-you order (the sidebar's
    /// "Needs you" filter and group). Falls back to the attention bucket
    /// until the list is known.
    var needsYouProjects: [CommandemProject] {
        needsYouProjectProjection(visibleProjects: projects).projects
    }

    /// Window scope is explicit; no preference reads or writes in the projection.
    func needsYouProjectProjection(visibleProjects: [CommandemProject],
                                   cachedWorkbenchParents: [String: String] = [:]) -> NeedsYouProjectProjection {
        let summary = needsYou
        return NeedsYouProjectProjection.build(summary: summary, registered: projects,
            visibleNames: Set(visibleProjects.map(\.name)), fallback: summary.isKnown ? [] : attentionProjects,
            cachedWorkbenchParents: cachedWorkbenchParents)
    }

    func refreshNotificationCount() {
        let next = notificationCenter.count(model: self)
        if notificationCount != next { notificationCount = next }
    }

    enum AgentRunApprovalResult {
        case accepted(String)
        case alreadyInProgress
        case alreadyStarted(phase: String)
        case failed(String)

        var accepted: Bool {
            switch self {
            case .accepted, .alreadyInProgress, .alreadyStarted: return true
            case .failed: return false
            }
        }

        var output: String {
            switch self {
            case .accepted(let output), .failed(let output): return output
            case .alreadyInProgress: return "Approval is already in progress."
            case .alreadyStarted(let phase): return "Run is already \(phase)."
            }
        }
    }

    /// Retained decision feedback is UI state, not a second plan store.
    var agentPlanApprovalResults: [String: AgentRunApprovalResult] = [:]
    @ObservationIgnored private var agentPlanApprovalResultOrder: [String] = []

    func agentPlanApprovalResult(runID: String?, project: String, expectedPlanRevision: String? = nil) -> AgentRunApprovalResult? {
        agentPlanApprovalResults[Self.approvalKey(runID: runID, project: project) + (expectedPlanRevision.map { "|" + $0 } ?? "")]
    }

    func clearAgentPlanApprovalResult(runID: String?, project: String) {
        agentPlanApprovalResults.removeValue(forKey: Self.approvalKey(runID: runID, project: project))
    }

    private func recordAgentPlanApproval(_ result: AgentRunApprovalResult, runID: String?, project: String, expectedPlanRevision: String?) -> AgentRunApprovalResult {
        let key = Self.approvalKey(runID: runID, project: project) + (expectedPlanRevision.map { "|" + $0 } ?? "")
        agentPlanApprovalResultOrder.removeAll { $0 == key || agentPlanApprovalResults[$0] == nil }
        while agentPlanApprovalResultOrder.count >= 64 {
            agentPlanApprovalResults.removeValue(forKey: agentPlanApprovalResultOrder.removeFirst())
        }
        let retained: AgentRunApprovalResult
        switch result {
        case .accepted(let output): retained = .accepted(String(output.prefix(64 * 1024)))
        case .failed(let output): retained = .failed(String(Self.approveFailureReason(output).prefix(2048)))
        case .alreadyInProgress, .alreadyStarted: retained = result
        }
        agentPlanApprovalResults[key] = retained
        agentPlanApprovalResultOrder.append(key)
        return result
    }

    private static func approvalKey(runID: String?, project: String) -> String {
        if let runID, !runID.isEmpty { return "run:\(runID)" }
        return "project:\(project)"
    }

    func isApprovingAgentRun(runID: String?, project: String) -> Bool {
        approvingAgentRuns.contains(Self.approvalKey(runID: runID, project: project))
    }

    /// Atomically claims the UI-side approval operation before its first
    /// suspension point. Internal for a direct regression test; callers should
    /// normally use approveAgentRun.
    @discardableResult
    func beginAgentRunApproval(runID: String?, project: String) -> Bool {
        approvingAgentRuns.insert(Self.approvalKey(runID: runID, project: project)).inserted
    }

    func finishAgentRunApproval(runID: String?, project: String) {
        approvingAgentRuns.remove(Self.approvalKey(runID: runID, project: project))
    }

    /// The single app-wide boundary for executing a reviewed agent plan.
    /// Duplicate clicks/windows are absorbed locally. If an external CLI won
    /// the race, its authoritative run phase turns the stale refusal into an
    /// idempotent success instead of the misleading "approval failed" report.
    func approveAgentRun(runID: String?, project: String, expectedPlanRevision: String? = nil) async -> AgentRunApprovalResult {
        guard beginAgentRunApproval(runID: runID, project: project) else {
            flash("Already starting the run in \(project)")
            return .alreadyInProgress
        }
        defer { finishAgentRunApproval(runID: runID, project: project) }

        agentPlanApprovalResults.removeValue(forKey: Self.approvalKey(runID: runID, project: project) + (expectedPlanRevision.map { "|" + $0 } ?? ""))
        flash("Starting the approved run in \(project)…")
        let args = (runID?.isEmpty == false)
            ? CommandemDispatch.approveRunArgs(runID: runID!)
            : ["approve"] + (expectedPlanRevision.map { ["--expect-plan", $0] } ?? []) + [project]
        let result = await CommandemExec.capture(commandemPath: commandemPath, args)
        if result.ok {
            flash("Approved \(project)")
            refreshProjectsFromStatus()
            return recordAgentPlanApproval(.accepted(result.combined), runID: runID, project: project, expectedPlanRevision: expectedPlanRevision)
        }

        if let runID, !runID.isEmpty,
           let run = await CommandemAgentRuns.one(commandemPath: commandemPath, runID: runID),
           AgentPhase.matches(run.phase, AgentPhase.inFlight)
            || AgentPhase(rawValue: run.phase) == .done {
            flash("Run in \(project) is already \(run.phase)")
            refreshProjectsFromStatus()
            return recordAgentPlanApproval(.alreadyStarted(phase: run.phase), runID: runID, project: project, expectedPlanRevision: expectedPlanRevision)
        }

        // Structured capture keeps stderr separate from progress on stdout.
        // A run-record observation must not replace the actual refusal reason.
        var diagnostic = result.stderr.isEmpty ? result.combined : result.stderr
        if diagnostic.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            diagnostic = "commandem exited \(result.exitCode) without a diagnostic."
        }
        flash("Approve failed: \(Self.approveFailureReason(diagnostic).prefix(120))")
        return recordAgentPlanApproval(.failed(diagnostic), runID: runID, project: project, expectedPlanRevision: expectedPlanRevision)
    }

    /// The real reason an `approve` invocation failed. `combined` is stdout
    /// then stderr, and approve's FIRST stdout line is always the progress
    /// line "commandem: executing run <id> (<project>, write permission)...",
    /// so flashing the first line made every failed approval (verify gate,
    /// budget cap, session limit, zero-change run) read as "already
    /// executing" (owner report 2026-09-25). Prefer the per-run
    /// "run <id> failed: <reason>" line, then any other stderr diagnostic,
    /// then the last non-empty line.
    nonisolated static func approveFailureReason(_ combined: String) -> String {
        let lines = combined.split(separator: "\n").map {
            $0.trimmingCharacters(in: .whitespaces)
        }.filter { !$0.isEmpty }
        if let line = lines.last(where: { $0.contains(" failed: ") && $0.contains("run ") }),
           let r = line.range(of: " failed: ") {
            return String(line[r.upperBound...])
        }
        let noise = ["executing run", "approved ", "policy: ", "changes isolated on branch",
                     "review:", "merge:", "discard:", "role "]
        if let line = lines.first(where: { l in
            l.hasPrefix("commandem:") && !noise.contains(where: { l.contains($0) })
        }) {
            return line.replacingOccurrences(of: "commandem: ", with: "")
        }
        return lines.last ?? "failed"
    }

    /// Durable, feedback-free board acknowledgement used as the shared source
    /// operation by both board-only clearing and Clear All.
    private func markAllBoardMessagesRead() async -> Set<String>? {
        guard let ids = await CommandemBoard.markAllRead(commandemPath: commandemPath)
        else { return nil }
        notificationCenter.applyReadIDs(ids)
        refreshProjectsFromStatus()
        return ids
    }

    /// The one app-wide board-clear operation used by Home, Notifications,
    /// and notification context menus.
    @discardableResult
    func clearAllBoardMessages(surface: String = "notification_center") async -> Set<String>? {
        let messages = notificationCenter.clearableItems(model: self).filter { $0.kind == .message }
        guard let ids = await markAllBoardMessagesRead() else {
            for item in messages {
                NotificationEvidence.record(item: item, stage: "failed",
                                            outcome: "failed",
                                            failureClass: "acknowledgement",
                                            surface: surface)
            }
            flash("Couldn't clear board-message notifications")
            return nil
        }
        for item in messages {
            NotificationEvidence.record(item: item, stage: "cleared", action: "mark_read",
                                        surface: surface)
        }
        flash(ids.isEmpty
            ? "No unread board messages"
            : "Cleared \(ids.count) board-message notification\(ids.count == 1 ? "" : "s")")
        return ids
    }

    /// Apple-style Clear All. Delivery observations disappear immediately;
    /// sources with acknowledgement semantics also update their durable owner.
    /// Approvals, reviews, and runs stay unresolved in their work surfaces.
    @discardableResult
    func clearAllNotifications(surface: String = "notification_center") -> Int {
        // A pending approval clears on a decision, never on Clear All or on open.
        let current = notificationCenter.clearableItems(model: self).filter { $0.kind != .approval }
        guard !current.isEmpty else { return 0 }
        _ = notificationCenter.markSeen(current)
        for item in current {
            NotificationEvidence.record(item: item, stage: "cleared", action: "clear_all",
                                        surface: surface)
        }

        let attention = NotificationCenterStore.attentionClearTargets(
            items: current, attention: attentionProjects)
        for project in attention {
            let projectItems = current.filter { $0.project == project.name }
            let keys = Set(projectItems.map(NotificationCenterStore.observationKey))
            dismissAttention(project) { [weak notificationCenter] succeeded in
                if !succeeded {
                    notificationCenter?.restore(keys)
                    for item in projectItems {
                        NotificationEvidence.record(item: item, stage: "failed",
                                                    outcome: "failed",
                                                    failureClass: "acknowledgement",
                                                    surface: surface)
                    }
                }
            }
        }

        let messages = current.filter { $0.kind == .message }
        if !messages.isEmpty {
            let keys = Set(messages.map(NotificationCenterStore.observationKey))
            Task { [weak self] in
                guard let self else { return }
                guard await markAllBoardMessagesRead() != nil else {
                    notificationCenter.restore(keys)
                    for item in messages {
                        NotificationEvidence.record(item: item, stage: "failed",
                                                    outcome: "failed",
                                                    failureClass: "acknowledgement",
                                                    surface: surface)
                    }
                    flash("Couldn't clear board-message notifications")
                    return
                }
            }
        }

        flash("Cleared \(current.count) notification\(current.count == 1 ? "" : "s")")
        return current.count
    }

    var projects: [CommandemProject] = [] {
        didSet {
            reconcileCreatedProjectOpen()
            reconcileOptimisticAttentionDismissals()
            reconcileGroupOverrides()
            recomputeBuckets()
            // Feed the transcript linkifier so <project>#<n> mission refs in chat
            // link only to REAL projects (display-only snapshot, like the copy
            // payloads -- no threading through the doc builder).
            TranscriptDoc.knownProjectNames = Set(projects.map { $0.name })
            let folders = Dictionary(projects.map { ($0.name, $0.workingDir) }, uniquingKeysWith: { first, _ in first })
            if folders != ChatTerminalHandoff.folders { ChatTerminalHandoff.folders = folders }
            // Mirror each manifest `agent =` into defaults so ChatAgentPrefs
            // resolution can honor the CLI's precedence (395.1). Change-gated
            // per key inside: a manifest agent ~never changes, so the steady
            // state is N cheap reads and ZERO defaults writes per reassign
            // (the render doctrine's no-hot-writes rule).
            if synchronizeManifestPreferences {
                manifestMirrorSync(projects.map { ($0.name, $0.agentCli) })
            }
            refreshNotificationCount()
        }
    }

    // O(1) bucket membership for per-row sidebar lookups (statusColor).
    // Recomputed once in projects.didSet so a sidebar render doesn't
    // re-filter all projects AND .contains(where:) per row (was O(N^2)).
    private(set) var attentionNames: Set<String> = []
    private(set) var activeNames: Set<String> = []
    private(set) var sidebarTreeProjection = SidebarTree.Projection([])
    // Home removes a dismissed card on click instead of waiting up to one
    // stream interval for the durable CLI acknowledgement. A quiet snapshot
    // confirms and clears this transient layer; a command failure rolls it
    // back so the card cannot disappear on a lie.
    private(set) var optimisticAttentionDismissals: [String: CommandemProject] = [:]

    private func recomputeBuckets() {
        var att = Set<String>()
        var act = Set<String>()
        for p in projects {
            switch p.bucket {
            case AttentionBucket.attention.rawValue:
                if optimisticAttentionDismissals[p.name] == nil { att.insert(p.name) }
            case AttentionBucket.active.rawValue: act.insert(p.name)
            default: break // quiet / nil -> neither set
            }
        }
        // GUARDED assigns. Under @Observable a write publishes unconditionally,
        // with no equality check of its own -- so re-assigning an IDENTICAL set
        // still invalidates every view that reads it (every sidebar row's
        // statusColor/statusText). Membership changes far less often than the
        // array does: a snapshot tick that only moved a commit subject or a
        // dirty flag leaves both sets identical, and used to broadcast twice
        // anyway. Same reasoning as the guarded writes in the stream's snapshot
        // case and CommandemChat.flushRender.
        if attentionNames != att { attentionNames = att }
        if activeNames != act { activeNames = act }
        let sidebar = SidebarTree.Projection(projects)
        if sidebarTreeProjection != sidebar { sidebarTreeProjection = sidebar }
    }

    private func reconcileOptimisticAttentionDismissals() {
        guard !optimisticAttentionDismissals.isEmpty else { return }
        let rawAttention = Dictionary(projects.compactMap { project in
            project.bucket == AttentionBucket.attention.rawValue
                ? (project.name, project) : nil
        }, uniquingKeysWith: { first, _ in first })
        optimisticAttentionDismissals = optimisticAttentionDismissals.filter {
            name, dismissedSnapshot in rawAttention[name] == dismissedSnapshot
        }
    }

    /// Begin the immediate presentation half of a Home dismissal. Kept
    /// separate from the subprocess call so the state transition is directly
    /// testable without launching a user's CLI from a unit test.
    func beginAttentionDismissal(_ project: CommandemProject) {
        guard project.bucket == AttentionBucket.attention.rawValue else { return }
        guard optimisticAttentionDismissals[project.name] == nil else { return }
        optimisticAttentionDismissals[project.name] = project
        recomputeBuckets()
    }

    func cancelAttentionDismissal(_ project: String) {
        guard optimisticAttentionDismissals.removeValue(forKey: project) != nil else { return }
        recomputeBuckets()
    }

    /// The single attention-dismissal boundary used by Home, Notifications,
    /// and bulk Clear All. Views may observe completion only to reconcile
    /// their own presentation state; the durable acknowledgement and shared
    /// optimistic bucket transition live here.
    func dismissAttention(_ project: CommandemProject,
                          completion: ((Bool) -> Void)? = nil) {
        beginAttentionDismissal(project)
        let path = commandemPath
        Task {
            let result = await CommandemExec.capture(
                commandemPath: path,
                CommandemDispatch.ackArgs(project: project.name, clear: false))
            if result.ok {
                flash("Dismissed \(project.name)")
                // Ack state is persisted outside the project registry watched
                // by the stream. Pull once so every surface receives the quiet
                // bucket promptly instead of relying indefinitely on the
                // optimistic layer.
                refreshProjectsFromStatus()
                completion?(true)
            } else {
                cancelAttentionDismissal(project.name)
                let detail = result.combined.split(separator: "\n").first.map(String.init)
                    ?? "acknowledgement failed"
                flash("Couldn't dismiss \(project.name): \(detail.prefix(90))")
                completion?(false)
            }
        }
    }
    // streamDisconnectedAt stamps the most recent true->false EDGE of
    // streamConnected (nil while connected) -- the timing signal
    // BearMoodDebouncer (PolarBear.swift) needs to tell a transient
    // reconnect blip from a standing outage. Seeded at construction (never
    // connected yet counts as "disconnected since launch") so the same
    // debounce applies before the stream subprocess has even spawned once.
    // A repeated false->false write (still failing, e.g. binary not found)
    // intentionally does NOT re-stamp: the elapsed-disconnected duration
    // must accumulate across retries, not reset on every one.
    var streamConnected: Bool = false {
        didSet {
            guard streamConnected != oldValue else { return }
            streamDisconnectedAt = streamConnected ? nil : Date()
        }
    }
    private(set) var streamDisconnectedAt: Date? = Date()
    // Feed availability is distinct from a successfully spawned transport.
    // B6 owned receivers showed cached/unknown snapshots replacing known
    // sections, while ordinary EOF already retained them. Never infer source
    // availability from project errors: fresh genuine errors stay actionable.
    enum ProjectFeedIssue: Equatable {
        case cached, unknownFreshness, stopRequested, binaryMissing, spawnFailed
        case snapshotDecodeFailed, statusUnavailable, streamSilence, exitPending
        case exited(Int32), signalled(Int32)
        case sourceIncomplete(SourceAvailabilityReason), sourceAvailabilityUnreadable

        var caption: String {
            switch self {
            case .sourceIncomplete(let reason): return "\(SourceAvailabilitySource.polaris.displayName) source incomplete (\(reason.caption))"
            case .sourceAvailabilityUnreadable: return "\(SourceAvailabilitySource.polaris.displayName) availability unreadable"
            case .cached: return "cached source"
            case .unknownFreshness: return "freshness unavailable"
            case .stopRequested: return "stream stop requested"
            case .binaryMissing: return "binary unavailable"
            case .spawnFailed: return "stream launch failed"
            case .snapshotDecodeFailed: return "snapshot unreadable"
            case .statusUnavailable: return "status refresh failed"
            case .streamSilence: return "stream silent"
            case .exitPending: return "stream exit unconfirmed"
            case .exited(let code): return "exit \(code)"
            case .signalled(let signal): return "signal \(signal)"
            }
        }
    }
    private(set) var hasProjectFeedSnapshot = false

    /// The first-run "Add a project" setup shows only when the project list has
    /// actually loaded and is empty. Before the first snapshot `projects` is
    /// empty too, so keying on emptiness alone flashed setup at every launch.
    var showsFirstRunSetup: Bool {
        hasProjectFeedSnapshot && projects.isEmpty && projectFeedIssue == nil
    }
    private(set) var projectFeedUnavailableSince: Date?
    private(set) var projectFeedIssue: ProjectFeedIssue?
    private(set) var projectSourceAvailability: ProjectSourceAvailability = .notReported

    func markProjectFeedUnavailable(_ issue: ProjectFeedIssue, now: Date = Date()) {
        // Retries, hello and another failure must not advance the first outage.
        if projectFeedUnavailableSince == nil { projectFeedUnavailableSince = now }
        if projectFeedIssue != issue { projectFeedIssue = issue }
    }

    @discardableResult
    func acceptProjectSnapshot(_ incoming: [CommandemProject], stale: Bool?,
                               sourceTime: Date? = nil, now: Date = Date(),
                               availability: ProjectSourceAvailability = .notReported) -> Bool {
        switch availability {
        case .incomplete(let reason):
            if projectSourceAvailability != availability { projectSourceAvailability = availability }
            markProjectFeedUnavailable(.sourceIncomplete(reason), now: now)
            return false
        case .invalid:
            if projectSourceAvailability != availability { projectSourceAvailability = availability }
            markProjectFeedUnavailable(.sourceAvailabilityUnreadable, now: now)
            return false
        case .notReported: break
        }
        let hadSnapshot = hasProjectFeedSnapshot || !projects.isEmpty
        let sameProjects = incoming == projects
        let mayReplace = stale == false || !hadSnapshot
        let changed = mayReplace && !sameProjects
        if changed { projects = incoming }
        if mayReplace, !hasProjectFeedSnapshot { hasProjectFeedSnapshot = true }
        if stale == false {
            if projectSourceAvailability != .notReported { projectSourceAvailability = .notReported }
            let recovered = projectFeedUnavailableSince != nil
            if projectFeedUnavailableSince != nil { projectFeedUnavailableSince = nil }
            if projectFeedIssue != nil { projectFeedIssue = nil }
            if changed || recovered { lastUpdated = now }
        } else {
            markProjectFeedUnavailable(stale == true ? .cached : .unknownFreshness, now: now)
            // A rejected different cache does not describe the retained rows.
            // Identical cached rows can still carry a more precise source time.
            if mayReplace || sameProjects, lastUpdated != sourceTime { lastUpdated = sourceTime }
        }
        return changed
    }

    var lastError: String? = nil
    var commandemPath: String? = nil
    var lastUpdated: Date? = nil
    // Transient, auto-clearing status line for fire-and-forget actions.
    var toast: String? = nil
    var flashAction: ActionFlash? = nil

    /// A newer build is installed than the one running (see AppUpdateWatch).
    /// Flips false -> true once per process; a newer installed build advances
    /// updateObservationRevision so a cleared notification can surface again.
    var updateAvailable = false {
        didSet { refreshNotificationCount() }
    }
    /// Installed-build identity used by the Notifications seen layer. A later
    /// build is a new observation even though the visible row copy is the same.
    var updateObservationRevision = "" {
        didSet { refreshNotificationCount() }
    }
    /// The post-commit hook's background app build FAILED, so the installed
    /// bundle is behind the commit (2026-09-27: two silent build deaths in
    /// one night, each noticed hours later). Read from <support>/
    /// hook_build_failed by AppUpdateWatch.recheck; nil once a build succeeds.
    var hookBuildFailure: AppUpdateWatch.HookBuildFailure? = nil

    /// A pending request to open a file in the detail's second pane (set by a
    /// file-link tap via FileLinkOpen, consumed + cleared by CommandemWindow).
    /// The bus that lets a deeply-nested chat view open a file in-app without
    /// threading a closure down to it.
    var openFileRequest: FileOpenRequest? = nil
    /// A chat tool-result image to show in the existing transient image pane.
    /// Kept separate from file requests because image cache paths do not belong
    /// to a registered project and must never be persisted as workspace layout.
    var openImageRequest: URL? = nil
    private(set) var createdProjectOpenRequest: CreatedProjectOpenRequest? = nil
    private(set) var createdProjectOpenReady: CreatedProjectOpenDelivery? = nil
    @ObservationIgnored private var createdProjectOpenDeadlineTask: Task<Void, Never>?

    /// A successful creation/registration handoff. Callers that already pulled
    /// status retain that pull and pass refresh:false; drops/Dock/retry use true.
    @discardableResult
    func requestCreatedProjectOpen(_ target: CreatedProjectOpenTarget,
                                   refresh: Bool = true) -> UUID? {
        cancelCreatedProjectOpen()
        let normalized: CreatedProjectOpenTarget
        switch CreatedProjectOpenResolver.normalized(target) {
        case .success(let value): normalized = value
        case .failure(let cause):
            flash("Couldn't open \(target.displayName): \(cause.explanation).")
            return nil
        }
        // Accepted new intent supersedes an older unresolved legacy target.
        // Do this only after normalization, so invalid input does not erase it.
        pendingNavigation = nil
        pendingNavigationReason = nil
        let request = CreatedProjectOpenRequest(id: UUID(), target: normalized,
            deadline: ProcessInfo.processInfo.systemUptime + 10)
        createdProjectOpenRequest = request
        flash("Opening \(normalized.displayName)…")
        // The existing Window switch owns sheet/Home/sidebar presentation.
        pendingWindowCommand = "projectCreatedOpenWaiting"
        createdProjectOpenDeadlineTask = Task { [weak self] in
            do { try await Task.sleep(nanoseconds: 10_000_000_000) }
            catch { return }
            guard !Task.isCancelled else { return }
            self?.expireCreatedProjectOpen(id: request.id,
                now: ProcessInfo.processInfo.systemUptime)
        }
        reconcileCreatedProjectOpen()
        if refresh { refreshProjectsFromStatus() }
        return request.id
    }

    func cancelCreatedProjectOpen(id: UUID? = nil) {
        guard id == nil || createdProjectOpenRequest?.id == id else { return }
        createdProjectOpenDeadlineTask?.cancel()
        createdProjectOpenDeadlineTask = nil
        createdProjectOpenRequest = nil
        createdProjectOpenReady = nil
        if pendingWindowCommand == "projectCreatedOpenWaiting"
            || pendingWindowCommand == "projectCreatedOpen" {
            pendingWindowCommand = nil
        }
    }

    /// Event-driven: projects.didSet is the arrival witness, including a
    /// same-count replacement. Empty steady state does no project scan/work.
    private func reconcileCreatedProjectOpen() {
        guard let request = createdProjectOpenRequest else { return }
        if CreatedProjectOpenResolver.expired(request, now: ProcessInfo.processInfo.systemUptime) {
            failCreatedProjectOpen(request, cause: .timedOut)
            return
        }
        switch CreatedProjectOpenResolver.resolve(request.target, projects: projects) {
        case .waiting:
            if createdProjectOpenReady != nil {
                failCreatedProjectOpen(request, cause: .changedBeforeDelivery)
            }
        case .refused(let cause):
            failCreatedProjectOpen(request, cause: cause)
        case .ready(let project):
            if let ready = createdProjectOpenReady, ready.requestID == request.id {
                guard ready.project.name == project.name,
                      CreatedProjectOpenResolver.directory(ready.project.workingDir)
                        == CreatedProjectOpenResolver.directory(project.workingDir) else {
                    failCreatedProjectOpen(request, cause: .changedBeforeDelivery)
                    return
                }
                return // Do not publish volatile project updates or redeliver.
            }
            createdProjectOpenReady = .init(requestID: request.id, project: project)
            pendingWindowCommand = "projectCreatedOpen"
        }
    }

    /// Window consumes only this request's current exact project, once. The
    /// deadline remains owned until here; a queued ready value is not delivery.
    func consumeCreatedProjectOpen() -> CreatedProjectOpenDelivery? {
        guard let request = createdProjectOpenRequest,
              let ready = createdProjectOpenReady, ready.requestID == request.id else { return nil }
        guard !CreatedProjectOpenResolver.expired(request, now: ProcessInfo.processInfo.systemUptime) else {
            failCreatedProjectOpen(request, cause: .timedOut)
            return nil
        }
        switch CreatedProjectOpenResolver.resolve(request.target, projects: projects) {
        case .waiting:
            failCreatedProjectOpen(request, cause: .changedBeforeDelivery)
            return nil
        case .refused(let cause):
            failCreatedProjectOpen(request, cause: cause)
            return nil
        case .ready(let project):
            guard project.name == ready.project.name,
                  CreatedProjectOpenResolver.directory(project.workingDir)
                    == CreatedProjectOpenResolver.directory(ready.project.workingDir) else {
                failCreatedProjectOpen(request, cause: .changedBeforeDelivery)
                return nil
            }
            let delivery = CreatedProjectOpenDelivery(requestID: request.id, project: project)
            cancelCreatedProjectOpen(id: request.id)
            return delivery
        }
    }

    /// The Window calls this only after consuming the exact request and
    /// restoring its project panes. This describes staging, never approval.
    func showCreatedProjectOpenCompletion(_ delivery: CreatedProjectOpenDelivery,
                                         request: CreatedProjectOpenRequest) {
        guard delivery.requestID == request.id,
              case .ready = CreatedProjectOpenResolver.resolve(request.target,
                                                              projects: [delivery.project]) else { return }
        if request.target.postOpenHint == .buildTaskStaged {
            flash("Build task staged. Review it in Command Center.",
                  actionTitle: "Open Command Center") { [weak self] in
                self?.queueWindowCommand("missionControl", because: "project-created")
            }
        } else {
            flash("Opened \(delivery.project.name) (just created or registered)")
        }
    }

    func expireCreatedProjectOpen(id: UUID, now: TimeInterval) {
        guard let request = createdProjectOpenRequest, request.id == id,
              CreatedProjectOpenResolver.expired(request, now: now) else { return }
        failCreatedProjectOpen(request, cause: .timedOut)
    }

    private func failCreatedProjectOpen(_ request: CreatedProjectOpenRequest,
                                       cause: CreatedProjectOpenFailure) {
        guard createdProjectOpenRequest?.id == request.id else { return }
        cancelCreatedProjectOpen(id: request.id)
        flash("Created \(request.target.displayName), but \(cause.explanation).",
              actionTitle: "Open") { [weak self] in
            self?.requestCreatedProjectOpen(request.target, refresh: true)
        }
    }

    var pendingNavigation: String? = nil
    /// Why pendingNavigation was set, for the paths that are NOT a direct
    /// user click on the target (a commandem:// link, a deferred just-added
    /// open). CommandemWindow flashes it on consumption so the app never
    /// changes project silently (2026-08-09: a selection move with no named
    /// cause read as "my project's window just disappeared"). Click paths
    /// (sidebar, dock menu, feed) leave it nil.
    var pendingNavigationReason: String? = nil

    /// Set by navigateFromNotification: the selection to restore once
    /// preNotificationRestoreTarget's approval banner clears. Both nil
    /// outside that one flow. 2026-09-25 owner report: opening a project
    /// from Notifications to approve its plan never returned to whatever was
    /// open before -- Commandem had no "remember where I was" concept at
    /// all, for ANY navigation. This is deliberately narrow (notification
    /// opens only, not every programmatic navigate) rather than a general
    /// history stack.
    var preNotificationSelection: String? = nil
    var preNotificationRestoreTarget: String? = nil
    /// True once the restore target has been OBSERVED needing approval at
    /// least once. Guards against restoring on the very first snapshot tick
    /// after navigating, before that project's live phase has loaded --
    /// without this, "not yet needing approval" and "no longer needing
    /// approval" are indistinguishable and the restore could fire instantly.
    var preNotificationArmed = false

    /// Opening a project FROM the notification center (as opposed to a
    /// direct sidebar/dock click) arms a return trip: once `project`'s
    /// approval banner clears, CommandemWindowView restores the selection
    /// captured here. A second notification open before the first resolves
    /// re-targets the arm at the new project but keeps the ORIGINAL
    /// pre-notification selection, so a chain of notification hops still
    /// lands back at the true starting point.
    func navigateFromNotification(to project: String, currentSelection: String?) {
        if preNotificationRestoreTarget == nil {
            preNotificationSelection = currentSelection
        }
        preNotificationRestoreTarget = project
        preNotificationArmed = false
        navigate(to: project, reason: "opened from Notifications")
    }

    /// Cancel a pending restore without firing it -- the user navigated
    /// elsewhere on their own before the plan resolved, so snapping them
    /// back to the pre-notification selection would now yank them away from
    /// where they actually are.
    func cancelNotificationRestore() {
        preNotificationSelection = nil
        preNotificationRestoreTarget = nil
        preNotificationArmed = false
    }

    /// What to do with the notification-restore watch on this snapshot tick.
    /// Pure over its inputs so the arm/restore edge cases are unit-testable
    /// without a live model or a running app.
    enum NotificationRestoreAction: Equatable { case none, arm, restore, cancel }

    /// `needsApproval` is the restore target's CURRENT phase (nil/false if
    /// the project isn't in the live snapshot, e.g. it was just removed).
    /// `selectionMatchesTarget` is false once the user has manually navigated
    /// away from the target before its plan resolved.
    static func notificationRestoreAction(
        armed: Bool, needsApproval: Bool, selectionMatchesTarget: Bool
    ) -> NotificationRestoreAction {
        guard selectionMatchesTarget else { return .cancel }
        if needsApproval { return armed ? .none : .arm }
        return armed ? .restore : .none
    }

    /// Route ALL programmatic navigation through here: setting a new target
    /// always REPLACES the reason, so a stale reason from an earlier
    /// (unsatisfied) request can never label a later unrelated move.
    func navigate(to project: String, reason: String? = nil) {
        cancelCreatedProjectOpen()
        pendingNavigation = project
        pendingNavigationReason = reason
    }

    /// A pending request to focus the home command inlet in a given mode
    /// ("goal" | "command" | "queue" | "message"). Set by the Broadcast
    /// entry points (palette, toolbar, app menu), consumed + cleared by
    /// HomeCommandBar -- the review-C3 consolidation: the inlet is the ONE
    /// broadcast surface, so "Broadcast" anywhere means "focus the inlet".
    var pendingInletMode: String? = nil

    /// A pending request to open the Review & Merge cockpit EXPANDED on one
    /// agent branch ("project\tbranch", BranchReviewView.BranchRow.id). Set
    /// by a home branch-row tap (review C4: a row saying an agent spent
    /// \$0.42 producing a branch offered no way to review it -- the product's
    /// payoff moment as passive pixels), consumed + cleared by the cockpit.
    var pendingReviewBranch: String? = nil
    // Set by the macOS app menu bar (the Commands menu): the window opens and
    // runs the named action (palette/add/allGraph/usage/health/activity/
    // approvals). Auto-cleared once the window dispatches it.
    @ObservationIgnored private var pendingWindowOrigin: WindowFocusEvidence.Origin?
    var pendingWindowCommand: String? = nil {
        didSet { pendingWindowOrigin = pendingWindowCommand == nil ? nil : WindowFocusEvidence.origin }
    }

    /// The queued command can outlive its URL, notification or menu callback.
    /// A replacement supersedes the previous origin, just as it supersedes the command.
    func queueWindowCommand(_ command: String, because reason: StaticString,
                            file: StaticString = #fileID, line: UInt = #line) {
        guard WindowFocusEvidence.isPaneCommand(command) else {
            pendingWindowCommand = command
            return
        }
        WindowFocusEvidence.withRoute(.named(reason), file: file, line: line) {
            pendingWindowCommand = command
        }
    }

    func receivingWindowCommand(_ handle: @escaping (String?) -> Void) -> (String?) -> Void {
        { command in
            // Another window or a newer request can change the slot before SwiftUI calls us.
            let origin = self.pendingWindowCommand == command ? self.pendingWindowOrigin : nil
            WindowFocusEvidence.withOrigin(origin) { handle(command) }
        }
    }
    var pendingReplayRunID: String? = nil
    /// One-shot: a validated commandem://install link. Discover resolves it and
    /// shows the Will install pane; opening a link never installs.
    var pendingInstallLink: InstallLink? = nil
    /// Why the last install link was rejected (or an item was not found); shown
    /// as a dismissible banner in Discover until the owner clears it.
    var installLinkNotice: String? = nil
    /// One-shot: a project to scope the Usage pane to (`commandem://usage/<project>`
    /// or a project's own Usage link). nil opens it for every project.
    var pendingUsageProject: String? = nil

    func openUsage(for project: String) {
        pendingUsageProject = project
        pendingWindowCommand = "usageDetails"
    }
    /// Run id a finished-run notification wants Run Reports filtered to; read and
    /// cleared by the window's "receipts" command (see NotificationRouteApplier).
    var pendingReceiptsRunID: String? = nil
    /// Consumed by the Inbox Review list when its exact recovery row arrives.
    var pendingInboxFocusID: String? = nil

    func openPrivacyRecovery(_ episodeID: String) {
        pendingInboxFocusID = episodeID
        pendingWindowCommand = "inbox"
    }
    /// One-shot: open Run Reports with this text in its filter box (not a run id).
    var pendingReceiptsFilter: String? = nil
    /// Run id whose Debrief the window should open (see openDebrief(runID:)).
    var pendingDebriefRunID: String? = nil
    var pendingReplayCompareID: String? = nil
    var pendingContextOwner: String? = nil
    var pendingContextTurn: Int? = nil
    // Installed themes + the active one, for the menu-bar Theme switcher. Loaded
    // at launch and refreshed after any theme change (import/activate).
    var themeNames: [String] = []
    var activeThemeName: String = ""

    func refreshThemes() {
        Task { @MainActor in
            let inst = await ThemeStore.installed(commandemPath: commandemPath)
            themeNames = inst.names
            activeThemeName = inst.active
        }
    }
    // Set by the menu-bar dropdown's "Monitor" item: the window opens and
    // auto-presents the Monitor pane. Auto-clears once the window acts on it.
    var pendingMonitor = false
    // Cross-project approval inbox: pending tool approvals from every
    // live chat, fed by the stream's `approvals` event (replaced
    // wholesale each time it changes).
    var pendingApprovals: [ApprovalItem] = [] {
        didSet { refreshNotificationCount() }
    }

    // Monitor's optional stream lane. It is populated only by the app's
    // `stream --monitor` child; the workspace retains one-shot polling as its
    // base-generation mismatch and process-recovery path.
    var monitorSnapshot: CommandemMonitor.Snapshot? = nil
    var monitorTransitions: [CommandemMonitor.Transition] = []

    // Remote execution-surface (Outpost fleet node) runs that need YOU --
    // failed or awaiting-approval, folded into the SAME attention view as
    // local work (S4). Rides the stream's `snapshot` event under the additive
    // `fleet_attention` key (internal/stream SnapshotFull), so the home shows
    // node attention with no extra subprocess poll. Empty in the common case
    // (no `commandem fleet` nodes registered); guarded-assigned on change.
    var fleetAttention: [FleetAttnItem] = [] {
        didSet { refreshNotificationCount() }
    }

    // Go's review queue excludes pull-request lookup. This is independent of
    // project buckets and the locally filtered Notifications count. nil means
    // the current snapshot did not supply a usable count (including old CLIs).
    var reviewTotal: Int? = nil

    /// Native actionable Inbox domain: canonical persistent rows plus live
    /// content-free recovery overlays. The Go stream count above stays raw.
    var effectiveReviewProjection: EffectiveReviewProjection {
        let projection = privacyRecoveryInbox.projection
        // Before identities arrive, the Go count is only another lower-bound
        // witness. Taking max avoids counting the same Standard wire item twice.
        guard !privacyRecoveryInbox.hasSnapshot, let reviewTotal, reviewTotal > projection.knownCount else { return projection }
        return EffectiveReviewProjection(items: projection.items, knownCount: reviewTotal,
                                         health: projection.health, warnings: projection.warnings)
    }
    var effectiveReviewTotal: Int? {
        let known = effectiveReviewProjection.knownCount
        return privacyRecoveryInbox.hasSnapshot || reviewTotal != nil || known > 0 ? known : nil
    }
    var effectiveReviewCountLabel: String {
        guard let total = effectiveReviewTotal else { return "-" }
        return "\(total)" + (effectiveReviewProjection.isComplete ? "" : "+")
    }

    @discardableResult
    func refreshEffectiveInbox(includePRs: Bool = false) async -> CommandemInbox.FetchResult {
        inboxFetchGeneration += 1
        let generation = inboxFetchGeneration
        let result = await CommandemInbox.fetch(commandemPath: commandemPath, includePRs: includePRs)
        if generation >= inboxAcceptedGeneration {
            inboxAcceptedGeneration = generation
            if !privacyRecoveryInbox.accept(result) { return .unavailable }
        } else {
            return .unavailable // A superseded read cannot certify current source health.
        }
        return result
    }

    @discardableResult
    func checkPrivacyRecoveryReviewStatus() async -> Bool {
        guard let checker = privacyRecoveryStatusChecker else {
            flash("Privacy recovery review status is unavailable; the item remains in Inbox.")
            return false
        }
        let reconciled = await privacyRecoveryInbox.checkReviewStatus(receiver: checker)
        if !reconciled { flash("Review status is still unavailable; no item was dismissed.") }
        return reconciled
    }

    @discardableResult
    func reviewPrivacyRecovery(_ id: String) async -> Bool {
        guard let receiver = privacyRecoveryReviewer else {
            flash("Privacy recovery review is unavailable; the item remains in Inbox.")
            return false
        }
        let reviewed = await privacyRecoveryInbox.review(id, receiver: receiver)
        if !reviewed { flash("Privacy recovery review could not be confirmed; the item remains in Inbox.") }
        return reviewed
    }

    // An undoable action just ran (a bulk dismiss/snooze/group change):
    // shows an "… · Undo" banner that reverses it. Auto-clears after a
    // few seconds. The closure captures whatever's needed to undo.
    var undoBanner: UndoBanner? = nil
    @ObservationIgnored private var undoClearTask: Task<Void, Never>?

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
    var groupOverrides: [String: String] = [:]

    // effectiveGroup is a project's group with the optimistic override
    // applied; "" / nil means ungrouped. Use this everywhere the sidebar
    // groups or labels by group so an edit shows immediately.
    func effectiveGroup(_ p: CommandemProject) -> String? {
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

    @ObservationIgnored private var toastClear: Task<Void, Never>?

    // flash shows a brief status message. Optimistic — dispatch is
    // fire-and-forget, so this confirms the action was *sent*, not its
    // exit; the stream surfaces the actual state change.
    func flash(_ message: String) {
        toastClear?.cancel()
        toastClear = nil
        flashAction = nil
        toast = message
        toastClear = Task { [weak self] in
            try? await Task.sleep(nanoseconds: 2_600_000_000)
            if !Task.isCancelled { self?.toast = nil }
        }
    }

    /// Actionable flashes persist until explicitly acted on or replaced.
    /// `autoDismissAfter` is opt-in: a recovery action (created-project open)
    /// must wait for the owner, while a confirmation with Undo can lapse.
    func flash(_ message: String, actionTitle: String, autoDismissAfter: TimeInterval? = nil,
               action: @escaping () -> Void) {
        toastClear?.cancel()
        toastClear = nil
        toast = message
        let flash = ActionFlash(title: actionTitle, perform: action)
        flashAction = flash
        if let lifetime = autoDismissAfter {
            toastClear = Task { [weak self] in
                try? await Task.sleep(nanoseconds: UInt64(max(0, lifetime) * 1_000_000_000))
                // Only the flash that scheduled this lapse may clear it; a
                // newer toast or an Undo already replaced or consumed it.
                if !Task.isCancelled, self?.flashAction?.id == flash.id { self?.dismissFlash() }
            }
        }
    }

    /// The toast's close button: drop the message and its action together.
    func dismissFlash() {
        toastClear?.cancel()
        toastClear = nil
        flashAction = nil
        toast = nil
    }

    func performFlashAction(id: UUID) {
        guard let current = flashAction, current.id == id else { return }
        flashAction = nil
        toast = nil
        current.perform()
    }

    // runCaptured runs a commandem verb to completion and flashes the
    // REAL result — for destructive/important verbs (remove, register,
    // run, stop) where an optimistic "done" toast would lie if the
    // command actually failed. (open/ack/snooze stay fire-and-forget:
    // the stream reflects those, and they rarely fail.)
    // onSuccess (S14, the Swarms live page): a caller that owns its own
    // follow-up refresh (e.g. re-polling one swarm's `show`/`report` right
    // after a control succeeds, rather than waiting for the next poll tick)
    // passes a closure here instead of duplicating runCaptured's flash/
    // error-line logic. Optional + defaulted so every existing call site is
    // unaffected.
    func runCaptured(_ args: [String], path: String?,
                     success: String, failure: String,
                     refreshOnSuccess: Bool = false,
                     onSuccess: (() -> Void)? = nil) {
        Task {
            let r = await CommandemExec.capture(commandemPath: path, args)
            if r.ok {
                flash(success)
                // A verb that mutates the registry (add / rename / repoint /
                // remove) must not wait on the ~3s stream tick to show -- and
                // the stream's FS watcher only watches the CONNECT-TIME project
                // set, so a brand-new project's dir isn't watched at all. Pull a
                // fresh list immediately so the change appears at once.
                if refreshOnSuccess { refreshProjectsFromStatus() }
                onSuccess?()
            } else {
                // The CLI's own text, verbatim (truncated for the toast) --
                // never a Swift-authored re-statement of why it refused. A
                // swarm control's refusal (e.g. "above the caps this swarm
                // was authorized with...") is the policy explanation; this
                // app never re-derives that reason on its own.
                let line = r.combined.split(separator: "\n").first
                    .map(String.init) ?? "failed"
                flash("\(failure): \(line.prefix(90))")
            }
        }
    }

    /// Force an immediate project-list refresh from `commandem status --json`,
    /// bypassing the ~3s stream tick. Called right after a registry mutation so
    /// a just-added/renamed/repointed project appears at once instead of
    /// sitting invisible until the next tick (or, for a new dir the connect-time
    /// FS watcher never watches, until the app relaunched -- field report
    /// 2026-08-21). The stream stays the source of truth; this only closes the
    /// latency gap for a mutation the user just performed.
    func refreshProjectsFromStatus() {
        guard !LiveSoak.ownsProjects else { return } // the soak owns the list
        let path = commandemPath
        Task { [weak self] in
            let r = await CommandemExec.capture(commandemPath: path, ["status", "--json"])
            guard let self else { return }
            guard r.ok, let data = r.output.data(using: .utf8),
                  let env = try? JSONDecoder().decode(StatusProjectsEnvelope.self, from: data)
            else { self.markProjectFeedUnavailable(.statusUnavailable); return }
            self.acceptProjectSnapshot(env.projects, stale: false, availability: env.sourceAvailability)
        }
    }

    // Window drops preserve init-if-missing; Dock preserves add-only. A
    // single unique folder opens, while a multi-folder gesture only registers.
    func addProjectAtPath(_ path: String) {
        addSingleProjectAtPath(path, scaffoldIfMissing: true)
    }

    func addProjectsAtPaths(_ paths: [String], scaffoldIfMissing: Bool = true) {
        var seen = Set<String>()
        let unique = paths.map { URL(fileURLWithPath: $0).standardizedFileURL.path }
            .filter { seen.insert($0).inserted }
        guard !unique.isEmpty else { return }
        if unique.count == 1 {
            if scaffoldIfMissing { addProjectAtPath(unique[0]) }
            else { addSingleProjectAtPath(unique[0], scaffoldIfMissing: false) }
            return
        }
        // A multi-folder action supersedes any earlier pending auto-open.
        // Its late project arrival must not navigate during this batch.
        cancelCreatedProjectOpen()
        let context = CreatedProjectRegistrationContext(projects: projects)
        Task {
            var addedNames = Set<String>()
            var updatedNames = Set<String>()
            var registered = false
            var failures: [String] = []
            for path in unique {
                // Already registered directories are neither re-added nor
                // opened as part of a multi-folder gesture.
                if registeredProject(at: path) != nil { continue }
                let result = await registerDroppedProject(path, scaffoldIfMissing: scaffoldIfMissing)
                if result.registered { registered = true }
                if let target = result.target, let name = target.expectedName {
                    if context.wasKnown(target) { updatedNames.insert(name) }
                    else { addedNames.insert(name) }
                }
                if let failure = result.failure { failures.append(failure) }
            }
            if registered { refreshProjectsFromStatus() }
            var summary = "Added \(addedNames.count) projects"
            if !updatedNames.isEmpty { summary += "; updated " + updatedNames.sorted().joined(separator: ", ") }
            if !failures.isEmpty { summary += "; " + failures.joined(separator: "; ") }
            flash(summary)
            // No new request or legacy navigation is emitted for this batch.
        }
    }

    private func registeredProject(at path: String) -> CommandemProject? {
        let root = URL(fileURLWithPath: path).standardizedFileURL.path
        return projects.first {
            URL(fileURLWithPath: ($0.workingDir as NSString).expandingTildeInPath)
                .standardizedFileURL.path == root
        }
    }

    private func addSingleProjectAtPath(_ path: String, scaffoldIfMissing: Bool) {
        var isDir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: path, isDirectory: &isDir), isDir.boolValue else {
            flash("Drop a folder to add it as a project")
            return
        }
        let root = URL(fileURLWithPath: path).standardizedFileURL.path
        if let existing = registeredProject(at: root) {
            navigate(to: existing.name)
            flash("Opening \(existing.name)")
            return
        }
        let name = (root as NSString).lastPathComponent
        let context = CreatedProjectRegistrationContext(projects: projects)
        flash("Registering \(name)…")
        Task {
            let result = await registerDroppedProject(root, scaffoldIfMissing: scaffoldIfMissing)
            guard result.registered else {
                flash(result.failure ?? "Couldn't add \(name)")
                return
            }
            guard let target = result.target else {
                refreshProjectsFromStatus()
                flash(result.failure ?? "Registered \(name), but its project identity was unavailable")
                return
            }
            if context.wasKnown(target) {
                // Successful re-registration/repoint retains refresh and
                // completion but adds no new auto-open behavior.
                refreshProjectsFromStatus()
                flash("Registered \(target.displayName)")
                return
            }
            // Status/ordinary text must not erase a synchronous refusal/action.
            flash("Registered \(target.displayName). Opening now.")
            requestCreatedProjectOpen(target, refresh: true)
        }
    }

    private func registerDroppedProject(_ path: String, scaffoldIfMissing: Bool)
        async -> (registered: Bool, target: CreatedProjectOpenTarget?, failure: String?) {
        let name = (path as NSString).lastPathComponent
        var isDir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: path, isDirectory: &isDir), isDir.boolValue else {
            return (false, nil, "\(name): not a folder")
        }
        let executable = commandemPath
        if scaffoldIfMissing && !commandemManifestExists(inDir: path) {
            let result = await CommandemExec.capture(commandemPath: executable, ["init", path])
            guard result.ok else {
                return (false, nil, "Couldn't scaffold \(name): \(result.combined.prefix(90))")
            }
        }
        let result = await CommandemExec.capture(commandemPath: executable, ["add", path, "--json"])
        guard result.ok else {
            return (false, nil, "Couldn't add \(name): \(result.combined.prefix(90))")
        }
        guard let target = CreatedProjectRegistrationReceipt.target(from: result.output) else {
            return (true, nil, "Registered \(name), but the backend returned no valid project identity")
        }
        return (true, target, nil)
    }

    // Bucket grouping reads the Go-computed `bucket` field from the
    // stream snapshot (rules.Bucket) rather than re-deriving the policy
    // here -- the shell no longer mirrors attention/active rules, so it
    // can't silently disagree with `commandem status`. A nil bucket (older
    // binary / non-stream decode) falls into quiet. The three groups
    // partition the project list exactly.
    var attentionProjects: [CommandemProject] {
        // Ranked most-urgent-first (rules.Urgency, Go-computed), stable by name
        // within a tier -- so the "what needs me" list reads top-down, matching
        // `commandem status`.
        projects.filter {
            $0.bucket == AttentionBucket.attention.rawValue
                && optimisticAttentionDismissals[$0.name] == nil
        }
            .sorted {
                let a = $0.urgency ?? 0, b = $1.urgency ?? 0
                if a != b { return a > b }
                return $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending
            }
    }

    var activeProjects: [CommandemProject] {
        projects.filter { $0.bucket == AttentionBucket.active.rawValue }
    }

    var quietProjects: [CommandemProject] {
        projects.filter {
            $0.bucket != AttentionBucket.attention.rawValue
                && $0.bucket != AttentionBucket.active.rawValue
        }
    }
}

// CommandemProject mirrors the Go side's project.Project type with
// matching JSON tags. Decodes directly from snapshot payloads.
struct CommandemProject: Codable, Identifiable, Hashable {
    struct TokenBudget: Codable, Hashable {
        let limit: Int64
        let used: Int64
        let percent: Int
        let window: String
        let scope: String
        let partial: Bool
        let unreportedRuns: Int?
        let measuredAt: String

        enum CodingKeys: String, CodingKey {
            case limit, used, percent, window, scope, partial
            case unreportedRuns = "unreported_runs"
            case measuredAt = "measured_at"
        }
    }

    let name: String
    let workingDir: String
    let isPeriodic: Bool?
    let checkOK: Bool?
    let checkResults: [CheckResult]?
    let error: String?
    let runningPID: Int?
    // NOT DECODED, deliberately: `running_elapsed`, `progress_done`,
    // `progress_total`.
    //
    // The Go snapshot re-emits these every tick while ANY agent runs, and they
    // are the fastest-moving fields in the payload -- an elapsed string changes
    // every single tick by construction. No view has ever rendered them (they
    // were decoded and dropped). Because CommandemProject is Equatable, holding
    // them meant `snap.projects != model.projects` was TRUE on every tick of
    // every run, so the stream reassigned the whole array, `projects.didSet`
    // recomputed buckets, and `lastUpdated` restamped -- invalidating the window
    // graph a few times a second to display nothing.
    //
    // That is the engine behind the 2026-08-11 stall captures: an enormous
    // AttributeGraph re-dirtied broadly at tick rate (1065 samples in one
    // transaction, 253 of them in AG::Graph::propagate_dirty under
    // LazyLayoutViewCache.updateItemPhases) with almost no body evaluation --
    // the per-row Equatable guards were doing their job, so the cost that
    // remained was pure invalidation, which no row-level fix can reach.
    //
    // Unknown keys are ignored by contract, so dropping them is decode-safe. To
    // SHOW progress later, do NOT re-add them here: carry them in a side channel
    // keyed by project name and read it from a leaf view, the way StreamingTail
    // holds token-rate chat state. Guarded by CommandemModelTests.
    let lastCompletion: String?
    let git: GitStatus?
    let gh: GHStatus?
    let agent: AgentStatus?
    let claude: ClaudeStatus?
    let vscodeOpen: Bool?  // omitempty on the Go side -> nil when not open
    let tags: [String]?   // from polaris.toml tags = ["work", "backend"]
    let group: String?    // first-class group name (nil when ungrouped)
    // Attention bucket ("attention"/"active"/"quiet") computed Go-side
    // by rules.Bucket and emitted in the stream `snapshot` event. The
    // shell reads this instead of re-implementing the policy. Optional:
    // nil from an older Go binary or a non-stream decode path, in which
    // case the project falls into the quiet (idle) group by default.
    let bucket: String?
    // The one-line actionable reason for an attention project (rules.Suggest),
    // carried in the stream so a "needs attention" row can say WHAT needs doing
    // (e.g. "review the agent plan, then `commandem approve`"), not just the count.
    // Present only for attention projects; nil otherwise / from an older binary.
    let suggest: String?
    // rules.Urgency (Go-computed): higher = more urgent. Ranks the attention
    // list most-urgent-first. nil/0 for non-attention or an older Go binary.
    var urgency: Int? = nil
    // rules.SuggestAction (Go-computed, already on the wire): the structured
    // next step for an attention project. Only its `kind` is read here: the
    // notification path maps kind "approve" (an agent plan awaiting approval)
    // to the plan kind so it interrupts. Go owns the reason; Swift renders.
    var action: SuggestedActionRef? = nil
    // rules.Stalled (Go-computed): a Claude session commandem owns went quiet
    // past its window. Drives the row template's {stall} token. nil/false from
    // an older Go binary or a non-stalled project.
    var stalled: Bool? = nil
    // Cached link-check result (from links.json, merged Go-side). Present
    // only when the project declares links_check_command. Broken links also
    // drive the bucket; this carries the detail (count) for the UI.
    let links: LinksInfo?
    // Visual identity, resolved Go-side (internal/identity) so every
    // shell agrees: custom image path > emoji > monogram on the
    // deterministic accent color. All optional (older Go binary -> nil;
    // ProjectAvatar falls back to a neutral monogram). var + nil
    // defaults keep the memberwise init call sites (fixtures) valid.
    var iconEmoji: String? = nil
    var iconImage: String? = nil
    var iconColor: String? = nil
    var monogram: String? = nil
    // True when working_dir doesn't exist on disk (moved/renamed project);
    // drives the "Locate..." repoint banner. var+default so fixture/memberwise
    // call sites don't need it; nil/false = healthy.
    var dirMissing: Bool? = nil
    // Number of agent-workbench lanes (`commandem workbench new`) registered
    // under THIS base project -- Go-computed (internal/project.Project.
    // WorkbenchCount, Mission 800 2026-10-14: lanes are excluded from
    // default listings since 191+ of a real 260-project registry were
    // lanes). Backs the sidebar's "N workbenches" chip AUTHORITATIVELY --
    // prefer this over any client-side tally (CommandemWindow.
    // recomputeGroups falls back to SidebarTree.children only when every
    // project in a snapshot decodes this as nil, i.e. an older binary).
    // nil/omitempty: an older core, or a project with no workbenches.
    var workbenchCount: Int? = nil

    // The project's most recent PERFORMED action (Go-computed: freshest of last
    // commit / finished agent run, already prefix-stripped) + its time, plus an
    // optional on-device NL summary (V2b). Drive the sidebar status line + the
    // Activity sort. All optional (older Go binary -> nil; fall back to the git
    // commit subject).
    var lastAction: String? = nil
    var lastActionTime: String? = nil
    var lastActionSummary: String? = nil
    // AgentActivity: the freshest codex/Gemini session write matching this
    // project's working_dir (Go-computed, internal/snapshot's
    // mergeAgentActivity), independent of git/claude. Feeds activityDate the
    // same way lastActionTime/git.lastCommitTime/claude.lastActivity do --
    // see activityDate's doc comment. Fixes the 2026-10-13 report that a
    // project with a same-day codex session, but an old commit and no claude
    // activity, showed a stale "last action N days ago". Additive/omitempty
    // -> nil from an older core or a project with no codex/gemini session.
    var agentActivity: String? = nil
    // Filter-defined smart-group names this project matches (Go-computed
    // per tick -- rules.SmartMatch -- so every shell agrees). Additive.
    var smartGroups: [String]? = nil

    // Unread cross-project message-board notes addressed to this project
    // (Go-computed in snapshot assembly). Drives the sidebar unread badge.
    // Additive/omitempty -> nil from an older core; NOT an attention trigger.
    var boardUnread: Int? = nil
    var chatWaitingInput: Bool? = nil
    var chatWaitingAgent: String? = nil

    var hasWaitingChat: Bool { claude?.waitingInput == true || chatWaitingInput == true }

    // PendingApprovals: the number of interactive tool-approval gates ("Allow
    // bash?") this project currently has awaiting Allow/Deny (Go-computed,
    // internal/snapshot's mergeApprovalCounts; project.PendingApprovals).
    // Distinct from model.pendingApprovals (the cross-project inbox list) --
    // this is the SAME count scoped to just this project, decoded directly so
    // activitySortDate can read it without the model. Fixes the 2026-10-13
    // report that a project stuck on a pending approval did not sort to the
    // top of the Activity view (see activitySortDate's doc comment).
    // Additive/omitempty -> nil from an older core or zero pending approvals.
    var pendingApprovals: Int? = nil

    // The project manifest's `agent =` field (polaris.toml AgentCLI) -- the
    // CLI's per-project default coding agent. Decoded so the desktop's chat
    // agent RESOLUTION can honor the same precedence cmdChat documents
    // (explicit pick > project manifest > global default > claude) instead of
    // silently disagreeing with what an omitted --agent would launch (the
    // provider-audit finding-3 remainder, phase 395.1). Mirrored into
    // UserDefaults change-gated by projects.didSet; ~never changes.
    var agentCli: String? = nil
    var tokenBudget: TokenBudget? = nil

    var id: String { name }

    enum CodingKeys: String, CodingKey {
        case name, error, git, gh, agent, claude, tags, group, bucket, links, suggest, urgency, monogram, action
        case boardUnread = "board_unread"
        case chatWaitingInput = "chat_waiting_input"
        case chatWaitingAgent = "chat_waiting_agent"
        case vscodeOpen = "vscode_open"
        case workingDir = "working_dir"
        case dirMissing = "dir_missing"
        case workbenchCount = "workbench_count"
        case isPeriodic = "is_periodic"
        case checkOK = "check_ok"
        case checkResults = "check_results"
        case runningPID = "running_pid"
        case smartGroups = "smart_groups"
        case lastCompletion = "last_completion"
        case iconEmoji = "icon_emoji"
        case iconImage = "icon_image"
        case iconColor = "icon_color"
        case lastAction = "last_action"
        case lastActionTime = "last_action_time"
        case lastActionSummary = "last_action_summary"
        case agentActivity = "agent_activity"
        case pendingApprovals = "pending_approvals"
        case agentCli = "agent_cli"
        case tokenBudget = "token_budget"
    }
}

// StatusProjectsEnvelope decodes `commandem status --json`, whose projects
// live under `sources.polaris` (unlike the stream's flat `projects`). Used by
// refreshProjectsFromStatus for the immediate post-mutation pull; lossy per
// project so one drifted entry can't blank the whole refresh.
struct StatusProjectsEnvelope: Decodable {
    let projects: [CommandemProject]
    let sourceAvailability: ProjectSourceAvailability
    private enum K: String, CodingKey { case sources; case sourceAvailability = "source_availability" }
    private enum SK: String, CodingKey { case polaris }
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: K.self)
        let s = try c.nestedContainer(keyedBy: SK.self, forKey: .sources)
        sourceAvailability = ProjectSourceAvailability.decode(from: c, forKey: .sourceAvailability)
        if s.contains(.polaris) {
            var arr = try s.nestedUnkeyedContainer(forKey: .polaris)
            projects = try decodeLossyArray(CommandemProject.self, from: &arr).items
        } else {
            // The real zero-project legacy producer emits sources:{}, while
            // a present malformed polaris array must still fail decoding.
            projects = []
        }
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
    // Disclosure fields from the Go gate (additive; nil from an older core):
    // the exact always-allow pattern an Always action writes, and the gate's
    // classification (gate|ask|elevated|override). Review C1: a surface must
    // show the pattern the gate would write, never derive its own.
    var pattern: String? = nil
    var kind: String? = nil
    /// The chat tab that raised it (navigation hint only; nil from an older core).
    var preference_key: String? = nil
    var approvalSource: String? = nil
    var approvalReason: String? = nil

    enum CodingKeys: String, CodingKey {
        case id, project, tool, preview, diff, pattern, kind, preference_key
        case approvalSource = "approval_source"
        case approvalReason = "approval_reason"
    }
}

/// The `action` object of a stream project (internal/contract.SuggestionAction).
/// Unknown keys are ignored; only `kind` matters to notifications.
struct SuggestedActionRef: Codable, Hashable {
    let kind: String
}

struct CheckResult: Codable, Hashable {
    let name: String
    let ok: Bool
}

// LinksInfo mirrors the Go project.LinksInfo: the last link-check result.
struct LinksInfo: Codable, Hashable {
    let ok: Bool
    let brokenCount: Int?
    let lastChecked: String?
    let errored: Bool?   // the hook couldn't run (not a real finding)
    enum CodingKeys: String, CodingKey {
        case ok, errored
        case brokenCount = "broken_count"
        case lastChecked = "last_checked"
    }
}

struct GitStatus: Codable, Hashable {
    let branch: String?
    let dirty: Bool?
    let ahead: Int?
    let behind: Int?
    // The most recent commit's ISO-8601 author time + subject, from the Go git
    // source (memoized on the reflog). Drive the sidebar's "last action" status
    // ("committed <subject>") + the Activity sort. Optional: nil from an older
    // Go binary or a repo with no commits.
    let lastCommitTime: String?
    let lastCommitSubject: String?
    enum CodingKeys: String, CodingKey {
        case branch, dirty, ahead, behind
        case lastCommitTime = "last_commit_time"
        case lastCommitSubject = "last_commit_subject"
    }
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
    // Already emitted by Go: runtime terminal statuses use EndedAt; legacy
    // tasks use State.UpdatedAt. Missing/zero stamps are not fresh failures.
    var updatedAt: String? = nil

    enum CodingKeys: String, CodingKey {
        case task, phase
        case runID = "run_id"
        case updatedAt = "updated_at"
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
