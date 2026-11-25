import Foundation

// BridgeDashboard: the pure layout behind the Bridge dashboard (Mission
// m-fd46e6ce, "Bridge absorbs Home: one dashboard screen"). Trigger: the owner
// asked for the default Bridge to read as a dashboard (summary tiles, one card
// per item) and then to merge Home into it. This file decides WHAT is shown
// and in which order; the views only draw it.
//
// Rules held here:
// - Counts come from data the Bridge and the old Home already load (BridgePlan
//   sections, the runs list, the receipts, the observe signals, the project
//   snapshot and the roadmap board). Nothing is tracked anew.
// - Unknown is never zero: a source that failed or was not read gives a nil
//   count ("Unknown"), and a partial read gives "at least N".
// - Cards are capped per section (cardCap); the full list is the existing
//   one-document view (BridgeDoc) behind "Show all", so the scrolled region
//   never composes a long stack of rows.

/// A count that may be unknown (nil) or a lower bound (partial).
struct BridgeCount: Equatable {
    var value: Int?
    var partial = false
    var isLoading = false

    static let loading = BridgeCount(value: nil, isLoading: true)
    static let unknown = BridgeCount(value: nil)
    static func exact(_ n: Int) -> BridgeCount { BridgeCount(value: n) }

    var display: String {
        guard let value else { return "Unknown" }
        return partial ? "\(value)+" : "\(value)"
    }
}

struct BridgeUsageMeter: Equatable, Identifiable {
    let id: String
    let label: String
    /// 0...100, as Go reported it.
    let usedPct: Double
}

struct BridgeTileCounts: Equatable {
    var waiting: BridgeCount
    var running: BridgeCount
    var queued: BridgeCount
    /// nil = the receipts were not read.
    var failedLastDay: Int?
    var usage: [BridgeUsageMeter]
}

/// One finished run on the Debrief timeline.
struct BridgeFinishedRun: Equatable, Identifiable {
    let id: String
    let project: String
    let task: String
    /// The receipt's displayed outcome (Go's trust label for runs that ended as done).
    let outcome: String
    let failed: Bool
    let finishedAt: String
    let who: String
}

/// Where a tile click scrolls to.
enum BridgeAnchor: String, Equatable {
    case waiting, running, queued, debrief
    var id: String { "bridge.anchor." + rawValue }
}

/// The Debrief card: recent finishes, or the failed set the Failed tile counts.
struct BridgeDebrief: Equatable {
    var failedOnly: Bool
    var runs: [BridgeFinishedRun]
    /// Total in the set (the tile's count when failedOnly); nil otherwise.
    var total: Int?
}

enum BridgeDashItem: Equatable, Identifiable {
    case note(String)
    case header(BridgeSectionID, count: Int, line: String?)
    case row(BridgeRow)
    case squadron(BridgeSquadron)
    /// "Show all N": opens the one-document view of the section.
    case more(BridgeSectionID, hidden: Int)
    case fleet(BridgeFleetSelection)
    case debrief(BridgeDebrief)
    case quiet([String])

    var id: String {
        switch self {
        case .note(let t): return "note:" + t
        case .header(let s, _, _): return "header:" + s.rawValue
        case .row(let r): return "row:\(r.kind.rawValue):" + r.id
        case .squadron(let s): return "squadron:" + s.id
        case .more(let s, _): return "more:" + s.rawValue
        case .fleet: return "fleet"
        case .debrief: return "debrief"
        case .quiet: return "quiet"
        }
    }

    /// The anchor a tile scrolls to, when this item starts that section.
    var anchor: BridgeAnchor? {
        switch self {
        case .header(.waiting, _, _): return .waiting
        case .header(.running, _, _): return .running
        case .header(.queued, _, _): return .queued
        case .debrief: return .debrief
        default: return nil
        }
    }
}

/// One derived screen, built once per input change (BridgeDashboardCache).
struct BridgeDerived: Equatable {
    var plan: BridgePlan
    var counts: BridgeTileCounts
    var items: [BridgeDashItem]
}

enum BridgeDashboard {
    /// Cards per section before "Show all" opens the document.
    static let cardCap = 6
    static let squadronCap = 4
    static let debriefShown = 6

    static func derive(input: BridgeInput, scope: BridgeScope, debriefFailedOnly: Bool, now: Date = Date()) -> BridgeDerived {
        let plan = BridgePlan.plan(input: input, scope: scope)
        let counts = counts(plan: plan, input: input, scope: scope)
        return BridgeDerived(plan: plan, counts: counts,
                             items: items(plan: plan, input: input, scope: scope, counts: counts,
                                          debriefFailedOnly: debriefFailedOnly, now: now))
    }

    // MARK: counts

    static func counts(plan: BridgePlan, input: BridgeInput, scope: BridgeScope) -> BridgeTileCounts {
        let project = scope.project
        let runs = input.runs.filter { project == nil || $0.project == project }
        let waitingN = BridgePlan.section(.waiting, in: plan)?.total ?? 0
        let waiting: BridgeCount
        switch input.needsYouPhase {
        case .loading: waiting = .loading
        case .failed: waiting = waitingN > 0 ? BridgeCount(value: waitingN, partial: true) : .unknown
        case .ok: waiting = .exact(waitingN)
        }
        let runsKnown = input.runsState.isOK
        var failed: Int?
        if let f = input.finished {
            if let project { failed = f.failedLastDay == nil ? nil : (f.failedLastDayByProject[project] ?? 0) }
            else { failed = f.failedLastDay }
        }
        return BridgeTileCounts(waiting: waiting,
                                running: runsKnown ? .exact(runs.filter(\.isInFlight).count) : .unknown,
                                queued: runsKnown ? .exact(runs.filter { $0.phase == "queued" }.count) : .unknown,
                                failedLastDay: failed,
                                usage: usage(input.signals ?? []))
    }

    /// One meter per provider account that reported a percentage. Unknown
    /// windows are left out rather than drawn as an empty meter.
    static func usage(_ signals: [CommandemMonitor.Signal]) -> [BridgeUsageMeter] {
        let q = signals.filter { ($0.kind == "capacity" || $0.kind == "quota") && $0.state != "unknown" && $0.usedPct != nil }
        return q.map { s in
            var label = ChatAgentPrefs.label(s.provider ?? "provider")
            if let a = s.account, !a.isEmpty { label += " · " + a }
            return BridgeUsageMeter(id: s.id, label: label, usedPct: min(100, max(0, s.usedPct ?? 0)))
        }
        .sorted { $0.label < $1.label }
    }

    // MARK: tiles

    static let waitingHelp = "Approvals, plans, blocked runs and failed runs that Go marks as waiting on you. "
        + "Quiet sessions are not counted here. " + NeedsYouSummary.windowNote

    private static func countTile(id: String, label: String, count: BridgeCount, icon: String, tone: HomeTone,
                                  known: (Int) -> String, help: String) -> OverviewTile {
        if count.isLoading {
            return OverviewTile(id: id, label: label, value: "Loading…", detail: nil, systemImage: icon,
                                destinationLabel: "Show", help: help)
        }
        guard let n = count.value else {
            return OverviewTile(id: id, label: label, value: "Unknown", detail: "Could not be read",
                                systemImage: icon, unknown: true, destinationLabel: "Show",
                                help: help + " The source could not be read, so the count is unknown, not zero.")
        }
        return OverviewTile(id: id, label: label, value: count.display,
                            detail: count.partial ? "At least \(n); a source failed" : known(n),
                            systemImage: icon, tone: n > 0 ? tone : .neutral, destinationLabel: "Show", help: help)
    }

    static func tiles(_ c: BridgeTileCounts) -> [OverviewTile] {
        var out: [OverviewTile] = []
        out.append(countTile(id: "waiting", label: "Waiting on you", count: c.waiting, icon: "exclamationmark.bubble.fill",
                             tone: .needsYou, known: { $0 == 0 ? "Nothing waiting" : ($0 == 1 ? "1 decision" : "\($0) decisions") },
                             help: waitingHelp))
        out.append(countTile(id: "running", label: "Running", count: c.running, icon: "waveform", tone: .neutral,
                             known: { $0 == 0 ? "No run in flight" : "Planning or executing" },
                             help: "Agent runs planning or executing now, from the run queue."))
        out.append(countTile(id: "queued", label: "Queued", count: c.queued, icon: "tray.full", tone: .neutral,
                             known: { $0 == 0 ? "Queue is empty" : "Waiting for the runner" },
                             help: "Runs waiting in the queue for the runner."))
        if let f = c.failedLastDay {
            out.append(OverviewTile(id: "failed", label: "Failed, last 24h", value: "\(f)",
                                    detail: f == 0 ? "None failed" : "Failed or stopped",
                                    systemImage: "xmark.octagon", tone: f > 0 ? .failed : .neutral,
                                    destinationLabel: "Show",
                                    help: "Runs that ended failed, stopped or rejected by their check in the last 24 hours, from the run receipts."))
        } else {
            out.append(OverviewTile(id: "failed", label: "Failed, last 24h", value: "Unknown",
                                    detail: "Receipts not read", systemImage: "xmark.octagon", unknown: true,
                                    help: "The run receipts could not be read, so the count is unknown, not zero."))
        }
        if c.usage.isEmpty {
            out.append(OverviewTile(id: "usage", label: "Usage", value: "Unknown", detail: "No account reported usage",
                                    systemImage: "gauge.with.dots.needle.50percent", unknown: true, destinationLabel: "Usage"))
        } else {
            let top = c.usage.max { $0.usedPct < $1.usedPct }!
            let n = c.usage.count
            out.append(OverviewTile(id: "usage", label: "Usage", value: "\(Int(top.usedPct.rounded()))%",
                                    detail: n == 1 ? top.label : "\(top.label), highest of \(n)",
                                    systemImage: "gauge.with.dots.needle.50percent",
                                    tone: top.usedPct >= 100 ? .failed : (top.usedPct >= 85 ? .needsYou : .neutral),
                                    destinationLabel: "Usage",
                                    help: "The value is the most used account: \(top.label).\n"
                                        + c.usage.map { "\($0.label): \(Int($0.usedPct.rounded()))% used" }.joined(separator: "\n")))
        }
        return out
    }

    /// Where a tile click goes: a section anchor, or nil (Usage opens a pane).
    static func anchor(forTile id: String) -> BridgeAnchor? {
        switch id {
        case "waiting": return .waiting
        case "running": return .running
        case "queued": return .queued
        case "failed": return .debrief
        default: return nil
        }
    }

    /// The scroll id a tile click goes to, falling back when its section is
    /// absent (no Running header when every run is in a squadron).
    static func target(forTile id: String, in items: [BridgeDashItem]) -> String? {
        guard let a = anchor(forTile: id) else { return nil }
        if items.contains(where: { $0.anchor == a }) { return a.id }
        if a == .running, items.contains(where: { if case .header(.squadrons, _, _) = $0 { return true }; return false }) {
            return "header:" + BridgeSectionID.squadrons.rawValue
        }
        return nil
    }

    // MARK: debrief

    static func finishedRuns(_ receipts: [ReceiptJSON]?, scope: BridgeScope) -> [BridgeFinishedRun]? {
        guard let receipts else { return nil }
        return receipts.filter { scope.project == nil || $0.project == scope.project }.map { r in
            let who = [r.agent.map(ChatAgentPrefs.label), r.model].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
            return BridgeFinishedRun(id: r.id, project: r.project, task: r.task, outcome: receiptDisplayLabel(r),
                                     failed: ReviewPlan.isFailure(r.reason), finishedAt: r.finished_at, who: who)
        }
    }

    /// The failed view lists the same 24-hour set the Failed tile counts
    /// (BridgeLive.failedLastDay over every receipt, not the recent cap).
    static func debrief(input: BridgeInput, scope: BridgeScope, failedOnly: Bool, failedCount: Int?) -> BridgeDebrief? {
        if failedOnly {
            guard let runs = finishedRuns(input.failedRecent, scope: scope) else { return nil }
            return BridgeDebrief(failedOnly: true, runs: Array(runs.prefix(debriefShown)), total: failedCount ?? runs.count)
        }
        guard let runs = finishedRuns(input.recent, scope: scope) else { return nil }
        return BridgeDebrief(failedOnly: false, runs: Array(runs.prefix(debriefShown)), total: nil)
    }

    // MARK: items

    static func items(plan: BridgePlan, input: BridgeInput, scope: BridgeScope, counts: BridgeTileCounts,
                      debriefFailedOnly: Bool, now: Date) -> [BridgeDashItem] {
        var out: [BridgeDashItem] = []
        if let note = plan.healthNote { out.append(.note(note)) }
        if case .failed(let why) = input.runsState {
            out.append(.note("Runs could not be read, so Running and Queued are unknown: " + BridgeDoc.clip(why, 160)))
        }
        if input.needsYouPhase == .failed {
            out.append(.note("Part of the waiting list could not be read; Waiting on you may be incomplete."))
        }
        if let idle = plan.idleLine { out.append(.note(idle)) }
        var quiet: [String] = []
        var squadronHeader = false
        for section in plan.sections {
            let id = section.section
            if id == .squadrons, !section.squadrons.isEmpty {
                squadronHeader = true
                out.append(.header(id, count: section.total, line: nil))
                out += section.squadrons.prefix(squadronCap).map { .squadron($0) }
                let hidden = section.total - min(squadronCap, section.squadrons.count)
                if hidden > 0 { out.append(.more(id, hidden: hidden)) }
            } else if id.isList, !section.rows.isEmpty || section.total > 0 {
                let line = id == .waiting ? plan.windowNote : section.line
                out.append(.header(id, count: section.total, line: line))
                out += section.rows.prefix(cardCap).map { .row($0) }
                let hidden = section.total - min(cardCap, section.rows.count)
                if hidden > 0 { out.append(.more(id, hidden: hidden)) }
            } else if id.isList, let line = section.line {
                // A list section with no rows of its own (every run is in a squadron).
                out.append(.header(id, count: section.total, line: line))
            } else if id == .toReview || (id == .quota && !counts.usage.isEmpty) {
                continue    // the Debrief card and the Usage tile replace these lines
            } else if let line = section.line {
                quiet.append(line)
            }
        }
        // Always show the Squadrons header so "Launch squadron..." is reachable with none.
        if !squadronHeader { out.append(.header(.squadrons, count: 0, line: "No squadrons under way.")) }
        if let fleet = input.fleet {
            out.append(.fleet(BridgeFleet.select(fleet, input: input, scope: scope, now: now)))
        }
        if let d = debrief(input: input, scope: scope, failedOnly: debriefFailedOnly, failedCount: counts.failedLastDay) {
            out.append(.debrief(d))
        } else if let line = BridgePlan.section(.toReview, in: plan)?.line {
            quiet.insert(line, at: 0)
        }
        if !quiet.isEmpty { out.append(.quiet(quiet)) }
        return out
    }
}

/// Last derived screen, keyed by what it was derived from, so a body
/// evaluation that changes nothing rebuilds nothing. A reference type so
/// reading it never writes view state.
final class BridgeDashboardCache {
    struct Key: Equatable {
        let input: BridgeInput
        let scope: String
        let debriefFailedOnly: Bool
        var minute: Int = 0
    }
    private var key: Key?
    private var value: BridgeDerived?
    private(set) var builds = 0
    func derived(_ key: Key, build: () -> BridgeDerived) -> BridgeDerived {
        if self.key == key, let value { return value }
        let built = build()
        builds += 1
        self.key = key
        value = built
        return built
    }
}
