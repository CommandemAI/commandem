import Foundation

// BridgePlan: the pure ordering and membership function behind the Bridge screen
// (design-review 10 section 2.2, build order 18 slice B2). NO entry point yet.
//
// Rules this file holds, so a reader does not have to re-derive them:
// - Go owns attention policy. A signal reaches Trouble only because Go gave it
//   `tier == 1`; Swift never regrades from severity or evidence prose.
// - Section ORDER is fixed. Tiers decide membership and form, never position, so
//   a down site can never sit under twenty run rows.
// - Nothing is fabricated. A fact the CLI did not send is `unknown`, a section
//   whose source was not read is replaced by one honest sentence, never by an
//   empty list that reads as "none" and never by a zero.
// - No clock, no I/O. Ages are computed by the document builder from raw stamps.

enum BridgeScope: Equatable {
    case all
    case project(String)

    var project: String? {
        if case .project(let p) = self { return p }
        return nil
    }
}

enum BridgeSectionID: String, CaseIterable, Equatable {
    case waiting, trouble, running, queued, squadrons, toReview, quota, sites, checks, hygiene

    var title: String {
        switch self {
        case .waiting: return "Decisions"
        case .trouble: return "Trouble"
        case .running: return "Running"
        case .queued: return "Queued"
        case .squadrons: return "Squadrons"
        case .toReview: return "To review"
        case .quota: return "Quota"
        case .sites: return "Sites"
        case .checks: return "Checks"
        case .hygiene: return "Project hygiene"
        }
    }

    /// Sections that list rows. The rest are one line.
    var isList: Bool {
        switch self {
        case .waiting, .trouble, .running, .queued, .squadrons: return true
        default: return false
        }
    }
}

struct BridgeSectionPlan: Equatable, Identifiable {
    let section: BridgeSectionID
    var rows: [BridgeRow] = []
    /// Total rows before the cap, so "N more" and the header count are exact.
    var total: Int = 0
    /// One-line sections, and the honest sentence for an unread section.
    var line: String? = nil
    /// True for the one-line "could not read" stand-in of a list section.
    var unread = false
    /// Squadron rows (only the `.squadrons` section); `rows` stays empty there.
    var squadrons: [BridgeSquadron] = []
    var id: BridgeSectionID { section }
}

struct BridgeFinished: Equatable {
    /// nil in any field means the source did not say.
    var count: Int?
    var failed: Int?
    var withBranch: Int?
    var since: String?
    /// nil = every project; a name = this project only.
    var project: String?
    /// Failed or stopped runs that finished in the last 24 hours; nil = not read.
    var failedLastDay: Int? = nil
    /// The same count per project, for a project-scoped Bridge.
    var failedLastDayByProject: [String: Int] = [:]
}

struct BridgeOutpost: Equatable {
    let name: String
    let reachable: Bool?
    let stale: Bool?
}

enum BridgeChecksState: Equatable {
    /// The project declares no check command: the section is absent.
    case noCommand
    case unknown
    case results(passing: Int, failing: Int)
}

/// Whether a source the Bridge counts from was read. A failed read is never
/// shown as zero.
enum BridgeSourceState: Equatable {
    case ok, notRead
    case failed(String)
    var isOK: Bool { self == .ok }
}

struct BridgeInput: Equatable {
    var needsYou: [NeedsYouItem] = []
    /// The needs-you store's phase: loading or failed means the Waiting count is unknown or partial.
    var needsYouPhase: NeedsYouTally.Phase = .ok
    /// `queue --json`: failed or not read means Running and Queued are unknown.
    var runsState: BridgeSourceState = .ok
    /// Every failed or stopped run from the last 24 hours, newest first (capped
    /// at BridgeLive.failedListCap). nil = receipts not read.
    var failedRecent: [ReceiptJSON]? = nil
    /// The Go failed list (`brief --morning` failed_runs): the same set as the tile count. nil = not read.
    var failedRuns: [BridgeFinishedRun]? = nil
    /// The Fleet section's projects (snapshot plus the board's current
    /// Missions), mapped by the pane. nil = not built yet.
    var fleet: [BridgeFleetProject]? = nil
    /// Latest receipt per project from the same bounded read as Debrief.
    var fleetLatestReceipts: [String: ReceiptJSON]? = nil
    /// nil = `observe` not read yet. Non-nil with `bridgeSchema == nil` = a CLI
    /// that predates tiers: runs and needs-you only, plus the update sentence.
    var signals: [CommandemMonitor.Signal]? = nil
    var bridgeSchema: Int? = nil
    /// Per-source errors `observe` reported, named in place, never rendered as empty.
    var sourceErrors: [String: String] = [:]
    var runs: [AgentRunJSON] = []
    var finished: BridgeFinished? = nil
    /// The most recent finished runs (newest first, capped at load), from the
    /// receipts the Bridge already reads. nil = not read.
    var recent: [ReceiptJSON]? = nil
    /// nil = `fleet --json` not read (or zero Outposts, which draws nothing).
    var outposts: [BridgeOutpost]? = nil
    /// Legacy count (`fleet --json`), used only while `squadrons` is nil.
    var activeSquadrons: Int? = nil
    /// `squadron ls --json`. nil = not read; [] = read, none open.
    var squadrons: [SquadronJSON]? = nil
    /// Why `squadrons` is nil when the read FAILED (as opposed to "not read yet").
    /// A failed read is named in the Squadrons section, never drawn as quiet.
    var squadronsFailure: String? = nil
    /// The remembered "stop without asking" answer (`squadron_stop_without_asking`).
    var squadronStopWithoutAsking: Bool = false
    var stopInForce: Bool? = nil
    var runnerUp: Bool? = nil
    var checks: BridgeChecksState = .noCommand
    /// `projects dashboard --fleet --json` (the command view). nil = not read yet.
    var command: BridgeCommandSource? = nil
    /// `profile ls --json`, read once per refresh. Names only decorate lanes and
    /// squadron members; empty (not read, or an older binary) changes nothing.
    var profiles: [AgentProfileRow] = []
}

struct BridgePlan: Equatable {
    var sections: [BridgeSectionPlan]
    /// "Update the commandem CLI to see health here", the not-read-yet sentence, or nil.
    var healthNote: String?
    /// The failed-run window, stated on screen (NeedsYouSummary.windowNote), when
    /// the Waiting section exists.
    var windowNote: String?
    /// "Nothing running or waiting." only when the loaded run and chat state is idle.
    var idleLine: String?
    /// Header facts (fixed bar outside the document).
    var showStopAll: Bool
    var showAllowAgain: Bool
    /// nil = the runner state is unknown; the header then draws no runner sentence.
    var runnerLine: String?

    static let rowCap = 8
    static let staleCLINote = "Update the commandem CLI to see health here."
    static let notReadNote = "Health has not been read yet."

    static func section(_ id: BridgeSectionID, in plan: BridgePlan) -> BridgeSectionPlan? {
        plan.sections.first { $0.section == id }
    }
}

extension BridgePlan {
    /// Waiting on you is a decision queued for the owner: approval, plan,
    /// blocked and failed-run items, and only when Go's reason_kind says
    /// waiting_on_you (or the row predates reason_kind). Stalled sessions
    /// (agent_silent, stopped_mid_job) are left out until the owner settles
    /// their label (coordinator, 2026-11-19); no Swift heuristic decides it.
    private static let waitingKinds: Set<NeedsYouItem.Kind> = [.approval, .plan, .blocked, .failedRun]
    static func isWaitingOnYou(_ item: NeedsYouItem) -> Bool {
        waitingKinds.contains(item.kind) && (item.reasonKind == nil || item.reasonKind == "waiting_on_you")
    }

    /// Trouble ordering: kind rank (site, check, quota, Outpost), then oldest
    /// first, then id.
    private static func troubleRank(_ kind: BridgeRow.Kind) -> Int {
        switch kind {
        case .troubleSite: return 0
        case .troubleCheck: return 1
        case .troubleQuota: return 2
        default: return 3
        }
    }

    static func plan(input: BridgeInput, scope: BridgeScope) -> BridgePlan {
        let project = scope.project
        func inScope(_ p: String?) -> Bool { project == nil || p == project }
        var sections: [BridgeSectionPlan] = []

        // 1. Waiting on you: needs-you items of the run-shaped kinds. Counts come
        // from the same list NeedsYouSummary reads, filtered, never recounted.
        let runByID = Dictionary(input.runs.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        var waiting: [BridgeRow] = []
        // Squadron membership: a run a live member owns is shown under its squadron only.
        // The standing staff board has its own Bridge card; it is not an ordinary squadron.
        let scopedSquadrons = (input.squadrons ?? []).filter { inScope($0.project) && $0.open != false && $0.standing != true }
        let ownerOf = SquadronBridge.ownedRuns(scopedSquadrons, runs: input.runs)
        let squadronTitles = Dictionary(scopedSquadrons.map { ($0.id, $0.title) }, uniquingKeysWith: { a, _ in a })
        let summaryByID = Dictionary((input.signals ?? []).map { ($0.id, $0.summary) }, uniquingKeysWith: { a, _ in a })
        func linked(_ row: BridgeRow) -> BridgeRow {
            guard let id = row.forSignal, !id.isEmpty else { return row }
            var r = row
            r.forSummary = summaryByID[id]
            return r
        }
        for item in input.needsYou where isWaitingOnYou(item) && inScope(item.project) {
            var row = linked(waitingRow(item, run: runByID[item.ref ?? item.id], signals: input.signals ?? []))
            row.ageLabel = item.age
            if let sid = ownerOf[item.ref ?? item.id] { row.squadronTitle = squadronTitles[sid] }
            waiting.append(row)
        }
        if !waiting.isEmpty {
            sections.append(capped(.waiting, waiting))
        }

        // 2. Trouble: Go tier 1 only.
        let health = healthState(input)
        var trouble: [(BridgeRow, String)] = []
        if health == .tiered, let signals = input.signals {
            for s in signals where s.tier == 1 && inScope(s.project) {
                if let row = troubleRow(s) { trouble.append((row, s.observedAt)) }
            }
        }
        if !trouble.isEmpty {
            let ordered = trouble.sorted {
                let (a, b) = ($0.0, $1.0)
                if troubleRank(a.kind) != troubleRank(b.kind) { return troubleRank(a.kind) < troubleRank(b.kind) }
                if $0.1 != $1.1 { return $0.1 < $1.1 }   // RFC3339 stamps sort as text
                return a.id < b.id
            }.map { $0.0 }
            sections.append(capped(.trouble, ordered))
        }

        // 3. Running, 4. Queued. Started order for running, queue order for queued.
        let scoped = input.runs.filter { inScope($0.project) }
        let running = scoped.filter(\.isInFlight).sorted { ($0.started_at ?? "") < ($1.started_at ?? "") }
        let queued = scoped.filter { $0.phase == "queued" }
        let unfolded = running.filter { ownerOf[$0.run_id] == nil }
        let foldedRunning = running.count - unfolded.count
        if !unfolded.isEmpty || foldedRunning > 0 {
            var section = capped(.running, unfolded.map { linked(runRow($0, kind: .running)) })
            if foldedRunning > 0 {
                section.line = foldedRunning == 1 ? "1 run in a squadron, shown under Squadrons" : "\(foldedRunning) runs in squadrons, shown under Squadrons"
            }
            sections.append(section)
        }
        let queuedRows = queued.filter { ownerOf[$0.run_id] == nil }
        if !queuedRows.isEmpty { sections.append(capped(.queued, queuedRows.map { linked(runRow($0, kind: .queued)) })) }

        // 5. Squadrons. Source is `squadron ls --json`; the legacy count only
        // stands in while that was not read.
        if input.squadrons != nil {
            // A refresh that failed keeps the last rows and names the failure.
            let staleNote = input.squadronsFailure.map { "Squadrons: showing the last list (could not refresh: \($0))" }
            if !scopedSquadrons.isEmpty {
                let names = AgentNameIndex(rows: input.profiles)
                let built = scopedSquadrons.map { squadronPlan($0, runs: input.runs, stopWithoutAsking: input.squadronStopWithoutAsking, names: names) }
                var section = BridgeSectionPlan(section: .squadrons, squadrons: built)
                section.total = built.count
                section.line = staleNote
                sections.append(section)
            } else if let staleNote {
                sections.append(BridgeSectionPlan(section: .squadrons, line: staleNote, unread: true))
            } else if project != nil {
                sections.append(BridgeSectionPlan(section: .squadrons, line: "No squadron is running."))
            }
        } else if let why = input.squadronsFailure {
            // A failed read is named in place; never a quiet or absent section.
            sections.append(BridgeSectionPlan(section: .squadrons, line: "Squadrons: could not read the list (\(why))", unread: true))
        } else if project == nil, let n = input.activeSquadrons, n > 0 {
            sections.append(BridgeSectionPlan(section: .squadrons,
                                              rows: [BridgeRow(id: "squadrons", kind: .squadron, project: "",
                                                               headline: n == 1 ? "1 squadron under way" : "\(n) squadrons under way")],
                                              total: 1))
        }

        // 6. To review: one line, never absent.
        sections.append(BridgeSectionPlan(section: .toReview, line: finishedLine(input.finished, project: project)))

        // 7-10: health lines, only when the CLI gave tiers.
        if health == .tiered, let signals = input.signals {
            if project == nil, let q = quotaLine(signals) {
                sections.append(BridgeSectionPlan(section: .quota, line: q))
            }
            if let s = sitesLine(signals, project: project) {
                sections.append(BridgeSectionPlan(section: .sites, line: s))
            }
            if project != nil {
                switch input.checks {
                case .noCommand: break
                case .unknown: sections.append(BridgeSectionPlan(section: .checks, line: "Checks: unknown (no result recorded)"))
                case .results(let passing, let failing):
                    // A failing check is a Trouble row, not a line here.
                    if failing == 0 {
                        sections.append(BridgeSectionPlan(section: .checks, line: "Checks: \(passing) passing"))
                    }
                }
            }
            if let h = hygieneLine(signals, project: project) {
                sections.append(BridgeSectionPlan(section: .hygiene, line: h))
            }
        }
        for (name, reason) in input.sourceErrors.sorted(by: { $0.key < $1.key }) {
            // A failed source is named in place, never rendered as an empty section.
            let id: BridgeSectionID = name == "services" || name == "monitor" ? .sites : (name == "providers" ? .quota : .hygiene)
            if let i = sections.firstIndex(where: { $0.section == id }) {
                sections[i].line = "\(id.title): could not read \(name) (\(reason))"
            } else {
                sections.append(BridgeSectionPlan(section: id, line: "\(id.title): could not read \(name) (\(reason))"))
            }
        }
        sections.sort { order($0.section) < order($1.section) }

        let hasWaiting = sections.contains { $0.section == .waiting }
        let runsEmpty = !sections.contains { [.waiting, .running, .queued].contains($0.section) || ($0.section == .squadrons && !$0.squadrons.isEmpty) }
        let hasLiveFleetWork = input.fleet?.contains {
            $0.waitingChat || $0.snapshotAgentRunning || !$0.activeChatAgents.isEmpty
        } == true
        let note: String?
        switch health {
        case .notRead: note = notReadNote
        case .staleCLI: note = staleCLINote
        case .tiered: note = nil
        }
        return BridgePlan(
            sections: sections,
            healthNote: note,
            windowNote: hasWaiting ? NeedsYouSummary.windowNote : nil,
            idleLine: runsEmpty && !hasLiveFleetWork && input.runsState.isOK && input.needsYouPhase == .ok
                && input.squadronsFailure == nil
                ? "Nothing running or waiting." : nil,
            showStopAll: !running.isEmpty || !queued.isEmpty || input.runnerUp == true,
            showAllowAgain: input.stopInForce == true,
            runnerLine: runnerLine(input.runnerUp))
    }

    // MARK: pieces

    private enum Health { case notRead, staleCLI, tiered }
    private static func healthState(_ input: BridgeInput) -> Health {
        guard input.signals != nil else { return .notRead }
        return input.bridgeSchema == nil ? .staleCLI : .tiered
    }

    private static func order(_ id: BridgeSectionID) -> Int {
        BridgeSectionID.allCases.firstIndex(of: id) ?? 99
    }

    private static func capped(_ id: BridgeSectionID, _ rows: [BridgeRow]) -> BridgeSectionPlan {
        BridgeSectionPlan(section: id, rows: rows, total: rows.count)
    }

    static func squadronPlan(_ sq: SquadronJSON, runs: [AgentRunJSON], stopWithoutAsking: Bool,
                             names: AgentNameIndex = .empty) -> BridgeSquadron {
        let byID = Dictionary(runs.map { ($0.run_id, $0) }, uniquingKeysWith: { a, _ in a })
        var members: [BridgeSquadronMember] = []
        for m in sq.members where m.dismissed != true {
            var run: AgentRunJSON?
            if let rid = m.run_id, !rid.isEmpty { run = byID[rid] }
            if run == nil {
                let branches = Set([m.branch, m.git_branch].compactMap { $0 }.filter { !$0.isEmpty })
                run = runs.first { branches.contains($0.worktree_branch ?? "") }
            }
            let target = "\(sq.id)/\(m.id)"
            var actions: [BridgeAction] = []
            if [m.session_id, m.chat_address].contains(where: { $0?.isEmpty == false }) {
                actions.append(BridgeAction(verb: .openSquadronChat, targetID: target, label: "Open chat"))
            }
            if m.workbench_dir?.isEmpty == false {
                actions.append(BridgeAction(verb: .openSquadronWorkbench, targetID: target, label: "Open workbench"))
            }
            let live = m.isLive && m.statusVocab != .done && m.statusVocab != .stopped
            if live {
                // Per member: no confirmation. The CLI sends a stop note for an
                // in-process lane and stops a recorded pid tree otherwise.
                actions.append(BridgeAction(verb: .stopMember, targetID: target,
                                            label: m.stop_mode == "note" ? "Ask to stop" : "Stop"))
            }
            var entry = BridgeSquadronMember(member: m, run: run, actions: actions)
            if let profile = names.member(m.id) {
                entry.displayName = AgentNameIndex.label(name: profile.name, handle: m.id)
                entry.tagHelp = profile.hoverText
            }
            members.append(entry)
        }
        var out = BridgeSquadron(id: sq.id, title: sq.title, project: sq.project, missionRef: sq.mission_ref,
                                 coordinator: sq.effectiveCoordinator, createdAt: sq.created_at, summary: sq.summary ?? SquadronSummaryJSON(),
                                 overlaps: sq.overlaps ?? [], coordinatorSilent: sq.coordinator_silent, members: members)
        out.overlapFiles = sq.overlap_files
        out.landingOrder = sq.landing_order
        out.queue = sq.queue
        out.plannedTasks = sq.planned_tasks
        if !sq.planned_tasks.isEmpty, sq.queue?.finished_at == nil, sq.finished_at == nil, sq.open != false {
            let acceptingClaims = sq.queue?.enabled == true && sq.queue?.paused_at == nil
            let label = acceptingClaims ? "Pause queue" : (sq.queue == nil ? "Start queue" : "Resume queue")
            out.queueAction = BridgeAction(verb: acceptingClaims ? .pauseSquadronQueue : .resumeSquadronQueue,
                                           targetID: sq.id, label: label)
        }
        if members.contains(where: { $0.actions.contains { $0.verb == .stopMember } }) {
            let hasProcess = members.contains { $0.member.isLive && $0.member.stop_mode == "pid" }
            let label = hasProcess ? "Stop whole squadron" : "Ask all to stop"
            out.stopAll = BridgeAction(verb: .stopSquadron, targetID: sq.id, label: label,
                                       confirm: SquadronStopCommand.needsConfirmation(stopWithoutAsking: stopWithoutAsking))
        }
        return out
    }

    private static func runnerLine(_ up: Bool?) -> String? {
        switch up {
        case .some(true): return "Runner: running"
        case .some(false): return "Runner: not running"
        case .none: return nil
        }
    }

    private static func waitingRow(_ item: NeedsYouItem, run: AgentRunJSON?, signals: [CommandemMonitor.Signal]) -> BridgeRow {
        let target = item.ref ?? item.id
        let open = BridgeAction(verb: .open, targetID: item.project, label: "Open")
        if let id = item.privacyRecoveryID {
            return BridgeRow(id: item.id, kind: .waitingBlocked, project: item.project, headline: item.reason,
                actions: [BridgeAction(verb: .reviewPrivacyRecovery, targetID: id, label: "Review")])
        }
        switch item.kind {
        case .approval:
            // The decision stays in the Inbox approval record (the one owner
            // path); the card shows what would run and hands off to it.
            return BridgeRow(id: item.id, kind: .waitingTool, project: item.project, headline: item.reason,
                             detail: item.preview ?? "", stamp: nil, actions: [
                                BridgeAction(verb: .reviewApproval, targetID: target, label: "Review in Inbox"),
                                open,
                             ])
        case .plan:
            if run?.phase == AgentPhase.awaitingContextReview.rawValue {
                return BridgeRow(id: item.id, kind: .waitingContext, project: item.project, headline: run?.task ?? item.reason,
                                 forSignal: run?.origin_signal, phase: run?.phase, actions: [
                                    BridgeAction(verb: .taskOnly, targetID: target, label: "Task only", confirm: true),
                                    BridgeAction(verb: .reviewedMatrix, targetID: target, label: "Transfer reviewed", confirm: true),
                                    BridgeAction(verb: .cancelContext, targetID: target, label: "Cancel"),
                                    open])
            }
            return BridgeRow(id: item.id, kind: .waitingPlan, project: item.project, headline: run?.task ?? item.reason,
                             detail: run == nil ? "" : item.reason, forSignal: run?.origin_signal, node: run?.node,
                             actions: [
                                BridgeAction(verb: .approve, targetID: target, label: "Approve", confirm: true),
                                BridgeAction(verb: .debrief, targetID: target, label: "Debrief"),
                                BridgeAction(verb: .stop, targetID: target, label: "Stop", confirm: true),
                                open])
        case .failedRun:
            return BridgeRow(id: item.id, kind: .waitingFailed, project: item.project, headline: run?.task ?? item.reason,
                             detail: run == nil ? "" : item.reason, forSignal: run?.origin_signal, node: run?.node,
                             actions: [
                                BridgeAction(verb: .debrief, targetID: target, label: "Debrief"),
                                BridgeAction(verb: .retry, targetID: target, label: "Retry"),
                                BridgeAction(verb: .retryOtherAccount, targetID: target, label: "Retry on another account")])
        case .stalled:
            return BridgeRow(id: item.id, kind: .waitingStalled, project: item.project, headline: item.reason,
                             actions: [open, BridgeAction(verb: .nudge, targetID: item.project, label: "Nudge", confirm: true)])
        default:
            return BridgeRow(id: item.id, kind: .waitingBlocked, project: item.project, headline: item.reason, actions: [open])
        }
    }

    private static func troubleRow(_ s: CommandemMonitor.Signal) -> BridgeRow? {
        let kind: BridgeRow.Kind
        var actions: [BridgeAction] = []
        let project = s.project ?? ""
        switch s.kind {
        case "service":
            kind = .troubleSite
            actions = [BridgeAction(verb: .checkNow, targetID: project, label: "Check now")]
        case "attention":
            kind = .troubleCheck
            actions = [BridgeAction(verb: .runCheck, targetID: project, label: "Run check again"),
                       BridgeAction(verb: .open, targetID: project, label: "Open in chat")]
        case "capacity", "quota":
            kind = .troubleQuota
        case "node":
            kind = .troubleOutpost
            actions = [BridgeAction(verb: .showError, targetID: s.id, label: "Show last error")]
        default:
            return nil
        }
        let fix = s.fix
        switch fix?.state {
        case "staged"?:
            actions.append(BridgeAction(verb: .goTo, targetID: fix?.runID ?? s.id, label: "Go to it"))
        case "running"?:
            actions.append(BridgeAction(verb: .stop, targetID: fix?.runID ?? s.id, label: "Stop", confirm: true))
        case "failed"?:
            actions.append(BridgeAction(verb: .debrief, targetID: fix?.runID ?? s.id, label: "Debrief"))
            actions.append(BridgeAction(verb: .retry, targetID: fix?.runID ?? s.id, label: "Try again"))
        case "resolved"?:
            return nil            // the row leaves Trouble; the run is in Review
        default:
            // "none", "unconfirmed" or no fix object: no fix action. "Fix with an
            // agent" returns with spec slice 7 (a verified, gated enqueue); a
            // button that cannot work yet is a defect, so it is not offered.
            break
        }
        return BridgeRow(id: s.id, kind: kind, project: project, headline: s.summary, detail: s.evidence,
                         stamp: s.observedAt, fixState: fix?.state, actions: actions)
    }

    private static func runRow(_ r: AgentRunJSON, kind: BridgeRow.Kind) -> BridgeRow {
        var row = BridgeRow(id: r.id, kind: kind, project: r.project, headline: r.task,
                  detail: r.live ?? "",
                  // A queued run carries Go's zero time, not an absent field: startedDate guards it.
                  stamp: r.startedDate == nil ? nil : r.started_at, forSignal: r.origin_signal, node: r.node, phase: r.phase,
                  actions: [BridgeAction(verb: .open, targetID: r.project, label: "Open"),
                            BridgeAction(verb: .stop, targetID: r.run_id, label: "Stop", confirm: true)])
        row.agent = r.agent
        row.model = r.model
        row.account = r.account
        return row
    }

    private static func finishedLine(_ f: BridgeFinished?, project: String?) -> String {
        guard let f else { return "To review: not read yet. Open Review." }
        if let project, f.project != project { return "To review: open Review for \(project)." }
        guard let count = f.count else { return "To review: unknown. Open Review." }
        var parts = ["\(count) finished"]
        if let since = f.since, !since.isEmpty { parts[0] += " since \(since)" }
        parts.append(f.failed.map { "\($0) failed" } ?? "failed unknown")
        parts.append(f.withBranch.map { "\($0) left a branch" } ?? "branches unknown")
        return "To review: " + parts.joined(separator: ", ")
    }

    private static func quotaLine(_ signals: [CommandemMonitor.Signal]) -> String? {
        let q = signals.filter { ($0.kind == "capacity" || $0.kind == "quota") && $0.state != "unknown" && $0.usedPct != nil }
        guard !q.isEmpty else { return nil }
        let parts = q.sorted { ($0.provider ?? $0.id) < ($1.provider ?? $1.id) }.map {
            "\(ChatAgentPrefs.label($0.provider ?? "provider")) \(Int(($0.usedPct ?? 0).rounded()))% used"
        }
        return "Quota: " + parts.joined(separator: ", ")
    }

    private static func sitesLine(_ signals: [CommandemMonitor.Signal], project: String?) -> String? {
        let sites = signals.filter { $0.kind == "service" && (project == nil || $0.project == project) }
        guard !sites.isEmpty else { return nil }
        let up = sites.filter { $0.state == "up" || $0.state == "ok" }.count
        return "Sites: \(up) of \(sites.count) up"
    }

    private static func hygieneLine(_ signals: [CommandemMonitor.Signal], project: String?) -> String? {
        let findings = signals.filter {
            $0.kind == "project-health" && ($0.severity == "warning" || $0.severity == "critical")
                && (project == nil || $0.project == project)
        }
        guard !findings.isEmpty else { return nil }
        if project != nil { return "Project hygiene: this project has findings" }
        let projects = Set(findings.compactMap(\.project)).count
        return "Project hygiene: \(projects) \(projects == 1 ? "project has" : "projects have") findings"
    }
}
