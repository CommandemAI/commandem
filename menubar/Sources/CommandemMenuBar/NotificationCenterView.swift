import AppKit
import CryptoKit
import SwiftUI

// NotificationCenterView (roadmap Mission 138): ONE chronological, urgency-ranked
// panel folding every scattered inbox into a single inline-actionable stream --
// the Home console pattern generalized. It invents no new event stream (the
// constrained-trigger doctrine); every source is already computed by commandem:
//
//   - `commandem inbox --json`  : agent plans awaiting approve, killed/failed/
//                                 worktree-done runs, PRs awaiting review
//                                 (Go-ranked by rules.Urgency; consumed verbatim
//                                 via CommandemInbox, never recomputed Swift-side)
//   - model.pendingApprovals    : pending tool approvals from any live chat (the
//                                 stream `approvals` event -- live, and carrying
//                                 the always-allow pattern + edit diff the inbox
//                                 JSON does not, so approvals are sourced HERE and
//                                 the inbox `approval` kind is dropped to dedupe)
//   - model.attentionProjects   : failing checks / monitor-down / broken-links /
//                                 error / stalled (the stream `bucket` field),
//                                 folded ONLY for projects no inbox/approval row
//                                 already covers, so a pending-approval project
//                                 shows its precise Allow/Deny row, not a
//                                 duplicate generic "needs you" row
//   - model.fleetAttention      : remote Outpost runs that failed / await approve
//                                 (the stream `fleet_attention` key)
//   - model.updateAvailable     : a newer build is installed (AppUpdateWatch) ->
//                                 a pinned top Relaunch row (the fix for the
//                                 "stale build ran nine hours" incident)
//   - `commandem policy audit`  : recently-blocked actions -> the no-dead-ends
//                                 Allow-here / Allow-everywhere offers
//   - `commandem board --unread`: workspace-scoped cross-project messages; the
//                                 same durable read state Home displays/clears
//
// Hosted as the Notifications tab of NeedsYouView (owner decision
// 2026-10-28, Option C; CommandemWindow.needsYouSuperPane), itself a
// SUPER-PANE over the panes, the same host as Home/Settings -- NOT a
// modal sheet. Rows are composed EQUATABLE
// child structs (the inbox is the deliberate DOCUMENT exception in CLAUDE.md:
// per-row identity + inline actions ARE the affordance, so it is NOT converted to
// a TextKit document like the sidebar). The subprocess-backed inbox, board, and
// policy-audit sources poll together on open + a modest interval + a manual
// refresh, NEVER per stream tick. The model-sourced folds re-render reactively.

enum NotifKind: String, CaseIterable {
    case update, approval, plan, fleet, attention, killed, review, run, message, blocked, system
    // directiveSync mirrors internal/notifications.KindDirectiveSync ("directive_sync"):
    // the standing directives source changed and N registered projects are out
    // of date (docs/design-notification-center.md, deferred Swift item 5).
    case directiveSync = "directive_sync"
    // reminder mirrors the Go inbox's "reminder" kind (D6, Mission m-ad137ec2
    // task t-54617d52): a DUE project-agent-owned reminder
    // (internal/agentreminders), surfaced into the unified inbox by
    // inboxOwnedReminders. Before this case existed, `NotifKind(rawValue:
    // "reminder")` found no match and fell back to `.run` at the merge site
    // below, so a reminder rendered as a completed run instead of itself.
    case reminder
    // conflict mirrors the Go inbox's "conflict" kind (cmd/commandem/inbox.go's
    // inboxRoadmapConflicts): one batched card for every pending roadmap<->
    // GitHub sync TRUE conflict. Named as a pre-existing gap alongside
    // reminder's own fix (8f5a5c04): `NotifKind(rawValue: "conflict")` found
    // no match and fell back to `.run`, so a sync conflict rendered with a
    // completed-run's label/icon/tint/action instead of its own.
    case conflict
    // deployFailed mirrors internal/notifications.KindDeployFailed: a NEW failed
    // `commandem deploy` receipt (deploy_command exited nonzero, forced or not).
    // Raised from the stream's `deploy_failed` event, not the inbox, so it has
    // no feed row; it exists as its own kind so it can be told apart from a
    // generic attention entry and allowed to interrupt.
    case deployFailed = "deploy_failed"
    // ownerStep mirrors the Go inbox's "owner_step" kind: a Mission task in
    // state ask that only the owner can do (an account setup, a purchase, a
    // manual upload). One quiet notification per step (Go's stable Episode).
    case ownerStep = "owner_step"
}

struct NotificationDenialRow: Identifiable, Equatable {
    let id: String
    let project: String
    let tool: String
    let command: String
    let ts: String
    /// Why the gate refused (`policy audit --json` "cause", e.g. gate_control).
    /// Additive; "" when the audit row carries none.
    var cause: String = ""
    /// A gate_control refusal protects Commandem's own control files; a saved
    /// allow rule can never cover it, so no allow is offered for it.
    var isGateControl: Bool { cause == "gate_control" }
    /// The always-allow pattern (same derivation the gate card uses).
    var pattern: String {
        let f = command.split(separator: " ").map(String.init)
        guard let first = f.first else { return tool }
        if (first == "git" || first == "gh"), f.count > 1 { return first + " " + f[1] }
        return first
    }
}

// NotifItem is one thing that wants you, normalized across the folded sources.
// A pure value type so the merge is unit-testable and the display row is
// Equatable without carrying any closures.
struct NotifItem: Identifiable, Equatable {
    let id: String
    let kind: NotifKind
    let urgency: Int
    let project: String
    let title: String
    let detail: String
    let age: String
    let ref: String        // approval id / run id / PR number / node:run / pattern
    let url: String?       // review items: the PR URL
    let node: String?      // remote Outpost origin, if any
    let pattern: String?   // approval always-allow pattern, or denial command pattern
    var approvalKind: String = ""
    /// For a blocked denial: the gate's cause (see NotificationDenialRow.cause).
    var denialCause: String = ""
    /// The Go inbox item's own suggested `commandem <action>` command (e.g.
    /// "roadmap --conflicts"), carried verbatim for a kind -- today only
    /// .conflict -- whose primary action has no single owning project to
    /// deep-link into (a fleet-wide batched card). "" for every other source,
    /// which keep their own hand-written dispatch.
    var action: String = ""
    /// Stable source revision not necessarily rendered (for example, the
    /// installed build date or actionable attention condition). Clear All keys the
    /// observation, not merely the row's visible copy. Inbox-sourced items carry
    /// the Go-computed `episode` string here directly (notifications.EpisodeKey) --
    /// a server-side, content-addressed dedup key is strictly better than any
    /// hash Swift could derive from presentation fields alone.
    var revision: String = ""
    /// Whether this item defaults to a real NOTIFICATION (true) or is
    /// ACTIVITY ONLY (false) -- the 2026-10-13 notification-center redesign's
    /// core decision (docs/design-notification-center.md). Defaults true:
    /// every source EXCEPT the Go-classified inbox items (plan/killed/review/
    /// run/blocked-conflict) and status-kind board messages is unconditionally
    /// actionable (an approval, a live attention condition, a fleet run
    /// awaiting you, an update). Consumed by `NotificationCenterStore.items`
    /// and `nativeAnnouncementCandidates` so a non-actionable item never
    /// counts toward the badge/pane and never fires a native banner.
    var notify: Bool = true
    /// Private recovery is transient activity. Even its hashed identity must
    /// never enter seen preferences, interaction history or OS delivery.
    var ephemeralRecovery: Bool = false
    enum InboxBlock: Equatable { case recovery, run }
    var inboxBlock: InboxBlock? = nil
}

// App-lifetime source of truth for the unified feed. Keeping these slower,
// subprocess-backed sources outside the pane means the title-bar, menu-bar and
// Dock badges are correct before Notifications has ever been opened. It also
// means dismissing/clearing a row changes the pane and every badge together.
@Observable
@MainActor
final class NotificationCenterStore {
    static let seenDefaultsKey = "commandem.notificationSeenObservations"
    static let seenLimit = 500
    /// Dismissed denials persist as hashes of their ids (the id embeds the
    /// command text, which must not become a plaintext history in preferences).
    static let dismissedDenialsDefaultsKey = "commandem.notificationDismissedDenials"
    // `policy audit` takes its count positionally. Keep this visible to the
    // contract test so a removed `-n` flag cannot silently make every refresh
    // partial and prevent seen-observation reconciliation again.
    static let denialArguments = ["policy", "audit", "20", "--json"]

    var inboxItems: [CommandemInbox.Item] = []
    var denials: [NotificationDenialRow] = []
    var boardMessages: [CommandemBoard.Message] = []
    var dismissedDenials: Set<String> = []
    /// Hashed ids of dismissed denials, loaded from and written to preferences.
    @ObservationIgnored private var dismissedDenialHashes: [String]
    /// The last failed `policy add`, kept until the next success or dismissal
    /// so a failure is not only a transient flash.
    var policyWriteError: String?
    /// How many registered projects' CLAUDE.md/AGENTS.md/GEMINI.md are out of
    /// date against the standing directives source, per DirectiveSyncCheck's
    /// own rate-limited poll (never the main 25s/120s cadence -- see
    /// `directiveSyncCheckInterval`). 0 means either "in sync" or "not
    /// checked yet"; both correctly produce no directive_sync NotifItem.
    private(set) var directiveSyncOutOfDateCount = 0
    /// Go's `directive_drift` report (stale, deferred, missing per project),
    /// polled on the same slow cadence as the count above. nil until read.
    private(set) var directiveDrift: DirectiveDriftCheck.Report?
    @ObservationIgnored private var lastDirectiveSyncCheck = Date.distantPast
#if DEBUG
    // Research traverses refresh without consulting owner preferences.
    // nil preserves ordinary app behavior; each fixture owns its store.
    @ObservationIgnored var directiveSyncModeForTesting: String?
    func setDirectiveDriftForTesting(_ report: DirectiveDriftCheck.Report?) { directiveDrift = report }
#endif
    /// Independent cadence (mirrors the Go side's own decoupled goroutine,
    /// `cmd/commandem/directivesync.go`): a fleet-wide `commandem brief`
    /// dry-run composes every registered project's directive block, so it
    /// must never ride the 25s foreground poll.
    static let directiveSyncCheckInterval: TimeInterval = 600
    /// App-lifetime acknowledgement bus for board rows cached by other views.
    /// The durable source remains board_read.json; this set supplies the
    /// immediate same-process transition so Home and Notifications cannot
    /// disagree during the next polling interval.
    private(set) var readBoardMessageIDs: Set<String> = []
    var loading = true

    private(set) var seenObservationKeys: Set<String>

    @ObservationIgnored private var lastFetch = Date.distantPast
    @ObservationIgnored private var pollTask: Task<Void, Never>?
    @ObservationIgnored private let defaults: any NotificationPreferenceStore
    @ObservationIgnored private var seenOrder: [String]
    // Audit F7: count/items used to merge and SHA-256 every observation on
    // every body read. Track the inputs once per generation; cache hits only
    // read this observable generation so SwiftUI still subscribes to changes.
    private var visibilityGeneration = 0
    @ObservationIgnored private var cachedVisibleItems: [NotifItem]?
    @ObservationIgnored private var cachedPreferenceSignature = ""
    @ObservationIgnored private weak var cachedModel: CommandemModel?
    @ObservationIgnored private(set) var visibilityHashCount = 0
    // Native delivery is edge-triggered. The first complete refresh establishes
    // a baseline so launching Commandem cannot replay the whole unread inbox;
    // later complete refreshes announce only genuinely new observations.
    @ObservationIgnored private var nativeBaselineEstablished = false
    @ObservationIgnored private var nativeKnownObservationKeys: Set<String> = []
    /// Bridges this nested store back to CommandemModel's explicit badge
    /// projection. MenuBarExtra and Dock live in separate SwiftUI graphs; an
    /// implicit nested-observation dependency was not a reliable invalidation
    /// boundary for those graphs.
    @ObservationIgnored var onPresentationChange: (() -> Void)?

    nonisolated static let pollInterval: TimeInterval = 25
    nonisolated static let backgroundPollInterval: TimeInterval = 120
    /// The app-lifetime poll only badges a count; the PR fan-out runs when the
    /// pane refreshes on demand (2026-09-22 audit F1).
    nonisolated static let backgroundIncludesPRs = false
    /// The open pane refreshes PRs on mount and at most once every five
    /// minutes. Most ticks reuse review rows because PR fan-out took 11–12 s
    /// in busy.tsv, compared with less than a second using `--no-prs`.
    private nonisolated static let panePRRefreshInterval: TimeInterval = 5 * 60
    nonisolated static func paneTickIncludesPRs(secondsSincePRRefresh: TimeInterval) -> Bool {
        secondsSincePRRefresh >= panePRRefreshInterval
    }
    nonisolated static func mergedInboxItems(fresh: [CommandemInbox.Item], previous: [CommandemInbox.Item],
                                             includePRs: Bool) -> [CommandemInbox.Item] {
        includePRs ? fresh : fresh + previous.filter { $0.kind == "review" }
    }
    private static let coalesceWindow: TimeInterval = 2

    init(defaults: any NotificationPreferenceStore = UserDefaults.standard) {
        self.defaults = defaults
        let decoded = Self.decodeSeen(defaults.string(forKey: Self.seenDefaultsKey) ?? "")
        self.seenOrder = decoded
        self.seenObservationKeys = Set(decoded)
        self.dismissedDenialHashes = Self.decodeSeen(
            defaults.string(forKey: Self.dismissedDenialsDefaultsKey) ?? "")
    }

    nonisolated static func denialKey(_ id: String) -> String {
        SHA256.hash(data: Data(id.utf8)).map { String(format: "%02x", $0) }.joined()
    }

    /// Dismissed ids for this session plus any persisted dismissal that matches
    /// a currently fetched denial.
    var effectiveDismissedDenials: Set<String> {
        let persisted = Set(dismissedDenialHashes)
        guard !persisted.isEmpty else { return dismissedDenials }
        return dismissedDenials.union(
            denials.map(\.id).filter { persisted.contains(Self.denialKey($0)) })
    }

    private static func mergeTransientInbox(_ ordinary: [CommandemInbox.Item], _ overlay: [CommandemInbox.Item]) -> [CommandemInbox.Item] {
        var rows: [String: CommandemInbox.Item] = [:]
        for row in ordinary + overlay where row.kind != "approval" { rows[row.id] = row }
        return Array(rows.values)
    }

    func rawItems(model: CommandemModel) -> [NotifItem] {
        var out = NotificationCenterView.merge(
            inbox: model.privacyRecoveryInbox.hasSnapshot
                ? model.effectiveReviewProjection.items.filter { $0.kind != "approval" }
                : Self.mergeTransientInbox(inboxItems, model.effectiveReviewProjection.items),
            approvals: model.pendingApprovals,
            attention: model.attentionProjects,
            fleet: model.fleetAttention,
            board: boardMessages,
            denials: denials,
            dismissedDenials: effectiveDismissedDenials,
            updateAvailable: model.updateAvailable,
            updateRevision: model.updateObservationRevision)
        // directive_sync is appended here rather than threaded through merge()'s
        // signature: it is discovered by THIS store's own independent, rate-
        // limited poll (DirectiveSyncCheck), not one of the fetch/model sources
        // merge() folds, and keeping merge() unaware of it keeps that function's
        // existing pure-merge tests untouched.
        // The drift row covers the same condition plus deferrals, so when it
        // is present it replaces the count-only row rather than duplicating it.
        if let drift = NotificationCenterView.directiveDriftItem(report: directiveDrift) {
            out.append(drift)
        } else if let item = NotificationCenterView.directiveSyncItem(outOfDateCount: directiveSyncOutOfDateCount) {
            out.append(item)
        }
        return NotificationCenterView.sortByUrgency(out)
    }

    func items(model: CommandemModel) -> [NotifItem] {
        let generation = visibilityGeneration
        let preferenceSignature = NotificationPreferences.signature(defaults)
        if cachedModel === model, cachedPreferenceSignature == preferenceSignature,
           let cachedVisibleItems {
            return NotificationPreferences.feedEnabled(defaults) ? cachedVisibleItems : []
        }
        cachedModel = model
        let visible = withObservationTracking { [self] in
            let raw = rawItems(model: model)
            let seen = seenObservationKeys
            let included = raw.filter {
                visibilityHashCount += 1
                return $0.notify
                    && !seen.contains(Self.observationKey($0))
                    && NotificationPreferences.includes($0.kind, defaults: defaults)
            }
            return NotificationPreferences.sort(included, defaults: defaults)
        } onChange: { [weak self] in
            // All source mutations are main-actor isolated. Invalidate
            // synchronously so a count read immediately after a mutation is
            // fresh, including the model's didSet badge projection.
            MainActor.assumeIsolated {
                guard let self, self.visibilityGeneration == generation else { return }
                self.cachedVisibleItems = nil
                self.visibilityGeneration += 1
            }
        }
        cachedPreferenceSignature = preferenceSignature
        cachedVisibleItems = visible
        return NotificationPreferences.feedEnabled(defaults) ? visible : []
    }

    /// Items eligible for presentation regardless of the feed master. Clear All
    /// uses this so a disabled feed can never strand a non-zero badge.
    func clearableItems(model: CommandemModel) -> [NotifItem] {
        _ = items(model: model) // refresh the shared policy-aware cache
        return cachedVisibleItems ?? []
    }

    func hasClearableItems(model: CommandemModel) -> Bool {
        clearableItems(model: model).contains { $0.kind != .approval }
    }

    func count(model: CommandemModel) -> Int {
        guard NotificationPreferences.badgesEnabled(defaults) else { return 0 }
        return clearableItems(model: model).count
    }

    func preferencesDidChange() {
        cachedVisibleItems = nil
        cachedPreferenceSignature = ""
        visibilityGeneration += 1
        onPresentationChange?()
    }

    /// Start once for the process, independent of whether a window or the
    /// Notifications pane is visible. The task intentionally shares the app-
    /// lifetime model/store lifetime and is cancelled when the process exits.
    func start(model: CommandemModel) {
        guard pollTask == nil else { return }
        pollTask = Task { @MainActor [weak self, weak model] in
            guard let self, let model else { return }
            await refresh(model: model, force: true, includePRs: Self.backgroundIncludesPRs)
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: UInt64(Self.backgroundPollInterval * 1_000_000_000))
                guard !Task.isCancelled else { break }
                await refresh(model: model, force: true, includePRs: Self.backgroundIncludesPRs)
            }
        }
    }

    func refresh(model: CommandemModel, force: Bool, includePRs: Bool = true) async {
        if !force, Date().timeIntervalSince(lastFetch) < Self.coalesceWindow { return }
        lastFetch = Date()
        loading = true
        async let inbox = model.refreshEffectiveInbox(includePRs: includePRs)
        async let board = CommandemBoard.unread(commandemPath: model.commandemPath)
        async let blocked = Self.fetchDenials(commandemPath: model.commandemPath)
        let (inboxResult, boardResult, blockedResult) = await (inbox, board, blocked)
        if case .report(let report) = inboxResult {
            // Approvals are sourced from the live model because those rows carry
            // the diff and always-allow pattern; drop the inbox copy to dedupe.
            inboxItems = Self.mergedInboxItems(fresh: report.items.filter { $0.kind != "approval" },
                                               previous: inboxItems, includePRs: includePRs)
        }
        if let unread = boardResult { boardMessages = unread }
        if let blocked = blockedResult { denials = blocked }
        await refreshDirectiveSyncIfDue(model: model)
        // Only a complete refresh proves that an observation disappeared.
        // Partial/offline reads retain seen keys so failures cannot make old
        // rows look new. Once absent, the same future occurrence may notify.
        if inboxResult.isComplete, boardResult != nil, blockedResult != nil {
            let active = rawItems(model: model)
            reconcileActive(active)
            deliverNewNativeItems(active)
        }
        loading = false
        onPresentationChange?()
    }

    /// The `directive_sync` preference's "ask"/"auto" check (docs/design-
    /// notification-center.md, deferred Swift item 5), on its OWN
    /// `directiveSyncCheckInterval` cadence regardless of how often `refresh`
    /// itself is called -- a fleet-wide `commandem brief` dry-run composes
    /// every registered project and must not ride the 25s poll. "off" skips
    /// the subprocess entirely. A nil result (subprocess failure or an
    /// unparseable summary line) leaves the last known count untouched rather
    /// than flashing a false "0 out of date".
    private func refreshDirectiveSyncIfDue(model: CommandemModel) async {
        guard Date().timeIntervalSince(lastDirectiveSyncCheck) >= Self.directiveSyncCheckInterval
        else { return }
        lastDirectiveSyncCheck = Date()
#if DEBUG
        let directiveMode = directiveSyncModeForTesting ?? PrefsSync.directiveSyncMode
#else
        let directiveMode = PrefsSync.directiveSyncMode
#endif
        guard directiveMode != "off" else { return }
        if let count = await DirectiveSyncCheck.check(commandemPath: model.commandemPath) {
            directiveSyncOutOfDateCount = count
        }
        if let report = await DirectiveDriftCheck.fetch(commandemPath: model.commandemPath) {
            directiveDrift = report
        }
    }

    /// Runs "Sync when clean": `brief --apply` per behind project, off the
    /// main actor, then re-reads the drift report so the row shows what is
    /// still behind (a project with dirty guidance stays, with its cause).
    func syncDriftWhenClean(model: CommandemModel) {
        let projects = directiveDrift?.syncCandidates ?? []
        guard !projects.isEmpty else { return }
        let path = model.commandemPath
        Task { @MainActor [weak self, weak model] in
            let outcome = await DirectiveDriftCheck.sync(commandemPath: path, projects: projects)
            model?.flash(DirectiveDriftCheck.toast(outcome))
            if let report = await DirectiveDriftCheck.fetch(commandemPath: path) {
                self?.directiveDrift = report
            }
            self?.directiveSyncOutOfDateCount = 0
            self?.onPresentationChange?()
        }
    }

    /// Optimistically clears the directive-sync count after "Sync now" is
    /// tapped (the same optimistic-removal pattern `approvePlan` uses for a
    /// plan row): the item disappears immediately rather than waiting up to
    /// `directiveSyncCheckInterval` for the next poll to confirm it.
    func clearDirectiveSyncCount() {
        guard directiveSyncOutOfDateCount != 0 else { return }
        directiveSyncOutOfDateCount = 0
        onPresentationChange?()
    }

    /// Mark exactly the currently rendered observation instances seen. Source
    /// objects remain untouched and continue to exist at their owning surface.
    @discardableResult
    func markSeen(_ items: [NotifItem]) -> Set<String> {
        let keys = Set(items.filter { !$0.ephemeralRecovery }.map(Self.observationKey))
        let inserted = keys.subtracting(seenObservationKeys)
        guard !inserted.isEmpty else { return [] }
        seenOrder.removeAll { inserted.contains($0) }
        seenOrder.append(contentsOf: inserted.sorted())
        if seenOrder.count > Self.seenLimit {
            seenOrder.removeFirst(seenOrder.count - Self.seenLimit)
        }
        commitSeenOrder()
        return inserted
    }

    /// Undo removes only keys inserted by that Clear All operation, preserving
    /// observations that were already cleared earlier.
    func restore(_ keys: Set<String>) {
        guard !keys.isEmpty else { return }
        seenOrder.removeAll { keys.contains($0) }
        commitSeenOrder()
    }

    /// Forget observations proven absent so an identical later recurrence can
    /// surface. This is intentionally called only after a complete refresh.
    func reconcileActive(_ items: [NotifItem]) {
        let active = Set(items.filter { !$0.ephemeralRecovery }.map(Self.observationKey))
        let next = seenOrder.filter(active.contains)
        guard next != seenOrder else { return }
        seenOrder = next
        commitSeenOrder()
    }

    func forgetAllSeen() {
        guard !seenOrder.isEmpty else { return }
        seenOrder = []
        commitSeenOrder()
    }

    private func commitSeenOrder() {
        seenObservationKeys = Set(seenOrder)
        defaults.set(Self.encodeSeen(seenOrder), forKey: Self.seenDefaultsKey)
        onPresentationChange?()
    }

    nonisolated static func observationKey(_ item: NotifItem) -> String {
        // Hash persisted identity so notification copy/commands never become a
        // second plaintext history inside UserDefaults.
        //
        // Rendered copy is deliberately excluded. Inbox titles may be
        // re-truncated and details may be reformatted by a newer CLI or source
        // refresh while the run/message/approval is still the SAME work. That
        // presentation churn must not resurrect a notification the user just
        // cleared. Sources whose stable id can represent a genuinely new
        // condition provide an explicit semantic revision instead.
        let fields = [item.kind.rawValue, item.id, item.project, item.ref,
                      item.revision]
        // JSON length-frames arbitrary values, avoiding delimiter collisions
        // while remaining deterministic for an array of strings.
        let identity = (try? JSONEncoder().encode(fields)) ?? Data()
        return SHA256.hash(data: identity)
            .map { String(format: "%02x", $0) }.joined()
    }

    static func visibleItems(_ items: [NotifItem], seen: Set<String>) -> [NotifItem] {
        items.filter { $0.ephemeralRecovery || !seen.contains(observationKey($0)) }
    }

    /// Approvals and project-attention episodes already have immediate stream
    /// producers, while completed runs have ProgressWatch. Everything else is
    /// discovered by this store, so it is delivered here exactly once per
    /// active observation instead of inventing another poller or ledger.
    static let independentlyDeliveredKinds: Set<NotifKind> = [
        .approval, .attention, .run, .system,
    ]

    static func nativeAnnouncementCandidates(_ items: [NotifItem],
                                             known: Set<String>) -> [NotifItem] {
        items.filter {
            !$0.ephemeralRecovery && $0.notify
                && !independentlyDeliveredKinds.contains($0.kind)
                && !known.contains(observationKey($0))
        }
    }

    private func deliverNewNativeItems(_ active: [NotifItem]) {
        let keys = Set(active.filter { !$0.ephemeralRecovery }.map(Self.observationKey))
        guard nativeBaselineEstablished else {
            nativeBaselineEstablished = true
            nativeKnownObservationKeys = keys
            return
        }
        let candidates = Self.nativeAnnouncementCandidates(
            active, known: nativeKnownObservationKeys)
        nativeKnownObservationKeys = keys
        for item in candidates {
            let scope = item.project.isEmpty ? "" : " · \(item.project)"
            let body = item.detail.isEmpty ? item.title : "\(item.title)\n\(item.detail)"
            let target = NotificationDestination.destination(for: item)
            NotificationManager.shared.post(
                kind: item.kind,
                title: item.kind.settingsTitle + scope,
                body: body,
                identifier: "commandem-feed:\(Self.observationKey(item))",
                destination: target?.destination, reference: target?.reference,
                project: item.project)
        }
    }

    static func decodeSeen(_ raw: String) -> [String] {
        guard let data = raw.data(using: .utf8),
              let values = try? JSONDecoder().decode([String].self, from: data)
        else { return [] }
        var found = Set<String>()
        let unique = values.reversed().filter { found.insert($0).inserted }.reversed()
        return Array(unique.suffix(seenLimit))
    }

    static func encodeSeen(_ values: [String]) -> String {
        guard let data = try? JSONEncoder().encode(values),
              let string = String(data: data, encoding: .utf8) else { return "[]" }
        return string
    }

    func applyReadIDs(_ ids: Set<String>) {
        readBoardMessageIDs = ids
        boardMessages = CommandemBoard.applyingReadIDs(ids, to: boardMessages)
        onPresentationChange?()
    }

    var hasUnreadBoardMessages: Bool {
        boardMessages.contains { !$0.read }
    }

    /// A precise inbox row can suppress the generic attention row for the same
    /// project. Clear All still represents that project observation on Home.
    static func attentionClearTargets(items: [NotifItem],
                                      attention: [CommandemProject]) -> [CommandemProject] {
        let visibleProjects = Set(items.map(\.project).filter { !$0.isEmpty })
        return attention.filter { visibleProjects.contains($0.name) }
    }

    func markBoardProjectRead(_ project: String) {
        boardMessages = boardMessages.map { message in
            var next = message
            if CommandemBoard.targetProject(for: next) == project { next.read = true }
            return next
        }
        onPresentationChange?()
    }

    func dismissDenial(_ id: String) {
        guard dismissedDenials.insert(id).inserted else { return }
        let key = Self.denialKey(id)
        if !dismissedDenialHashes.contains(key) {
            dismissedDenialHashes.append(key)
            if dismissedDenialHashes.count > Self.seenLimit {
                dismissedDenialHashes.removeFirst(dismissedDenialHashes.count - Self.seenLimit)
            }
            defaults.set(Self.encodeSeen(dismissedDenialHashes),
                         forKey: Self.dismissedDenialsDefaultsKey)
        }
        onPresentationChange?()
    }

    /// Outcome of an Allow click: the rows it resolved, or the CLI's own error.
    enum PolicyAllowOutcome: Equatable {
        case allowed(resolved: [String])
        case failed(String)
    }

    /// Write an allow rule through `run` (the `commandem` argument runner) and,
    /// only on success, dismiss every blocked row the rule now covers: rows
    /// come from audit history, so without this the row outlives its fix.
    /// "Here" resolves same-pattern rows of that project; "everywhere"
    /// resolves same-pattern rows of every project. A failure keeps all rows
    /// and returns the CLI's first stderr line (`commandem: ...`) verbatim.
    func allowDenial(pattern: String, project: String?,
                     run: ([String]) async -> CommandemExec.Result) async -> PolicyAllowOutcome {
        var args = ["policy", "add", "allow", pattern]
        if let project { args.append(project) }
        let r = await run(args)
        guard r.ok else {
            let text = [r.stderr, r.output].lazy
                .compactMap { $0.split(separator: "\n").first.map(String.init) }
                .first ?? "exit \(r.exitCode)"
            policyWriteError = "Policy write failed: " + String(text.prefix(140))
            return .failed(text)
        }
        policyWriteError = nil
        let ids = denials.filter {
            !$0.isGateControl
                && $0.pattern == pattern && (project == nil || $0.project == project)
        }.map(\.id)
        for id in ids { dismissDenial(id) }
        return .allowed(resolved: ids)
    }

    private static func fetchDenials(commandemPath: String?) async -> [NotificationDenialRow]? {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                            denialArguments)
        guard r.ok, let data = r.output.data(using: .utf8),
              let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let rows = obj["audit"] as? [[String: Any]] else { return nil }
        return rows.compactMap { e in
            guard (e["decision"] as? String) == "deny" else { return nil }
            return NotificationDenialRow(
                id: (e["ts"] as? String ?? "") + (e["preview"] as? String ?? ""),
                project: e["project"] as? String ?? "",
                tool: e["tool"] as? String ?? "",
                command: e["preview"] as? String ?? "",
                ts: e["ts"] as? String ?? "",
                cause: e["cause"] as? String ?? "")
        }
    }
}

// Apple-style unread badge used by every in-app Notifications bell. The Dock
// uses NSDockTile.badgeLabel, which supplies the same native red count circle.
struct NotificationBadgeIcon: View {
    let count: Int
    let active: Bool
    var countIsLowerBound: Bool = false

    static func label(for count: Int) -> String {
        count > 99 ? "99+" : "\(max(0, count))"
    }

    var body: some View {
        ZStack {
            Image(systemName: active ? "bell.fill" : "bell")
            if count > 0 || countIsLowerBound {
                Text(Self.label(for: count) + (countIsLowerBound && count <= 99 ? "+" : ""))
                    .font(.system(size: 9, weight: .bold, design: .rounded))
                    .foregroundStyle(.white)
                    .padding(.horizontal, 4)
                    .frame(minWidth: 16, minHeight: 16)
                    .background(Capsule().fill(Color.red))
                    .offset(x: 8, y: -7)
                    .accessibilityHidden(true)
            }
        }
        .frame(width: 28, height: 24)
        .accessibilityLabel(countIsLowerBound
            ? "Inbox review coverage incomplete; at least \(count) known items"
            : (count > 0 ? "Notifications, \(count) new" : "Notifications, no new items"))
    }
}

struct NotificationCenterView: View {
    let model: CommandemModel
    let onOpenProject: (String) -> Void
    let onOpenReview: (String, Int) -> Void
    // Fixture seam for the snapshot harness (renders without a live fetch).
    var preview: [NotifItem]? = nil

    // Pane-local interaction state; feed/dismissal state lives in the shared
    // store so every badge and every window sees the same result.
    @State private var highlight = 0
    @State private var clearingBoardMessages = false

    typealias DenialRow = NotificationDenialRow
    private var store: NotificationCenterStore { model.notificationCenter }

    // The single merged, ranked stream. Computed (not stored) so a change to any
    // reactive model fold re-renders the list without a subprocess fetch.
    private var items: [NotifItem] {
        if let preview { return preview }
        return store.items(model: model)
    }

    private var hasUnreadBoardMessages: Bool {
        if let preview { return preview.contains { $0.kind == .message } }
        return store.hasUnreadBoardMessages
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            toolbar
            Divider()
            if let err = store.policyWriteError {
                HStack(spacing: 8) {
                    Text(err).font(.caption).foregroundStyle(StatusPalette.bad)
                        .lineLimit(2)
                    Spacer()
                    Button("Dismiss") { store.policyWriteError = nil }
                        .controlSize(.small)
                }
                .padding(.horizontal, 12).padding(.vertical, 6)
            }
            content
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .contextMenu {
            Button("Clear Board Notifications") {
                Task { await clearBoardMessages() }
            }
            .disabled(clearingBoardMessages || !hasUnreadBoardMessages)
            Button("Clear Notifications") { clearAllNotifications() }
                .disabled(clearableItems.isEmpty)
            Divider()
            Button("Notification Settings…") {
                model.openSettings(.notifications)
            }
        }
        .task {
            guard preview == nil else { return }
            var lastPRAttempt = ProcessInfo.processInfo.systemUptime
            await store.refresh(model: model, force: true, includePRs: true)
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: UInt64(NotificationCenterStore.pollInterval * 1_000_000_000))
                guard !Task.isCancelled else { break }
                let now = ProcessInfo.processInfo.systemUptime
                let includesPRs = NotificationCenterStore.paneTickIncludesPRs(
                    secondsSincePRRefresh: now - lastPRAttempt)
                if includesPRs { lastPRAttempt = now }
                await store.refresh(model: model, force: true, includePRs: includesPRs)
            }
        }
    }

    private var toolbar: some View {
        HStack(spacing: 8) {
            Text("New activity, highest priority first.")
                .font(.caption).foregroundStyle(.secondary)
            Spacer()
            Text("\(items.count)")
                .font(.system(.caption2, design: .rounded).weight(.semibold))
                .foregroundStyle(.secondary)
                .padding(.horizontal, 7).padding(.vertical, 3)
                .background(Capsule().fill(Color.secondary.opacity(0.12)))
                .accessibilityLabel("\(items.count) new notifications")
            Button("Clear Board") { Task { await clearBoardMessages() } }
                .disabled(clearingBoardMessages || !hasUnreadBoardMessages)
                .help("Mark every unread workspace board message read")
            Button("Clear Notifications") { clearAllNotifications() }
                .disabled(clearableItems.isEmpty)
                .help("Clear notifications, acknowledge project attention, and mark messages read")
            Button {
                Task { await refresh(force: true) }
            } label: {
                Image(systemName: "arrow.clockwise")
            }
            .keyboardShortcut("r", modifiers: .command)
            .help("Refresh")
            Button {
                model.openSettings(.notifications)
            } label: {
                Image(systemName: "gearshape")
            }
            .help("Notification settings")
        }
        .padding(.horizontal, Space.md).padding(.vertical, Space.sm)
    }

    @ViewBuilder private var content: some View {
        if preview == nil && !NotificationPreferences.feedEnabled() {
            VStack(spacing: Space.sm) {
                Image(systemName: "bell.slash")
                    .font(.largeTitle)
                    .foregroundStyle(.secondary)
                Text("Notification feed is off")
                    .foregroundStyle(.secondary)
                Button("Open Notification Settings") {
                    model.openSettings(.notifications)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .padding(40)
        } else if store.loading && items.isEmpty {
            ProgressView("Gathering what needs you...")
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if items.isEmpty {
            clearState
        } else {
            list
        }
    }

    private var clearState: some View {
        VStack(spacing: Space.sm) {
            Image(systemName: "checkmark.circle")
                .font(.largeTitle)
                .foregroundStyle(StatusPalette.good)
            Text("No new notifications")
                .foregroundStyle(.secondary)
            Text("Cleared work remains available in Approvals, Run signals, All signals, and its owning workspace.")
                .font(.caption)
                .foregroundStyle(.tertiary)
                .multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .padding(40)
    }

    private var list: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(spacing: Space.sm) {
                    ForEach(Array(items.enumerated()), id: \.element.id) { idx, it in
                        VStack(spacing: 6) {
                            NotifRow(item: it, focused: idx == highlight)
                                .contentShape(Rectangle())
                                .onTapGesture { highlight = idx }
                            // Actions on the FOCUSED row only -- discoverable +
                            // keyboard-parity, and no eager per-row Menu content
                            // (the render doctrine: a Menu builds eagerly).
                            if idx == highlight {
                                actionBar(it)
                            }
                        }
                        .id(idx)
                        .task(id: NotificationCenterStore.observationKey(it)) {
                            try? await Task.sleep(nanoseconds: 400_000_000)
                            guard !Task.isCancelled else { return }
                            NotificationEvidence.record(item: it, stage: "presented")
                        }
                    }
                }
                .padding()
            }
            .background(keyHandler(proxy))
            .onChange(of: highlight) { _, h in
                withAnimation(Motion.animation(.easeOut(duration: 0.12))) {
                    proxy.scrollTo(h, anchor: .center)
                }
            }
        }
        // A stream-driven change to the live approval set is the one delta worth
        // a (coalesced) inbox refetch -- an answered approval can flip a run's
        // phase. Attention/fleet fold in reactively with no fetch.
        .onChange(of: model.pendingApprovals.count) { _, _ in
            Task { await refresh(force: false) }
        }
    }

    // actionBar shows the focused item's inline actions (plain buttons; the one
    // Menu -- Always allow -- rides only the focused approval row).
    @ViewBuilder private func actionBar(_ it: NotifItem) -> some View {
        HStack {
            Spacer()
            if it.inboxBlock == .recovery {
                Button("Review") { model.openPrivacyRecovery(it.ref) }.buttonStyle(.borderedProminent)
            } else if it.inboxBlock == .run {
                if !it.project.isEmpty { Button("Open project") { openNotificationProject(it) } }
            } else {
                switch it.kind {
                case .update:
                    Button("Relaunch") { relaunch(it) }
                        .buttonStyle(.borderedProminent)
                case .approval:
                    if let pat = it.pattern, !pat.isEmpty {
                        Menu("Always allow") {
                            Button("This session") { always(it, "session", pat) }
                            Button("This project") { always(it, "project", pat) }
                            Button("All projects") { always(it, "global", pat) }
                        }
                        .menuStyle(.borderlessButton)
                        .fixedSize()
                    }
                    Button("Deny", role: .destructive) { deny(it) }.tint(StatusPalette.bad)
                    Button(it.approvalKind == "cap" ? "Touch ID…" : "Allow") { allow(it) }
                        .buttonStyle(.borderedProminent)
                case .plan:
                    Button("Approve run") { approvePlan(it) }.buttonStyle(.borderedProminent)
                        .disabled(model.isApprovingAgentRun(runID: it.ref, project: it.project))
                    if let result = model.agentPlanApprovalResult(runID: it.ref, project: it.project) {
                        Text(result.accepted ? "Approval accepted" : "Approval refused: " + String(CommandemModel.approveFailureReason(result.output).prefix(500)))
                            .font(.caption).foregroundStyle(result.accepted ? StatusPalette.good : StatusPalette.bad)
                            .lineLimit(3).textSelection(.enabled)
                    }
                case .review:
                    Button("Open project") { openNotificationProject(it) }
                    Button("Open GitHub") { openReviewExternally(it) }
                    Button("Review") { openReviewWorkspace(it) }.buttonStyle(.borderedProminent)
                case .fleet:
                    Button("Open project") { openNotificationProject(it) }
                    Button("Stop run", role: .destructive) { killRun(it) }.tint(StatusPalette.bad)
                case .attention:
                    Button("Dismiss") { acknowledgeAttention(it, open: false) }
                    Button("Open") { acknowledgeAttention(it, open: true) }
                        .buttonStyle(.borderedProminent)
                case .message:
                    Button("Clear messages") { Task { await clearBoardMessages() } }
                    if !it.project.isEmpty {
                        Button("Open board") { openMessage(it) }.buttonStyle(.borderedProminent)
                    }
                case .killed, .run:
                    Button("Open project") { openNotificationProject(it) }
                    Button("Review changes") { openChangeSurface(it) }.buttonStyle(.borderedProminent)
                case .blocked:
                    if it.denialCause != "gate_control" {
                        Button("Allow here") { policyAllow(it, project: it.project) }
                        Button("Allow everywhere") { policyAllow(it, project: nil) }
                    }
                    Button("Dismiss") { dismissDenial(it) }
                case .system:
                    Button("Dismiss") { dismissSystem(it) }
                case .directiveSync:
                    if it.id == Self.directiveDriftID {
                        Button("Sync when clean") { syncDriftWhenClean(it) }.buttonStyle(.borderedProminent)
                    } else {
                        Button("Sync now") { syncDirectives(it) }.buttonStyle(.borderedProminent)
                    }
                case .reminder:
                    Button("Open project") { openNotificationProject(it) }
                    Button("Dismiss") { dismissReminder(it) }.buttonStyle(.borderedProminent)
                case .deployFailed:
                    Button("Open project") { openNotificationProject(it) }.buttonStyle(.borderedProminent)
                case .ownerStep:
                    Button("Open project") { openNotificationProject(it) }.buttonStyle(.borderedProminent)
                case .conflict:
                    if it.project.isEmpty {
                        Button("List conflicts") { openConflict(it) }.buttonStyle(.borderedProminent)
                    } else {
                        Button("Open roadmap") { openConflict(it) }.buttonStyle(.borderedProminent)
                    }
                }
            }
        }
        .controlSize(.small)
        .padding(.horizontal, 4)
    }

    // Keyboard-first navigation, mirroring InboxView (macOS 13 has no
    // .onKeyPress): j/k or arrows move, Return runs the primary action,
    // Delete denies a focused approval.
    private func keyHandler(_ proxy: ScrollViewProxy) -> some View {
        ZStack {
            NotifKeyHandler(
                onUp: { move(-1) },
                onDown: { move(1) },
                onPrimary: { if let it = focusedItem { primary(it) } },
                onDeny: {
                    guard let it = focusedItem else { return }
                    if it.kind == .approval { deny(it) }
                    if it.kind == .blocked { dismissDenial(it) }
                }
            )
            Button("") { if let it = focusedItem { primary(it) } }
                .keyboardShortcut(.return, modifiers: .command).opacity(0)
            Button("") {
                guard let it = focusedItem else { return }
                if it.kind == .approval { deny(it) }
                if it.kind == .blocked { dismissDenial(it) }
            }
                .keyboardShortcut(.delete, modifiers: .command).opacity(0)
        }
        .frame(width: 0, height: 0)
    }

    private var focusedItem: NotifItem? {
        items.indices.contains(highlight) ? items[highlight] : nil
    }

    private func primary(_ it: NotifItem) {
        if it.inboxBlock == .recovery { model.openPrivacyRecovery(it.ref); return }
        if it.inboxBlock == .run {
            if !it.project.isEmpty { openNotificationProject(it) }
            return
        }
        switch it.kind {
        case .update: relaunch(it)
        case .approval: allow(it)
        case .plan: approvePlan(it)
        case .review: openReviewWorkspace(it)
        case .fleet: openNotificationProject(it)
        case .attention: acknowledgeAttention(it, open: true)
        case .message: openMessage(it)
        case .killed, .run: openChangeSurface(it)
        case .blocked: policyAllow(it, project: it.project)
        case .system: dismissSystem(it)
        case .directiveSync: syncDirectives(it)
        case .reminder: dismissReminder(it)
        case .conflict: openConflict(it)
        case .deployFailed: openNotificationProject(it)
        case .ownerStep: openNotificationProject(it)
        }
    }

    private func move(_ delta: Int) {
        guard !items.isEmpty else { return }
        highlight = max(0, min(items.count - 1, highlight + delta))
    }

    // MARK: - Actions (all thin dispatchers; the Go side owns the effect)

    private func allow(_ it: NotifItem) {
        NotificationEvidence.record(item: it, stage: "acted", action: "allow")
        CommandemDispatch.approveTool(commandemPath: model.commandemPath, id: it.ref, allow: true,
                                      source: "notification")
        model.pendingApprovals.removeAll { $0.id == it.ref }
        model.flash("Allowed \(it.title) in \(it.project)")
        reindex()
    }

    private func deny(_ it: NotifItem) {
        NotificationEvidence.record(item: it, stage: "acted", action: "deny")
        CommandemDispatch.approveTool(commandemPath: model.commandemPath, id: it.ref, allow: false,
                                      source: "notification")
        model.pendingApprovals.removeAll { $0.id == it.ref }
        model.flash("Denied \(it.title) in \(it.project)")
        reindex()
    }

    private func always(_ it: NotifItem, _ scope: String, _ pattern: String) {
        let action = scope == "global" ? "allow_global" : (scope == "project" ? "allow_here" : "allow")
        NotificationEvidence.record(item: it, stage: "acted", action: action)
        let where_ = scope == "session" ? "this session"
            : (scope == "project" ? it.project : "all projects")
        model.flash("Requested approval for \(it.title) (\(where_))")
        Task {
            let result = await CommandemExec.capture(commandemPath: model.commandemPath,
                CommandemDispatch.approveToolAlwaysArgs(id: it.ref, scope: scope,
                    pattern: pattern, source: "notification"))
            if result.ok {
                model.flash("Approval request accepted")
            } else {
                let reason = result.combined.isEmpty ? "commandem exited \(result.exitCode)" : result.combined
                model.flash("Approval request failed: \(reason)")
            }
        }
        // The stream owns row removal and reindexing after the gate responds.
    }

    #if DEBUG
    /// Joins the production action's real child in the focused refusal receiver.
    func approvePlanForTesting(_ it: NotifItem) -> Task<Void, Never> { approvePlan(it) }
    #endif

    @discardableResult
    private func approvePlan(_ it: NotifItem) -> Task<Void, Never> {
        NotificationEvidence.record(item: it, stage: "acted", action: "approve")
        return Task {
            let result = await model.approveAgentRun(runID: it.ref, project: it.project)
            // A refusal stays visible with its named reason. The authoritative
            // feed owns row removal after an actual accepted transition.
            if !result.accepted { return }
        }
    }

    private func openReviewWorkspace(_ it: NotifItem) {
        NotificationEvidence.record(item: it, stage: "acted", action: "open")
        guard let number = Int(it.ref) else {
            openReviewExternally(it)
            return
        }
        onOpenReview(it.project, number)
    }

    private func openReviewExternally(_ it: NotifItem) {
        NotificationEvidence.record(item: it, stage: "acted", action: "open")
        if let s = it.url, let u = URL(string: s) {
            LinkOpen.open(u)
        } else {
            openProject(it.project)
        }
    }

    private func killRun(_ it: NotifItem) {
        NotificationEvidence.record(item: it, stage: "acted", action: "stop")
        // Fleet kill-through: the namespaced <node>:<run_id> is the ref.
        Task { _ = await CommandemExec.capture(commandemPath: model.commandemPath,
                                               ["kill", "--run", it.ref]) }
        model.flash("Stopping \(it.ref)")
    }

    private func dismissDenial(_ it: NotifItem) {
        NotificationEvidence.record(item: it, stage: "acted", action: "dismiss")
        store.dismissDenial(String(it.id.dropFirst("blocked:".count)))
        model.flash("Dismissed blocked \(it.title.prefix(30))")
    }

    private func acknowledgeAttention(_ it: NotifItem, open: Bool) {
        guard let snapshot = model.attentionProjects.first(where: { $0.name == it.project })
        else { return }
        NotificationEvidence.record(item: it, stage: "acted", action: open ? "open" : "dismiss")
        if open { openProject(it.project) }
        model.dismissAttention(snapshot)
        reindex()
    }

    private func openMessage(_ it: NotifItem) {
        guard !it.project.isEmpty else { return }
        NotificationEvidence.record(item: it, stage: "acted", action: "open")
        // BoardPane durably marks the project's thread read as it opens. Mirror
        // that expected state immediately so the bell/Dock count clears in the
        // same interaction; the next poll restores it if the command fails.
        store.markBoardProjectRead(it.project)
        ChatRegistry.shared.viewState(for: it.project).tab = .board
        openProject(it.project)
    }

    private func clearBoardMessages(restoringOnFailure keys: Set<String> = []) async {
        guard !clearingBoardMessages else { return }
        clearingBoardMessages = true
        defer { clearingBoardMessages = false }
        guard await model.clearAllBoardMessages(surface: "notification_center") != nil
        else {
            store.restore(keys)
            return
        }
        reindex()
    }

    /// Apple-style Clear All removes the visible observations immediately.
    /// Sources with a safe acknowledgement semantic also flow through their
    /// shared owner: project attention is acknowledged through CommandemModel
    /// (the same path Home uses), and board messages are durably marked read.
    /// Approvals/reviews/runs remain unresolved in their owning work surfaces;
    /// clearing a notification must never fabricate a decision or completion.
    private func clearAllNotifications() {
        guard model.clearAllNotifications(surface: "notification_center") > 0 else { return }
        highlight = 0
    }

    private var clearableItems: [NotifItem] {
        if let preview { return preview }
        return store.clearableItems(model: model)
    }

    /// Compute model-owned acknowledgement targets independently of row kind.
    /// A precise approval/review/run row may suppress a generic attention row,
    /// but Clear All still represents that project observation on both Home and
    /// Notifications and therefore must acknowledge it once.
    static func attentionClearTargets(items: [NotifItem],
                                      attention: [CommandemProject]) -> [CommandemProject] {
        NotificationCenterStore.attentionClearTargets(items: items, attention: attention)
    }

    // openChangeSurface deep-links a run item to the CHANGE CARD (the intent-led
    // WHAT/WHY/RISK view), the same viewState().tab = .diff seam InboxView uses.
    private func openChangeSurface(_ it: NotifItem) {
        NotificationEvidence.record(item: it, stage: "acted", action: "open")
        ChatRegistry.shared.viewState(for: it.project).tab = .diff
        openProject(it.project)
    }

    private func openNotificationProject(_ it: NotifItem) {
        NotificationEvidence.record(item: it, stage: "acted", action: "open")
        openProject(it.project)
    }

    private func relaunch(_ it: NotifItem) {
        NotificationEvidence.record(item: it, stage: "acted", action: "relaunch")
        AppUpdateWatch.relaunch(requester: .button)
    }

    private func dismissSystem(_ it: NotifItem) {
        NotificationEvidence.record(item: it, stage: "acted", action: "dismiss")
        _ = store.markSeen([it])
        reindex()
    }

    // "Sync now" (deferred Swift item 5): runs `brief --apply` fleet-wide
    // (never scoped to only the out-of-date set -- this surface only has a
    // COUNT, not project names; a no-op for every already-current project,
    // so a fleet-wide apply is behaviorally equivalent). Optimistically
    // clears the count so the row disappears immediately; `runCaptured`
    // flashes the REAL result (never fabricates success).
    private func syncDriftWhenClean(_ it: NotifItem) {
        NotificationEvidence.record(item: it, stage: "acted", action: "sync")
        store.syncDriftWhenClean(model: model)
        reindex()
    }

    private func syncDirectives(_ it: NotifItem) {
        NotificationEvidence.record(item: it, stage: "acted", action: "sync")
        model.runCaptured(["brief", "--apply"], path: model.commandemPath,
                          success: "\(ProductPaneName.standingDirectives) synced",
                          failure: "\(ProductPaneName.standingDirectives) sync failed")
        store.clearDirectiveSyncCount()
        reindex()
    }

    // dismissReminder cancels a due, agent-owned reminder (D6,
    // internal/agentreminders): the Go inbox item's own `action` field names
    // `reminders --disable <id>` (cmd/commandem/inbox.go's
    // inboxOwnedReminders), the existing "reminders" verb's cancel path, not
    // a new subprocess pattern -- the same `model.runCaptured` dispatch
    // policyAllow/syncDirectives above already use. Removes the row
    // optimistically like approvePlan/killRun; a failed command still
    // flashes the real failure, and the next poll corrects the list either
    // way.
    private func dismissReminder(_ it: NotifItem) {
        NotificationEvidence.record(item: it, stage: "acted", action: "dismiss")
        model.runCaptured(["reminders", "--disable", it.ref], path: model.commandemPath,
                          success: "Dismissed reminder in \(it.project)",
                          failure: "Reminder dismiss failed")
        for row in model.effectiveReviewProjection.items where row.ref == it.ref {
            model.privacyRecoveryInbox.removeOrdinaryItem(id: row.id)
        }
        store.inboxItems.removeAll { $0.ref == it.ref }
        reindex()
    }

    private func openProject(_ project: String) {
        onOpenProject(project)
    }

    // openConflict resolves a roadmap<->GitHub sync conflict card (D6
    // follow-up to 8f5a5c04's documented "conflict is a separate gap"). A
    // conflict scoped to exactly one project gets the same "go look and
    // decide" treatment openChangeSurface/openMessage give their own kinds:
    // land on that project's Roadmap tab, where the pending conflict is
    // visible, rather than a one-shot CLI print with nowhere to act. The
    // batched fleet-wide card (cmd/commandem/inbox.go's
    // inboxRoadmapConflicts leaves `Project` empty once more than one
    // project has a pending conflict) has no single project to deep-link
    // into, so it runs the item's own `action` (the read-only
    // "roadmap --conflicts" listing) through the same model.runCaptured
    // dispatch dismissReminder/syncDirectives/policyAllow already use,
    // flashing the real result rather than fabricating one.
    private func openConflict(_ it: NotifItem) {
        NotificationEvidence.record(item: it, stage: "acted", action: "open")
        guard it.project.isEmpty else {
            ChatRegistry.shared.viewState(for: it.project).tab = .roadmap
            openProject(it.project)
            return
        }
        let args = it.action.split(separator: " ").map(String.init)
        guard !args.isEmpty else { return }
        model.runCaptured(args, path: model.commandemPath,
                          success: "Listed roadmap sync conflicts",
                          failure: "Could not list roadmap sync conflicts")
    }

    private func policyAllow(_ it: NotifItem, project: String?) {
        let pattern = it.pattern ?? ""
        guard !pattern.isEmpty, it.denialCause != "gate_control" else { return }
        NotificationEvidence.record(item: it, stage: "acted",
                                    action: project == nil ? "allow_global" : "allow_here")
        let path = model.commandemPath
        Task {
            let outcome = await store.allowDenial(pattern: pattern, project: project) { args in
                await CommandemExec.capture(commandemPath: path, args)
            }
            switch outcome {
            case .allowed:
                model.flash("Allowed \(pattern)" + (project.map { " in \($0)" } ?? " everywhere"))
            case .failed(let text):
                model.flash("Policy write failed: \(text.prefix(140))")
            }
            await store.refresh(model: model, force: true)
            reindex()
        }
    }

    // Keep the highlight in range after an optimistic removal.
    private func reindex() {
        if highlight >= items.count { highlight = max(0, items.count - 1) }
    }

    // MARK: - Fetch

    // Refresh the app-lifetime store. A non-forced request inside its coalescing
    // window is dropped so approval bursts cannot spawn a subprocess storm.
    private func refresh(force: Bool) async {
        guard preview == nil else { return }
        await store.refresh(model: model, force: force)
        reindex()
    }

    // MARK: - Merge (pure + testable)

    // Urgency slots the folded sources into the same chain rules.Urgency uses for
    // the inbox items (approval 100 > plan 70 > killed 65 > review 60 > failed 50
    // > finished 45), so ONE ranked stream reads top-down like `commandem status`.
    static let urgencyUpdate = 130
    static let urgencyApproval = 100
    static let urgencyFleetAwaiting = 70
    static let urgencyFleetFailed = 50
    static let urgencyMessage = 35
    static let urgencyBlocked = 30
    // directive_sync is pure housekeeping (no live decision blocking a turn),
    // so it sorts below every other kind -- see `directiveSyncItem`.
    static let urgencyDirectiveSync = 20

    static func merge(inbox: [CommandemInbox.Item],
                      approvals: [ApprovalItem],
                      attention: [CommandemProject],
                      fleet: [FleetAttnItem],
                      board: [CommandemBoard.Message] = [],
                      denials: [DenialRow],
                      dismissedDenials: Set<String> = [],
                      updateAvailable: Bool,
                      updateRevision: String = "") -> [NotifItem] {
        var out: [NotifItem] = []

        // Update-ready: pinned top.
        if updateAvailable {
            out.append(NotifItem(
                id: "update", kind: .update, urgency: urgencyUpdate, project: "",
                title: "Update ready",
                detail: "A newer build is installed. Relaunch to run it.",
                age: "", ref: "", url: nil, node: nil, pattern: nil,
                revision: updateRevision))
        }

        // Tool approvals (live off the stream, with the always-allow pattern).
        for a in approvals {
            let title = a.preview.isEmpty ? a.tool : "\(a.tool): \(a.preview)"
            out.append(NotifItem(
                id: "approval:\(a.project):\(a.id)", kind: .approval, urgency: urgencyApproval,
                project: a.project, title: title,
                detail: a.kind == "cap" ? "A fingerprint on this Mac is required." : "",
                age: "", ref: a.id, url: nil, node: nil, pattern: a.pattern,
                approvalKind: a.kind ?? ""))
        }

        // The Go-ranked inbox remainder (plan/killed/review/run). The `approval`
        // kind was filtered out at fetch (sourced live above). `notify` and
        // `revision` carry the Go-side classification (internal/notifications)
        // and dedup episode verbatim -- e.g. a killed run always arrives
        // notify=false (ClassifyKilledRun), a failed conduct/orchestrate
        // subtask arrives notify=false (ClassifyFailedRun); revision defaults
        // to "" (identity-only dedup, the pre-redesign behavior) when an older
        // CLI sends no episode.
        for it in inbox {
            let block: NotifItem.InboxBlock? = it.recovery != nil ? .recovery : (it.kind == "blocked" ? .run : nil)
            let kind = block == .recovery ? NotifKind.review : (block == .run ? .run : NotifKind(rawValue: it.kind) ?? .run)
            out.append(NotifItem(
                id: it.id, kind: kind, urgency: it.urgency,
                project: it.project, title: it.title, detail: it.detail ?? "",
                age: it.age ?? "", ref: it.recovery?.descriptor.id ?? it.ref, url: it.url, node: it.node, pattern: nil,
                action: it.action, revision: it.episode, notify: it.recovery == nil ? it.notify : false,
                ephemeralRecovery: it.recovery?.descriptor.retention == .ephemeral, inboxBlock: block))
        }

        // Fleet attention (always additive -- the inbox is local only).
        for f in fleet {
            let awaiting = f.phase != "failed"
            out.append(NotifItem(
                id: "fleet:\(f.run)", kind: .fleet,
                urgency: awaiting ? urgencyFleetAwaiting : urgencyFleetFailed,
                project: f.project,
                title: f.task ?? (awaiting ? "run awaiting approval" : "run failed"),
                detail: [f.reason, f.err ?? ""].filter { !$0.isEmpty }.joined(separator: " -- "),
                age: "", ref: f.run, url: nil, node: f.node, pattern: nil))
        }

        // Attention entries, folded ONLY for projects no precise inbox/approval
        // row already covers (so a pending-approval project shows its Allow/Deny
        // row, not a duplicate generic "needs you"). This is where failing
        // checks / monitor-down / broken-links / error / stalled surface -- the
        // reasons the inbox does not carry.
        var covered = Set(approvals.map(\.project))
        covered.formUnion(inbox.map(\.project))
        for p in attention where !covered.contains(p.name) {
            out.append(NotifItem(
                id: "attention:\(p.name)", kind: .attention, urgency: p.urgency ?? 40,
                project: p.name,
                title: p.suggest ?? "Needs attention",
                detail: "", age: "", ref: p.name, url: nil, node: nil, pattern: nil,
                revision: attentionRevision(p)))
        }

        // Board messages use the canonical unread state shared with Home. The
        // merge still filters read rows defensively so a successful clear can
        // update cached values synchronously without waiting for the next poll.
        // OWNER DECISION 2026-10-14: no board message notifies a human, of any
        // kind (status/note/handoff alike) -- mirrors internal/notifications.
        // ClassifyBoardMessage / NotificationClassification.classifyBoardMessage
        // exactly. The board is an agent-to-agent audit/tracking/graph record,
        // not a human inbox: a real board.jsonl audit found every recipient is
        // a project or `all`, never a person. The message stays fully
        // browsable via `commandem board` / BoardPaneView / the Activity feed
        // regardless -- this only gates the notification surface.
        for message in board where !message.read {
            let target = CommandemBoard.targetProject(for: message) ?? ""
            let route = "\(message.sender) → \(message.to)"
            let kind = message.kind == "note" ? route : "\(route) · \(message.kind)"
            out.append(NotifItem(
                id: "message:\(message.id)", kind: .message, urgency: urgencyMessage,
                project: target, title: message.body, detail: kind,
                age: String(message.at.prefix(16)), ref: message.id,
                url: nil, node: nil, pattern: nil,
                notify: NotificationClassification.classifyBoardMessage(message.kind)))
        }

        // Recently-blocked denials: the no-dead-ends offers, at the bottom.
        for d in denials where !dismissedDenials.contains(d.id) {
            out.append(NotifItem(
                id: "blocked:\(d.id)", kind: .blocked, urgency: urgencyBlocked,
                project: d.project,
                title: d.command.isEmpty ? d.tool : d.command,
                detail: d.isGateControl
                    ? "Blocked: Commandem's own control file. A saved allow cannot cover it."
                    : "Blocked. Allow it here or everywhere (writes policy).",
                age: localAge(d.ts), ref: d.pattern, url: nil, node: nil,
                pattern: d.pattern, denialCause: d.cause))
        }

        return sortByUrgency(out)
    }

    /// A UTC audit timestamp shown in the viewer's local time
    /// ("yyyy-MM-dd HH:mm"). Falls back to the raw 16-character slice when the
    /// stamp does not parse.
    static func localAge(_ ts: String, timeZone: TimeZone = .current) -> String {
        let date = (try? Date(ts, strategy: Date.ISO8601FormatStyle()))
            ?? (try? Date(ts, strategy: Date.ISO8601FormatStyle(includingFractionalSeconds: true)))
        guard let date else { return String(ts.prefix(16)) }
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = timeZone
        f.dateFormat = "yyyy-MM-dd HH:mm"
        return f.string(from: date)
    }

    /// Most-urgent first; stable by project then id within a tier. Factored
    /// out so `NotificationCenterStore.rawItems` can re-sort after appending
    /// the directive_sync item (discovered by the store's own poll, not one
    /// of the sources `merge` folds) without duplicating the comparator.
    static func sortByUrgency(_ items: [NotifItem]) -> [NotifItem] {
        items.sorted {
            if $0.urgency != $1.urgency { return $0.urgency > $1.urgency }
            if $0.project != $1.project { return $0.project < $1.project }
            return $0.id < $1.id
        }
    }

    /// The `directive_sync` preference's "ask" row (docs/design-notification-
    /// center.md, deferred Swift item 5): N registered projects' CLAUDE.md/
    /// AGENTS.md/GEMINI.md are out of date against the standing directives
    /// source. nil when the count is 0 (in sync, or not checked yet) so no
    /// row is appended -- the id is stable (not count-keyed) so the row
    /// never flickers in the list across polls, while `revision` carries the
    /// count so a GENUINELY new out-of-date count resurfaces even if the
    /// owner already cleared the previous one. HONEST LIMIT: the Swift-side
    /// check (DirectiveSyncCheck) can only parse an out-of-date COUNT from
    /// `commandem brief`'s dry-run text, not the Go side's exact content
    /// hash -- two different directive states that happen to produce the
    /// same count will not re-notify each other.
    static func directiveSyncItem(outOfDateCount: Int) -> NotifItem? {
        guard outOfDateCount > 0 else { return nil }
        let plural = outOfDateCount == 1 ? "project" : "projects"
        let verb = outOfDateCount == 1 ? "needs" : "need"
        return NotifItem(
            id: "directive_sync", kind: .directiveSync, urgency: urgencyDirectiveSync,
            project: "", title: "\(outOfDateCount) \(plural) \(verb) the latest directives",
            detail: "Your standing directives changed.", age: "", ref: "directive_sync",
            url: nil, node: nil, pattern: nil,
            revision: "count:\(outOfDateCount)")
    }

    static let directiveDriftID = "directive_drift"

    /// One fleet row for `directive_drift`: how many projects are behind the
    /// standing directives and in which way. The words and counts are Go's;
    /// this only lays them out. nil when nothing is behind or not yet read.
    static func directiveDriftItem(report: DirectiveDriftCheck.Report?) -> NotifItem? {
        guard let report, report.behind > 0 else { return nil }
        let n = report.behind
        var parts: [String] = []
        let deferred = report.count(.deferred)
        if deferred > 0 { parts.append("\(deferred) deferred (local guidance edits)") }
        if report.count(.stale) > 0 { parts.append("\(report.count(.stale)) stale") }
        if report.count(.missing) > 0 { parts.append("\(report.count(.missing)) missing") }
        return NotifItem(
            id: directiveDriftID, kind: .directiveSync, urgency: urgencyDirectiveSync,
            project: "", title: "\(n) \(n == 1 ? "project is" : "projects are") behind on directives",
            detail: parts.joined(separator: ", "), age: "", ref: report.syncCandidates.joined(separator: "\n"),
            url: nil, node: nil, pattern: nil,
            revision: "drift:\(report.count(.deferred)):\(report.count(.stale)):\(report.count(.missing))")
    }

    /// Only condition-bearing attention fields belong in notification
    /// identity. Repository activity, board counts, icon metadata, and link
    /// check timestamps can change while the same actionable condition remains
    /// unresolved; including the whole project snapshot caused Clear All rows
    /// to reappear after ordinary stream refreshes.
    static func attentionRevision(_ project: CommandemProject) -> String {
        let checks = (project.checkResults ?? [])
            .sorted { $0.name < $1.name }
            .map { "\($0.name)=\($0.ok)" }
            .joined(separator: "\u{1e}")
        let urgency = project.urgency.map { String($0) } ?? ""
        let stalled = project.stalled.map { String($0) } ?? ""
        let checkOK = project.checkOK.map { String($0) } ?? ""
        let linksOK = project.links.map { String($0.ok) } ?? ""
        let brokenCount = project.links?.brokenCount.map { String($0) } ?? ""
        let linksErrored = project.links?.errored.map { String($0) } ?? ""
        let fields = [
            project.bucket ?? "", project.suggest ?? "",
            urgency, stalled, project.error ?? "", checkOK, checks,
            linksOK, brokenCount, linksErrored,
        ]
        guard let data = try? JSONEncoder().encode(fields) else { return "" }
        return SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
    }

}

// NotifRow is a pure Equatable child struct (== over value data, no closures) so
// a live refresh re-renders only the rows whose value changed -- the render
// doctrine for a pane holding polled + streamed state.
struct NotifRow: View, Equatable {
    let item: NotifItem
    let focused: Bool

    static func == (a: NotifRow, b: NotifRow) -> Bool {
        a.item == b.item && a.focused == b.focused
    }

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: glyph)
                .foregroundStyle(tint)
                .frame(width: 18)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(kindLabel)
                        .font(.system(.caption2, design: .rounded).weight(.semibold))
                        .foregroundStyle(tint)
                    if !projectLabel.isEmpty {
                        Text(projectLabel)
                            .font(.system(.caption, design: .rounded))
                            .foregroundStyle(.secondary)
                    }
                    if !item.age.isEmpty {
                        Text(item.age).font(.caption2).foregroundStyle(.tertiary)
                    }
                    Spacer()
                }
                Text(item.title)
                    .font(.body.weight(.medium))
                    .lineLimit(1)
                    .truncationMode(.middle)
                if !item.detail.isEmpty {
                    Text(item.detail)
                        .font(.system(.caption, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
            }
        }
        .padding(10)
        .background(
            RoundedRectangle(cornerRadius: Radius.md)
                .fill(focused
                      ? tint.opacity(0.14)
                      : (Surface.elevated.color ?? Color.secondary.opacity(0.05)))
        )
        .overlay(
            RoundedRectangle(cornerRadius: Radius.md)
                .stroke(focused ? tint.opacity(0.5) : Color.clear, lineWidth: 1.5)
        )
    }

    private var projectLabel: String {
        guard !item.project.isEmpty else { return "" }
        return item.node.map { "\($0):\(item.project)" } ?? item.project
    }

    private var kindLabel: String {
        if item.inboxBlock == .run { return "BLOCKED" }
        switch item.kind {
        case .update: return "UPDATE"
        case .approval: return "APPROVAL"
        case .plan: return "PLAN"
        case .fleet: return "OUTPOST"
        case .attention: return "ATTENTION"
        case .killed: return "KILLED"
        case .review: return "REVIEW"
        case .run: return "RUN"
        case .message: return "MESSAGE"
        case .blocked: return "BLOCKED"
        case .system: return "SYSTEM"
        case .directiveSync: return "DIRECTIVE SYNC"
        case .reminder: return "REMINDER"
        case .conflict: return "CONFLICT"
        case .deployFailed: return "DEPLOY FAILED"
        case .ownerStep: return "YOUR STEP"
        }
    }

    private var glyph: String {
        if item.inboxBlock == .run { return "nosign" }
        if item.inboxBlock == .recovery { return "tray.full" }
        switch item.kind {
        case .update: return "arrow.up.circle.fill"
        case .approval: return "hand.raised.fill"
        case .plan: return "checklist"
        case .fleet: return "server.rack"
        case .attention: return "exclamationmark.triangle.fill"
        case .killed: return "xmark.octagon.fill"
        case .review: return "arrow.triangle.pull"
        case .run: return "bolt.horizontal.circle"
        case .message: return "envelope.fill"
        case .blocked: return "nosign"
        case .system: return "stethoscope"
        case .directiveSync: return "arrow.triangle.2.circlepath"
        case .reminder: return "bell.fill"
        case .conflict: return "arrow.triangle.branch"
        case .deployFailed: return "shippingbox.fill"
        case .ownerStep: return "person.fill.checkmark"
        }
    }

    // Tint follows the urgency semantics: red at the top (approvals/attention),
    // amber for plans/killed/blocked, blue for review/finished/update.
    private var tint: Color {
        if item.inboxBlock != nil { return StatusPalette.warn }
        switch item.kind {
        case .approval, .attention, .deployFailed: return StatusPalette.bad
        // reminder joins the plan/killed/blocked amber tier: urgencyReminder
        // (65, cmd/commandem/inbox.go) sits between plan (70) and blocked
        // (68) above it and review (60) below -- a due, owner-authored
        // reminder needing action, not an urgent failure (approval/attention)
        // nor a passive FYI (review/update/message/directiveSync). conflict
        // joins the same tier: urgencyConflict (55, cmd/commandem/inbox.go)
        // sits just below review (60) but it is a pending roadmap<->GitHub
        // sync decision needing resolution, not a passive FYI.
        case .plan, .killed, .blocked, .reminder, .conflict, .ownerStep: return StatusPalette.warn
        case .fleet: return item.urgency >= NotificationCenterView.urgencyFleetAwaiting
            ? StatusPalette.warn : StatusPalette.bad
        case .review, .update, .message, .directiveSync: return StatusPalette.info
        case .run: return .secondary
        case .system: return StatusPalette.bad
        }
    }
}

// NotifKeyHandler routes up/down/j/k/Return/Delete for the keyboard-first list
// (macOS 13 has no .onKeyPress). Mirrors InboxView's handler.
private struct NotifKeyHandler: NSViewRepresentable {
    let onUp: () -> Void
    let onDown: () -> Void
    let onPrimary: () -> Void
    let onDeny: () -> Void

    func makeNSView(context: Context) -> KeyView {
        let v = KeyView()
        v.wire(onUp, onDown, onPrimary, onDeny)
        return v
    }
    func updateNSView(_ v: KeyView, context: Context) {
        v.wire(onUp, onDown, onPrimary, onDeny)
    }

    final class KeyView: NSView {
        private var onUp: (() -> Void)?
        private var onDown: (() -> Void)?
        private var onPrimary: (() -> Void)?
        private var onDeny: (() -> Void)?

        func wire(_ up: @escaping () -> Void, _ down: @escaping () -> Void,
                  _ primary: @escaping () -> Void, _ deny: @escaping () -> Void) {
            onUp = up; onDown = down; onPrimary = primary; onDeny = deny
        }

        override var acceptsFirstResponder: Bool { true }
        override func keyDown(with event: NSEvent) {
            switch event.keyCode {
            case 126: onUp?()          // up arrow
            case 40: onUp?()           // k
            case 125: onDown?()        // down arrow
            case 38: onDown?()         // j
            case 36, 76: onPrimary?()  // return / keypad enter
            case 51, 117: onDeny?()    // delete / forward-delete
            default: super.keyDown(with: event)
            }
        }
    }
}
