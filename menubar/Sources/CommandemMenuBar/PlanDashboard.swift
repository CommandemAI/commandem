import Foundation

/// The Plan dashboard strip (Fable's spec, 2026-11-19): six tiles, a five-cell
/// stage strip and up to three "Needs a decision" cards above the Missions
/// document. Pure: every number comes from the board cards Plan already holds
/// (`roadmap --board --json`, which carries `step`) plus `plan --json`'s
/// Active now rows and last-run times. No I/O and no model output.
///
/// Strictness, so a tile never lies:
/// - a card with no `step` is "not graded" and joins no step bucket;
/// - a `legacy` Mission is excluded from the proof denominator (no evidence
///   was ever expected of it);
/// - only `trust_state == "verified"` counts as verified. A nil state (a CLI
///   older than 2026-11-13) is never verified, whatever the coarse `trust`.
///
/// "Land" means a commit carrying the Mission's durable id in a `Mission:`
/// trailer is on the project's checked-out branch (internal/missionstep
/// land.go: `git log <HEAD branch>`, main when detached). It does not mean
/// the work is complete, which is why an open, landed Mission is a decision.
enum PlanDashboard {
    enum Scope: Equatable {
        case fleet
        case project(String)
    }

    enum Bucket: String, CaseIterable, Hashable {
        case inNow, atRisk, late, landedOpen, nowNoWork, doneProof, checkFailed, checksReady
    }

    /// What a tile or stage click narrows the Missions document to.
    enum Filter: Hashable {
        case tile(Bucket)
        case stage(MissionStepVocab)
    }

    enum Tone: Equatable { case neutral, warn, bad, good }

    struct Tile: Equatable, Identifiable {
        let id: Bucket
        let label: String
        let value: String
        let support: String
        let help: String
        let systemImage: String
        var tone: Tone = .neutral
        /// Zero or unknown: drawn dim, never hidden.
        var quiet: Bool = false
    }

    /// The one adapter from a Plan tile to the shared dashboard tile model.
    /// Tone maps warn to needs-you and bad to failed; `quiet` becomes
    /// `unknown` (the shared card dims it) with a neutral surface; `support`
    /// is the detail line and `help` the tooltip.
    static func overviewTile(_ t: Tile) -> OverviewTile {
        let tone: HomeTone
        switch t.tone {
        case .neutral: tone = .neutral
        case .warn: tone = .needsYou
        case .bad: tone = .failed
        case .good: tone = .good
        }
        return OverviewTile(id: t.id.rawValue, label: t.label, value: t.value,
                            detail: t.support.isEmpty ? nil : t.support, systemImage: t.systemImage,
                            tone: t.quiet ? .neutral : tone, unknown: t.quiet, help: t.help)
    }

    struct Stage: Equatable, Identifiable {
        let step: MissionStepVocab
        let count: Int
        var id: String { step.rawValue }
        var label: String { PlanDashboard.stepWord(step) }
    }

    enum Reason: Equatable { case landedOpen, nowNoWork }

    struct Card: Equatable, Identifiable {
        /// The board card id (`project<TAB>id-or-index`).
        let id: String
        let project: String
        let index: Int
        let title: String
        let reason: Reason
        let stepWord: String
        let trustLabel: String
        let knownBy: String
        let tasks: String?
        let landedSHA: String?
        let lastRun: String?
    }

    struct Summary: Equatable {
        var tiles: [Tile] = []
        var stages: [Stage] = []
        var cards: [Card] = []
        /// Decision candidates beyond `cards`.
        var moreCards = 0
        var deadlines = PlanDeadline.Counts()
        var graded = 0
        var ungraded = 0
        /// Open Missions with no recorded step: counted in no stage cell.
        var openUngraded = 0
        static let empty = Summary()
    }

    static let titleCap = 160
    static let knownByCap = 200
    static let cardCap = 6

    // MARK: Bucket predicates (shared by the counts and the document filter)

    static func trustState(_ c: CommandemRoadmapBoard.Mission) -> MissionTrustStateVocab? {
        guard let step = c.step, let raw = step.trust_state else { return nil }
        return MissionTrustStateVocab.from(raw)
    }

    static func step(_ c: CommandemRoadmapBoard.Mission) -> MissionStepVocab? {
        c.step.flatMap { MissionStepVocab(rawValue: $0.step) }
    }

    static func isVerified(_ c: CommandemRoadmapBoard.Mission) -> Bool {
        trustState(c) == .verified
    }

    static func isLegacy(_ c: CommandemRoadmapBoard.Mission) -> Bool {
        trustState(c) == .legacy
    }

    static func matches(_ filter: Filter, _ c: CommandemRoadmapBoard.Mission, now: Date = Date()) -> Bool {
        switch filter {
        case .stage(let s):
            return c.status != "done" && step(c) == s
        case .tile(let b):
            switch b {
            case .inNow: return c.status == "now"
            case .landedOpen:
                return c.status != "done" && (step(c) == .land || step(c) == .done)
            case .nowNoWork: return c.status == "now" && step(c) == .shape
            case .doneProof: return c.status == "done" && c.step != nil && !isLegacy(c)
            case .checkFailed:
                let trust = c.step.flatMap { MissionTrustVocab(rawValue: $0.trust) }
                return trust == .failed || trust == .integrityWarning || c.gateReadiness == GateReadinessVocab.failed.rawValue
            case .checksReady: return c.gateReadiness == GateReadinessVocab.preflighted.rawValue
            case .atRisk: return PlanDeadline.state(c, now: now) == .atRisk
            case .late: return PlanDeadline.state(c, now: now) == .late
            }
        }
    }

    static func filterLabel(_ filter: Filter) -> String {
        switch filter {
        case .stage(let s): return "Open at " + stepWord(s)
        case .tile(let b): return tileLabel(b)
        }
    }

    static func tileLabel(_ b: Bucket) -> String {
        switch b {
        case .inNow: return "In Now"
        case .landedOpen: return "Landed, still open"
        case .nowNoWork: return "In Now, no work yet"
        case .doneProof: return "Done with proof"
        case .checkFailed: return "Check failed"
        case .checksReady: return "Checks ready"
        case .atRisk: return "At risk"
        case .late: return "Late"
        }
    }

    static func stepWord(_ s: MissionStepVocab) -> String {
        switch s {
        case .shape: return "Shape"
        case .build: return "Build"
        case .verify: return "Verify"
        case .land: return "Land"
        case .done: return "Done"
        }
    }

    /// The cards a scope covers: every card in the fleet, one project's in
    /// project scope. Independent of the scope rail, Show Done and search, so
    /// the tiles always describe the whole scope.
    static func scoped(_ cards: [CommandemRoadmapBoard.Mission], scope: Scope) -> [CommandemRoadmapBoard.Mission] {
        switch scope {
        case .fleet: return cards
        case .project(let p): return cards.filter { $0.project == p }
        }
    }

    // MARK: Derive

    static func derive(cards all: [CommandemRoadmapBoard.Mission],
                       activeNow: [ActiveNowItem],
                       missionLastRun: [String: String] = [:],
                       scope: Scope, now clock: Date = Date()) -> Summary {
        let cards = scoped(all, scope: scope)
        var s = Summary()
        s.graded = cards.filter { $0.step != nil }.count
        s.ungraded = cards.count - s.graded
        let noSteps = s.graded == 0

        // In Now
        let now = cards.filter { matches(.tile(.inNow), $0) }
        let activeRefs = Set(activeNow.map(\.id))
        let withAgent = now.filter { activeRefs.contains($0.ref) }.count
        var inNowTone = Tone.neutral
        var inNowHelp = "Missions with status Now. \(withAgent) of them have an agent running, queued or waiting."
        if case .project = scope, now.count > RoadmapPulse.wipSoftLimit {
            inNowTone = .warn
            inNowHelp += " More than \(RoadmapPulse.wipSoftLimit) in Now at once usually means work is spread thin."
        }
        s.tiles.append(Tile(id: .inNow, label: tileLabel(.inNow), value: n(now.count),
                            support: "\(n(withAgent)) with an agent", help: inNowHelp,
                            systemImage: "bolt.circle", tone: inNowTone, quiet: now.isEmpty))

        // Deadlines: PlanDeadline decides the state (own due, else the
        // Campaign's; only trust_state verified counts as checked).
        let deadlines = PlanDeadline.counts(cards, now: clock)
        s.deadlines = deadlines
        s.tiles.append(Tile(id: .atRisk, label: tileLabel(.atRisk), value: n(deadlines.atRisk),
            support: "Due within \(PlanDeadline.defaultRiskDays) days",
            help: "Missions whose deadline (their own due date, else their Campaign's) is \(PlanDeadline.defaultRiskDays) days away or closer and that are not yet landed and checked. Only a verified check counts. \(deadlines.withDeadline) Missions here have a deadline.",
            systemImage: "flag", tone: deadlines.atRisk > 0 ? .warn : .neutral, quiet: deadlines.atRisk == 0))
        s.tiles.append(Tile(id: .late, label: tileLabel(.late), value: n(deadlines.late),
            support: "Past due, not done",
            help: "Missions whose deadline has passed and that are not landed and checked. Only a verified check counts, so a Mission marked done without a check still reads late. \(deadlines.doneLate) finished after their deadline.",
            systemImage: "flag.slash", tone: deadlines.late > 0 ? .bad : .neutral, quiet: deadlines.late == 0))

        // Landed, still open
        let landed = cards.filter { matches(.tile(.landedOpen), $0) }
        s.tiles.append(stepTile(.landedOpen, count: landed.count, noSteps: noSteps,
            support: "Not marked done yet",
            help: "Open Missions with a commit naming them in a Mission: trailer on the project's checked-out branch. A commit can be part of the work, so mark one done only when it is finished.",
            systemImage: "arrow.down.to.line.circle", tone: landed.isEmpty ? .neutral : .warn))

        // In Now, no work recorded
        let idle = cards.filter { matches(.tile(.nowNoWork), $0) }
        s.tiles.append(stepTile(.nowNoWork, count: idle.count, noSteps: noSteps,
            support: "No run or commit yet",
            help: "Missions in Now whose recorded step is Shape: no linked run, receipt, lane or commit names them yet.",
            systemImage: "pause.circle", tone: idle.isEmpty ? .neutral : .warn))

        // Done with proof
        let doneGraded = cards.filter { $0.status == "done" && $0.step != nil }
        let legacy = doneGraded.filter(isLegacy).count
        let denominator = doneGraded.count - legacy
        let verified = doneGraded.filter(isVerified).count
        let claimedOnly = doneGraded.filter {
            let t = trustState($0); return t == .claimed || t == .declaredDone
        }.count
        let ungradedDone = cards.filter { $0.status == "done" && $0.step == nil }.count
        if noSteps {
            s.tiles.append(unknownTile(.doneProof, systemImage: "checkmark.seal"))
        } else {
            s.tiles.append(Tile(id: .doneProof, label: tileLabel(.doneProof),
                value: "\(n(verified)) of \(n(denominator))",
                support: "\(n(claimedOnly)) claimed · \(n(legacy)) older",
                help: "Verified means a check failed on the unchanged base and passed on the work. "
                    + "\(verified) verified of \(denominator) done Missions that could carry evidence. "
                    + "\(claimedOnly) are claimed only (a commit or a status, no check). "
                    + "\(legacy) older Missions predate commit trailers, so no evidence is expected and they are left out. "
                    + "\(ungradedDone) done Missions are not graded and are left out.",
                systemImage: "checkmark.seal",
                tone: denominator > 0 && verified == denominator ? .good : .neutral,
                quiet: denominator == 0))
        }

        // Check failed
        let failed = cards.filter { matches(.tile(.checkFailed), $0) }.count
        s.tiles.append(Tile(id: .checkFailed, label: tileLabel(.checkFailed), value: n(failed),
            support: failed == 0 ? "Nothing failed" : "Failed or tampered",
            help: "Missions whose check failed or showed an integrity warning, or whose gate reads failed.",
            systemImage: "xmark.octagon", tone: failed > 0 ? .bad : .neutral, quiet: failed == 0))

        // Checks ready
        let ready = cards.filter { matches(.tile(.checksReady), $0) }.count
        let stale = cards.filter { $0.gateReadiness == GateReadinessVocab.stale.rawValue }.count
        s.tiles.append(Tile(id: .checksReady, label: tileLabel(.checksReady), value: n(ready),
            support: "\(n(stale)) out of date",
            help: "Missions with a reviewed, preflighted check ready to run. \(stale) checks are out of date and need a new preflight.",
            systemImage: "checklist", tone: .neutral, quiet: ready == 0))

        // Stage strip: open Missions per recorded step. Ungraded cards join none.
        let open = cards.filter { $0.status != "done" }
        s.stages = MissionStepVocab.allCases.map { step in
            Stage(step: step, count: open.filter { matches(.stage(step), $0) }.count)
        }
        s.openUngraded = open.filter { step($0) == nil }.count

        // Needs a decision: landed-still-open first, then In-Now-no-work;
        // most recent run first, then project, then index.
        func ordered(_ xs: [CommandemRoadmapBoard.Mission]) -> [CommandemRoadmapBoard.Mission] {
            xs.sorted { a, b in
                let ra = missionLastRun[a.ref], rb = missionLastRun[b.ref]
                if ra != rb {
                    switch (ra, rb) {
                    case let (x?, y?): return x > y
                    case (_?, nil): return true
                    default: return false
                    }
                }
                if a.project != b.project { return a.project < b.project }
                return a.index < b.index
            }
        }
        let candidates = ordered(landed).map { ($0, Reason.landedOpen) }
            + ordered(idle).map { ($0, Reason.nowNoWork) }
        s.cards = candidates.prefix(cardCap).map { card(from: $0.0, reason: $0.1, lastRun: missionLastRun[$0.0.ref]) }
        s.moreCards = max(0, candidates.count - cardCap)
        return s
    }

    /// A count with grouping ("1,350"), matching the counts row.
    static func n(_ v: Int) -> String { v.formatted(.number.grouping(.automatic)) }

    private static func stepTile(_ b: Bucket, count: Int, noSteps: Bool, support: String, help: String,
                                 systemImage: String, tone: Tone) -> Tile {
        if noSteps { return unknownTile(b, systemImage: systemImage) }
        return Tile(id: b, label: tileLabel(b), value: n(count), support: support, help: help,
                    systemImage: systemImage, tone: tone, quiet: count == 0)
    }

    private static func unknownTile(_ b: Bucket, systemImage: String) -> Tile {
        Tile(id: b, label: tileLabel(b), value: "Not graded", support: "No step data from the CLI",
             help: "No Mission here carries a recorded step, so this cannot be counted. An older CLI or the Plan fallback read omits it.",
             systemImage: systemImage, quiet: true)
    }

    static func card(from c: CommandemRoadmapBoard.Mission, reason: Reason, lastRun: String?) -> Card {
        let step = step(c).map(stepWord) ?? "Not graded"
        let label = c.step?.trust_label ?? ""
        let known = (c.step?.known_by ?? "").replacingOccurrences(of: "\n", with: " ")
        var tasks: String?
        if let total = c.tasksTotal, total > 0 { tasks = "\(c.tasksDone ?? 0) of \(total) tasks" }
        let sha = c.step?.landed_sha.flatMap { $0.isEmpty ? nil : String($0.prefix(7)) }
        return Card(id: c.id, project: c.project, index: c.index,
                    title: String(c.title.prefix(titleCap)), reason: reason,
                    stepWord: step, trustLabel: label, knownBy: String(known.prefix(knownByCap)),
                    tasks: tasks, landedSHA: sha, lastRun: lastRun)
    }

    /// The one line the card row becomes when nothing waits on a decision.
    static let emptyCardsLine = "Nothing landed is waiting to be marked done."
}
