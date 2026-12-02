import Foundation

// Pure presentation logic for the live Overview and its synthetic renders.
// Every decision about unknown versus zero lives here so it
// can be tested without a view: a source that failed or was never measured is
// `.unavailable(reason)`, and nothing downstream may turn that into 0, an empty
// bar or an all-clear.

/// A value that was measured, or an honest reason it was not.
enum OverviewSource<Value: Equatable>: Equatable {
    case ok(Value)
    case unavailable(String)

    var value: Value? { if case .ok(let v) = self { return v }; return nil }
    var reason: String? { if case .unavailable(let r) = self { return r }; return nil }
}

// MARK: Inputs (decoded from verbs the app already shells; see docs in the render report)

/// One row of `commandem queue --receipts --json`, filtered to one project.
/// `verdict` is Debrief's own gate reading (debrief.ReceiptVerdict), computed
/// by the Go core; this app does not classify runs itself. Both `title` and
/// `verdict` are additive: an older receipt has no title, and an older binary
/// emits no verdict (the run is then "not classified", never guessed).
struct OverviewReceipt: Equatable, Decodable, Sendable {
    let project: String
    let task: String
    let reason: String
    let runID: String
    let finishedAt: String
    let agent: String?
    let model: String?
    let kind: String?
    let diffStat: String?
    let title: String?
    let verdict: Verdict?
    let owner: Owner?
    struct Owner: Equatable, Decodable, Sendable {
        let project: String
        let reason: String?
        let ambiguous: Bool?
    }
    struct Verdict: Equatable, Decodable, Sendable {
        let outcome: String
        let gateState: String?
        let gateSource: String?
        let note: String?
        /// The trust state from Go's one rule (additive since 2026-11-13).
        var trustState: String? = nil
        var trustLabel: String? = nil
        var knownBy: String? = nil
        enum CodingKeys: String, CodingKey {
            case outcome, note, gateState = "gate_state", gateSource = "gate_source"
            case trustState = "trust_state", trustLabel = "trust_label", knownBy = "known_by"
        }
    }
    enum CodingKeys: String, CodingKey {
        case project, task, reason, agent, model, kind, title, verdict, owner
        case runID = "run_id", finishedAt = "finished_at", diffStat = "diff_stat"
    }
    /// The tile bucket for this job. The frozen `verdict.outcome` value
    /// "verified" means a gate passed on the work with no base run, which is
    /// not what Verified means (the check failed on the unchanged base and
    /// passed on the work). So that value counts as Verified only when Go's
    /// `trust_state` says verified; otherwise the job is Unverified and
    /// `outcomeNote` carries Go's label for what it really is. The app
    /// reads the state through the enum and decides nothing else.
    var outcome: OverviewOutcome? {
        guard let frozen = OverviewOutcome(verdict?.outcome) else { return nil }
        guard frozen == .verified else { return frozen }
        return MissionTrustStateVocab.from(verdict?.trustState) == .verified ? .verified : .unverified
    }

    /// The hover note for the chip: Go's trust label and how it is known
    /// when sent, else the verdict's own note.
    var outcomeNote: String? {
        if let label = verdict?.trustLabel, !label.isEmpty {
            return TrustGlyph.hoverText(label: label, knownBy: verdict?.knownBy, fallback: label)
        }
        if OverviewOutcome(verdict?.outcome) == .verified {
            // An older CLI: the frozen word with no trust state behind it.
            return ReceiptTrustFallback.label
        }
        return verdict?.note
    }
}

/// Selection consumes ownership measured by the core archive resolver. The
/// original project name remains available for report identity and navigation.
struct OverviewReceiptSelection: Equatable {
    let receipts: [OverviewReceipt]
    let ambiguous: Int
    let unknown: Int
    let legacy: Bool

    static func select(_ all: [OverviewReceipt], project: String) -> Self {
        let ambiguous = all.filter { $0.owner?.project.isEmpty == true && $0.owner?.ambiguous == true }.count
        let unknown = all.filter { $0.owner?.project.isEmpty == true && $0.owner?.ambiguous != true }.count
        let legacy = all.contains { $0.owner == nil }
        return Self(receipts: all.filter { receipt in
            if let owner = receipt.owner { return owner.project == project && !owner.project.isEmpty }
            return receipt.project == project
        }, ambiguous: ambiguous, unknown: unknown, legacy: legacy)
    }

    var note: String? {
        var lines: [String] = []
        if ambiguous > 0 { lines.append("Across all projects, \(ambiguous) agent \(ambiguous == 1 ? "job has an ambiguous owner" : "jobs have ambiguous owners"). Excluded here.") }
        if unknown > 0 { lines.append("Across all projects, \(unknown) agent \(unknown == 1 ? "job has an unknown owner" : "jobs have unknown owners"). Excluded here.") }
        if legacy { lines.append("Workbench job ownership is unavailable in this CLI; only exact project names are counted.") }
        return lines.isEmpty ? nil : lines.joined(separator: " ")
    }
}

struct OverviewCheck: Equatable, Sendable {
    let name: String
    /// nil is a check whose state is not known; it is never counted as passing.
    let ok: Bool?
}

struct OverviewMissionCounts: Equatable, Sendable {
    let done: Int, now: Int, next: Int, later: Int
    var total: Int { done + now + next + later }
}

struct ProjectOverviewInputs: Equatable {
    var project: String
    var dashboard: OverviewSource<ProjectDashboardSnapshot>
    var receipts: OverviewSource<[OverviewReceipt]>
    var missionCounts: OverviewSource<OverviewMissionCounts>
    /// All-agents token totals for 30 days. Unavailable until the core reports an
    /// all-agents breakdown: `tokens` `total.usage` is Claude main sessions only
    /// and must never stand in for the project's tokens.
    var tokens: OverviewSource<OverviewTokens>
    var commitDates: OverviewSource<[Date]>
    var checks: OverviewSource<[OverviewCheck]>
    /// Unread project updates, from the News tab's own count. nil: not known.
    var newsUnread: Int? = nil
    var receiptAttributionNote: String? = nil
    var agentActivity: OverviewSource<OverviewActivity> = .unavailable("Reading cached agent activity…")
    /// Agent tracker sources (`workbench ls`, `squadron ls`); see AgentTracker.swift.
    var workbenches: OverviewSource<[WorkbenchSlotJSON]> = .unavailable("Not read yet")
    var squadrons: OverviewSource<[SquadronJSON]> = .unavailable("Not read yet")
    /// Reported model per chat address, from the chat process ledger.
    var chatModels: [String: String] = [:]
    /// Campaigns from the Roadmap view's own load; nil-safe default until it reports.
    var campaigns: OverviewSource<[OverviewCampaignRow]> = .unavailable("The roadmap is still loading")
}

// MARK: Outcome (labels only; the classification lives in Go)

/// Display bucket for a job. "Verified" is a check that failed on the unchanged
/// base and passed on the work (Go's trust_state verified) and nothing else.
/// A gate or verify command that passed on the work only reads Unverified,
/// with Go's label on hover ("Check passed, not shown to discriminate").
enum OverviewOutcome: String, CaseIterable, Equatable, Sendable {
    case verified, unverified, failed

    init?(_ raw: String?) {
        guard let raw, let o = OverviewOutcome(rawValue: raw) else { return nil }
        self = o
    }
    var label: String {
        switch self {
        case .verified: return "Verified"
        case .unverified: return "Unverified"
        case .failed: return "Failed"
        }
    }
    var systemImage: String {
        switch self {
        case .verified: return "checkmark.seal.fill"
        case .unverified: return "questionmark.circle"
        case .failed: return "xmark.octagon.fill"
        }
    }
}

enum OverviewJobCopy {
    static let title = "Agent jobs: did they pass their checks?"
    static let subtitle = "Queued and unattended jobs only. Chats aren't counted."
    static func help(_ outcome: OverviewOutcome) -> String {
        switch outcome {
        case .verified: return "The check failed on the unchanged base and passed on the work."
        case .unverified: return "No check was seen to fail on the base and pass on the work. A gate or verify command that passed on the work only is Unverified."
        case .failed: return "The job failed or stopped before completion, according to its recorded result."
        }
    }
}

// MARK: Dates and day bins

enum OverviewDates {
    static func parse(_ text: String?) -> Date? {
        guard let text else { return nil }
        return SharedLiteralISO8601Dates.parse(text)
    }

    /// Start-of-day dates, oldest first, ending with the day containing `now`.
    static func days(endingAt now: Date, count: Int, calendar: Calendar = .current) -> [Date] {
        let today = calendar.startOfDay(for: now)
        return (0..<count).reversed().compactMap { calendar.date(byAdding: .day, value: -$0, to: today) }
    }
}

struct OverviewCommitBin: Equatable, Identifiable, Sendable {
    let day: Date
    let count: Int
    var id: Date { day }
}

struct OverviewRunBin: Equatable, Identifiable, Sendable {
    let day: Date
    let verified: Int, unverified: Int, failed: Int
    var total: Int { verified + unverified + failed }
    var id: Date { day }
}

struct OverviewRunSeries: Equatable, Sendable {
    let bins: [OverviewRunBin]
    /// Runs with no usable verdict (an older binary, or a reason the core does not
    /// recognise). Shown as a count, never drawn.
    let unclassified: Int
    var total: Int { bins.reduce(0) { $0 + $1.total } }
    /// Days that have at least one classified run.
    var activeDays: Int { bins.filter { $0.total > 0 }.count }
    /// Keep sparse histories compact, and always collapse an old cluster even
    /// when it spans many days. The recency cutoff uses the actual last job time.
    static let minActiveDaysForChart = 3
    let jobsLast14Days: Int
    let summaryLine: String
    var showsChart: Bool { activeDays >= Self.minActiveDaysForChart && jobsLast14Days > 0 }

}

enum OverviewBins {
    static func commits(_ dates: [Date], now: Date, days count: Int = 30,
                        calendar: Calendar = .current) -> [OverviewCommitBin] {
        let days = OverviewDates.days(endingAt: now, count: count, calendar: calendar)
        var tally: [Date: Int] = [:]
        for d in dates { tally[calendar.startOfDay(for: d), default: 0] += 1 }
        return days.map { OverviewCommitBin(day: $0, count: tally[$0] ?? 0) }
    }

    static func runs(_ receipts: [OverviewReceipt], now: Date, days count: Int = 30,
                     calendar: Calendar = .current) -> OverviewRunSeries {
        let days = OverviewDates.days(endingAt: now, count: count, calendar: calendar)
        var v: [Date: Int] = [:], u: [Date: Int] = [:], f: [Date: Int] = [:]
        var unclassified = 0
        var last: Date?
        var recent = 0
        let recentStart = calendar.date(byAdding: .day, value: -14, to: now)!
        for r in receipts {
            guard let at = OverviewDates.parse(r.finishedAt) else { unclassified += 1; continue }
            let day = calendar.startOfDay(for: at)
            guard day >= days[0], day <= days[days.count - 1] else { continue }
            if last == nil || at > last! { last = at }
            if at >= recentStart { recent += 1 }
            switch r.outcome {
            case .verified: v[day, default: 0] += 1
            case .unverified: u[day, default: 0] += 1
            case .failed: f[day, default: 0] += 1
            case nil: unclassified += 1
            }
        }
        let bins = days.map { OverviewRunBin(day: $0, verified: v[$0] ?? 0, unverified: u[$0] ?? 0, failed: f[$0] ?? 0) }
        let total = bins.reduce(0) { $0 + $1.total } + unclassified
        let label: String
        if let last {
            let fmt = DateFormatter(); fmt.locale = Locale(identifier: "en_US_POSIX")
            fmt.calendar = calendar; fmt.timeZone = calendar.timeZone; fmt.dateFormat = "MMM d"
            label = "\(total) agent \(total == 1 ? "job" : "jobs"), last on \(fmt.string(from: last)). Chats aren't counted."
        } else if total > 0 {
            label = "\(total) agent jobs; last job date unknown. Chats aren't counted."
        } else {
            label = "0 agent jobs in the last \(count) days. Chats aren't counted."
        }
        return OverviewRunSeries(bins: bins, unclassified: unclassified,
                                 jobsLast14Days: recent, summaryLine: label)
    }

    /// A round axis maximum: 1, 2, 3, 4, 5, 10, 20, 50 ... never below `value`.
    static func niceMax(_ value: Int) -> Int {
        if value <= 5 { return max(1, value) }
        var step = 1
        while step * 10 < value { step *= 10 }
        for m in [1, 2, 5, 10] where m * step >= value { return m * step }
        return value
    }
}

// MARK: Vitals

struct OverviewTile: Equatable, Identifiable {
    let id: String
    let label: String
    let value: String
    let detail: String?
    let systemImage: String
    var tone: HomeTone = .neutral
    /// True when `value` says "we do not know", so the view dims it.
    var unknown: Bool = false
    /// An existing route this tile opens, if one exists. Layout is identical
    /// either way (the affordance slot is reserved).
    var destination: OverviewDestination? = nil
    var destinationLabel: String? = nil
    /// Tooltip: coverage and other fine print that does not fit on the tile.
    var help: String? = nil
}

/// Where a click goes. Every case maps to a route that already exists.
enum OverviewDestination: Equatable, Sendable {
    case usage                       // WorkPane.usage via pendingWindowCommand
    case diff                        // project Diff tab
    case missions, news              // Roadmap sub-tabs
    case monitor                     // Monitor / projects (checks and health)
    case receipts(filter: String)    // Run Reports, filtered
    case receiptRun(String)          // Run Reports focused on one run
    case inboxReview(String)         // Inbox Review focused on one recovery episode
    case approvals                   // Inbox approvals
    case agents                      // Agent runs pane
    case chat                        // the project's chat tab
    case campaigns                   // Plan, Campaigns tab

    /// The window's one-shot command string for destinations that open a pane
    /// through `model.pendingWindowCommand`; nil for those that switch a project or
    /// Roadmap tab instead. Kept pure so the mapping is testable.
    var windowCommand: String? {
        switch self {
        case .usage: return "usageDetails"            // WorkPane.usage.command
        case .monitor: return "monitor:projects"
        case .agents: return "agents"                 // WorkPane.agents.command
        case .approvals: return "approvals"
        case .inboxReview: return "inbox"
        case .receipts, .receiptRun: return "receipts" // WorkPane.receipts.command
        case .diff, .chat, .missions, .news, .campaigns: return nil
        }
    }
}

struct OverviewGit: Equatable, Sendable {
    let branch: String
    let dirty: Bool
    let dirtyFileCount: Int?
    let ahead: Int
    let behind: Int
    let fetchedAt: String?
    init(_ g: ProjectDashboardSnapshot.GitFacts) {
        branch = g.branch; dirty = g.dirty; dirtyFileCount = g.dirtyFileCount
        ahead = g.ahead; behind = g.behind; fetchedAt = g.fetchedAt
    }
}

enum OverviewTiles {
    static func checks(_ s: OverviewSource<[OverviewCheck]>) -> OverviewTile {
        let base = OverviewTile(id: "checks", label: "Checks", value: "Unknown", detail: nil,
                                systemImage: "checklist", unknown: true)
        switch s {
        case .unavailable(let r):
            return OverviewTile(id: base.id, label: base.label, value: "Unknown", detail: r,
                                systemImage: base.systemImage, unknown: true)
        case .ok(let list):
            if list.isEmpty {
                return OverviewTile(id: base.id, label: base.label, value: "None",
                                    detail: "No check results saved", systemImage: base.systemImage, unknown: true,
                                    destination: .monitor, destinationLabel: WorkPane.monitor.title)
            }
            let pass = list.filter { $0.ok == true }.count
            let fail = list.filter { $0.ok == false }.count
            let unk = list.filter { $0.ok == nil }.count
            var parts: [String] = []
            if fail > 0 { parts.append("\(pass) passing") }
            if unk > 0 { parts.append("\(unk) unknown") }
            let value = fail > 0 ? "\(fail) failing" : (pass > 0 ? "\(pass) passing" : "\(unk) unknown")
            return OverviewTile(id: base.id, label: base.label, value: value,
                                detail: parts.isEmpty ? nil : parts.joined(separator: ", "),
                                systemImage: fail > 0 ? "xmark.octagon.fill" : "checklist",
                                tone: fail > 0 ? .failed : (pass > 0 && unk == 0 ? .good : .neutral), unknown: fail == 0 && pass == 0,
                                destination: .monitor, destinationLabel: WorkPane.monitor.title)
        }
    }

    static func uncommitted(_ git: OverviewGit?, why: String) -> OverviewTile {
        guard let git else {
            return OverviewTile(id: "uncommitted", label: "Uncommitted", value: "Unknown", detail: why,
                                systemImage: "pencil.line", unknown: true)
        }
        if !git.dirty {
            return OverviewTile(id: "uncommitted", label: "Uncommitted", value: "0",
                                detail: "Working tree clean", systemImage: "pencil.line",
                                destination: .diff, destinationLabel: "Diff")
        }
        if let n = git.dirtyFileCount {
            return OverviewTile(id: "uncommitted", label: "Uncommitted", value: "\(n)",
                                detail: n == 1 ? "file changed" : "files changed", systemImage: "pencil.line",
                                destination: .diff, destinationLabel: "Diff")
        }
        return OverviewTile(id: "uncommitted", label: "Uncommitted", value: "Some",
                            detail: "Count not reported", systemImage: "pencil.line", unknown: true)
    }

    static func aheadBehind(_ git: OverviewGit?, why: String, now: Date) -> OverviewTile {
        guard let git else {
            return OverviewTile(id: "sync", label: "Ahead / behind", value: "Unknown", detail: why,
                                systemImage: "arrow.up.arrow.down", unknown: true)
        }
        // 0 / 0 is only as good as the last fetch, and Git facts do not say whether an
        // upstream exists, so the detail names the fetch age instead of saying "in sync".
        let fetched = ProjectDashboardPresentation.age(git.fetchedAt, now: now)
            .map { "As of fetch \($0)" } ?? "Fetch time not reported"
        return OverviewTile(id: "sync", label: "Ahead / behind", value: "\(git.ahead) / \(git.behind)",
                            detail: fetched, systemImage: "arrow.up.arrow.down")
    }

    static func missions(_ s: OverviewSource<OverviewMissionCounts>) -> OverviewTile {
        switch s {
        case .unavailable(let r):
            return OverviewTile(id: "missions", label: "Missions done", value: "Unknown", detail: r,
                                systemImage: "flag.checkered", unknown: true)
        case .ok(let c):
            if c.total == 0 {
                return OverviewTile(id: "missions", label: "Missions done", value: "None",
                                    detail: "No Missions yet", systemImage: "flag.checkered")
            }
            var open: [String] = []
            if c.now > 0 { open.append("\(c.now) now") }
            if c.next > 0 { open.append("\(c.next) next") }
            return OverviewTile(id: "missions", label: "Missions done", value: "\(c.done) of \(c.total)",
                                detail: open.isEmpty ? nil : open.joined(separator: ", "),
                                systemImage: "flag.checkered", destination: .missions, destinationLabel: "Missions")
        }
    }

    static func runs7d(_ s: OverviewSource<[OverviewReceipt]>, project: String = "", now: Date,
                       calendar: Calendar = .current) -> OverviewTile {
        switch s {
        case .unavailable(let r):
            return OverviewTile(id: "runs", label: "Agent jobs, 7 days", value: "Unknown", detail: r,
                                systemImage: "play.circle", unknown: true)
        case .ok(let receipts):
            let series = OverviewBins.runs(receipts, now: now, days: 7, calendar: calendar)
            let v = series.bins.reduce(0) { $0 + $1.verified }
            let u = series.bins.reduce(0) { $0 + $1.unverified }
            let f = series.bins.reduce(0) { $0 + $1.failed }
            var parts: [String] = []
            if v > 0 { parts.append("\(v) verified") }
            if u > 0 { parts.append("\(u) unverified") }
            if f > 0 { parts.append("\(f) failed") }
            if series.unclassified > 0 { parts.append("\(series.unclassified) not classified") }
            return OverviewTile(id: "runs", label: "Agent jobs, 7 days", value: "\(series.total + series.unclassified)",
                                detail: parts.isEmpty ? "No agent jobs" : parts.joined(separator: ", "),
                                systemImage: f > 0 ? "xmark.octagon.fill" : "play.circle",
                                tone: f > 0 ? .failed : .neutral,
                                destination: .receipts(filter: project), destinationLabel: "Reports", help: OverviewJobCopy.subtitle)
        }
    }

    /// Tokens, 30 days, across all agents. Never built from Claude's `total.usage`
    /// alone. Unavailable shows "Unknown" with the reason, never 0.
    static func tokens30d(_ s: OverviewSource<OverviewTokens>) -> OverviewTile {
        let id = "tokens", label = "Tokens, 30 days", image = "number.circle"
        switch s {
        case .unavailable(let r):
            return OverviewTile(id: id, label: label, value: "Unknown", detail: r, systemImage: image,
                                unknown: true, destination: .usage, destinationLabel: "Details")
        case .ok(let t):
            if t.total == 0 && t.isLowerBound {
                let causes = t.coverageNotes
                return OverviewTile(id: id, label: label, value: "Unknown",
                                    detail: (["Totals are incomplete"] + causes).joined(separator: "\n"),
                                    systemImage: image, unknown: true, destination: .usage, destinationLabel: "Details")
            }
            if t.total == 0 {
                return OverviewTile(id: id, label: label, value: "None", detail: (["No usage found"] + t.coverageNotes).joined(separator: "\n"),
                                    systemImage: image, destination: .usage, destinationLabel: "Details")
            }
            var line1 = t.perAgent.map { "\($0.name) \(OverviewNumbers.compact($0.tokens))" }.joined(separator: ", ")
            if let share = t.cacheReadShare { line1 += (line1.isEmpty ? "" : " \u{00B7} ") + share + " cache reads" }
            var line2 = ""
            if let usd = t.claudeEstUSD { line2 = "Claude only: about \(compactUSD(usd)) at list price, not an invoice" }
            var help = t.perAgent.map { "\($0.name): \($0.tokens.formatted()) tokens" }.joined(separator: "\n")
            let pendingLine = t.pendingFiles > 0 ? "Pending: \(t.pendingFiles) transcripts not read yet" : ""
            if t.pendingFiles > 0 { help += "\n\(t.pendingFiles) transcripts are not in the cache yet, so this is a lower bound." }
            if !t.coverageNotes.isEmpty { help += "\n" + t.coverageNotes.joined(separator: "\n") }
            if t.coverageIncomplete { help += "\nTotals are a lower bound because coverage is incomplete." }
            return OverviewTile(id: id, label: label, value: OverviewNumbers.compact(t.total) + (t.isLowerBound ? "+" : ""),
                                detail: ([line1, line2, pendingLine]
                                    + t.coverageNotes + (t.coverageIncomplete ? ["Totals are a lower bound"] : []))
                                    .filter { !$0.isEmpty }.joined(separator: "\n"),
                                systemImage: image, destination: .usage, destinationLabel: "Details", help: help)
        }
    }

    static func compactUSD(_ v: Double) -> String {
        if v >= 1_000_000 { return String(format: "$%.1fM", v / 1_000_000) }
        if v >= 10_000 { return String(format: "$%.0fK", v / 1_000) }
        if v >= 1_000 { return String(format: "$%.1fK", v / 1_000) }
        return v >= 100 ? String(format: "$%.0f", v) : String(format: "$%.2f", v)
    }
}

// MARK: Numbers and tokens

enum OverviewNumbers {
    /// 999 -> "999", 1,234 -> "1.2K", 14,382,030,660 -> "14.4B". One decimal below
    /// 100 of a unit, none above; a value that rounds up to 1000 of its unit moves
    /// to the next unit, and a trailing ".0" is dropped.
    static func compact(_ v: Int64) -> String {
        let n = Double(max(0, v))
        if n < 1000 { return String(Int64(n)) }
        let units: [(Double, String)] = [(1e3, "K"), (1e6, "M"), (1e9, "B"), (1e12, "T")]
        var i = 0
        while i + 1 < units.count, n >= units[i + 1].0 * 0.9995 { i += 1 }
        var x = n / units[i].0
        func text(_ x: Double) -> String {
            let r = x < 100 ? (x * 10).rounded() / 10 : x.rounded()
            return r == r.rounded() ? String(Int(r)) : String(format: "%.1f", r)
        }
        var t = text(x)
        if Double(t)! >= 1000, i + 1 < units.count { i += 1; x = n / units[i].0; t = text(x) }
        return t + units[i].1
    }

    /// Share of `part` in `total` as a whole percent. Exactly 0 shows "0%" and
    /// exactly all shows "100%"; a partial share is clamped to 1...99 so rounding
    /// never claims none or all.
    static func percent(part: Int64, of total: Int64) -> String? {
        guard total > 0, part >= 0, part <= total else { return nil }
        if part == 0 { return "0%" }
        if part == total { return "100%" }
        let p = Int((Double(part) / Double(total) * 100).rounded())
        return "\(min(99, max(1, p)))%"
    }
}

/// App-side shape of the all-agents token total (`tokens PROJECT --all-agents`,
/// key `all_agents`). Never built from the legacy `total.usage` (Claude main
/// sessions only).
struct OverviewTokens: Equatable, Sendable {
    struct Agent: Equatable, Sendable { let name: String; let tokens: Int64 }
    let total: Int64
    let perAgent: [Agent]
    /// Whole percent text, nil when cache reads were not reported.
    let cacheReadShare: String?
    /// List-price estimate for the Claude sessions only (Codex dollars are unknown).
    let claudeEstUSD: Double?
    /// Agents the core could not read or that have no reader, named so the total
    /// is not read as complete.
    let notRead: [String]
    /// Transcripts the cached read has not parsed yet. Above zero the total is a
    /// lower bound.
    var pendingFiles: Int = 0
    var coverageIncomplete = false
    var coverageNotes: [String] = []
    var isLowerBound: Bool { pendingFiles > 0 || coverageIncomplete }
}

enum OverviewTokensParse {
    static func agentName(_ p: String) -> String { p.prefix(1).uppercased() + p.dropFirst() }

    /// Structured pending state, never inferred from a human-facing reason.
    static func pendingFiles(_ data: Data) -> Int {
        UsageTokens.decode(String(decoding: data, as: UTF8.self))?.allAgents?.cache?.filesPending ?? 0
    }

    /// Reads the cached all-agents answer. A binary without the flag, or a body
    /// without `all_agents`, is unavailable: the legacy `total.usage` is never
    /// substituted. A cache-only read with nothing parsed yet is pending, not zero.
    static func parse(_ data: Data) -> OverviewSource<OverviewTokens> {
        guard let report = UsageTokens.decode(String(decoding: data, as: UTF8.self)) else {
            return .unavailable("The token report could not be read")
        }
        return fromReport(report)
    }

    static func fromReport(_ report: UsageTokens.Report) -> OverviewSource<OverviewTokens> {
        guard let r = report.allAgents else {
            return .unavailable("All-agent totals are not in this build. The legacy tokens total covers Claude main sessions only.")
        }
        guard let total = r.total?.tokens else { return .unavailable("The all-agent token total is unknown") }
        let coverage = r.coverage ?? []
        guard let pending = r.cache?.filesPending else { return .unavailable("The token cache state is unknown") }
        if total == 0 && pending > 0 {
            return .unavailable("Totals are not cached yet: \(pending) transcripts are pending")
        }
        var byProvider: [String: Int64] = [:]
        for row in r.byAgent ?? [] {
            if let tokens = row.tokens { byProvider[row.provider, default: 0] += tokens }
        }
        let agents = byProvider.filter { $0.value > 0 }
            .map { OverviewTokens.Agent(name: agentName($0.key), tokens: $0.value) }
            .sorted { $0.tokens != $1.tokens ? $0.tokens > $1.tokens : $0.name < $1.name }
        let unread = coverage.filter { $0.evidence == "not_read" || $0.evidence == "unknown" }
            .map { agentName($0.provider) }
        func bounded(_ text: String) -> String {
            String(text.split(whereSeparator: { $0.isNewline || $0 == "\t" }).joined(separator: " ").prefix(240))
        }
        let incomplete = r.evidence == "partial" || r.evidence == "unknown" || coverage.contains {
            $0.partial || $0.evidence == "unknown" || $0.filesPending > 0 || $0.filesUnreadable > 0 || $0.linesSkipped > 0
        }
        var notes: [String] = []
        for c in coverage.prefix(64) where c.evidence != "not_read" {
            var causes: [String] = []
            if c.evidence == "unknown" { causes.append("source could not be read") }
            if c.filesUnreadable > 0 { causes.append("\(c.filesUnreadable) unreadable transcripts") }
            if c.linesSkipped > 0 { causes.append("\(c.linesSkipped) usage records could not be parsed") }
            causes += (c.gaps ?? []).prefix(3).map(bounded)
            let partial = c.partial || c.evidence == "unknown" || c.filesPending > 0 || c.filesUnreadable > 0 || c.linesSkipped > 0
            if partial && causes.isEmpty { causes.append("some records were not counted") }
            guard !causes.isEmpty else { continue }
            let source = bounded(agentName(c.provider)) + (c.profile.isEmpty ? "" : " (\(bounded(c.profile)))")
            notes.append(source + (partial ? " is partial: " : " coverage: ") + causes.joined(separator: "; "))
        }
        if incomplete && notes.isEmpty && unread.isEmpty && pending == 0 {
            notes.append("Archive totals are partial; some records were not counted")
        }
        let share = r.total?.cacheReadShare.flatMap { f -> String? in
            guard f >= 0, f <= 1 else { return nil }
            return OverviewNumbers.percent(part: Int64((f * 1_000_000).rounded()), of: 1_000_000)
        }
        return .ok(OverviewTokens(total: total, perAgent: agents, cacheReadShare: share,
                                  claudeEstUSD: r.estCostUSD, notRead: Array(Set(unread)).sorted(),
                                  pendingFiles: pending, coverageIncomplete: incomplete, coverageNotes: notes))
    }
}

// MARK: Agents

struct OverviewResult: Equatable {
    let outcome: OverviewOutcome?   // nil: recorded, but no verdict from the core
    let text: String
    /// Names what passed when it was not an outcome gate.
    let note: String?
}

struct OverviewAgentRow: Equatable, Identifiable {
    let id: String
    let title: String
    let stateLabel: String
    let stateImage: String
    let stateTone: HomeTone
    /// Last turn age when known; unavailable state is explained once by the card.
    let stateNote: String?
    let task: String?
    /// True when `task` is a stored label, not evidence of current work.
    let taskIsRecorded: Bool
    let result: OverviewResult?
    let count: Int
    var destination: OverviewDestination? = nil
    var destinationLabel: String? = nil
}

struct OverviewOlderRuns: Equatable {
    let count: Int
    /// "7 killed" style, by recorded state.
    let breakdown: String
}

struct OverviewAgentList: Equatable {
    let rows: [OverviewAgentRow]
    let hiddenCount: Int
    /// Finished runs that are not recent. One line with a count; they are history,
    /// not agents, and are not in `totalCount`.
    let older: OverviewOlderRuns?
    /// Lanes and live/recent runs, folded rows counted individually.
    var totalCount: Int { rows.reduce(0) { $0 + $1.count } + hiddenCount }
}

enum OverviewAgents {
    /// A finished run counts as recent for this long.
    static let recentWindow: TimeInterval = 24 * 3600

    static func describe(state raw: String) -> (label: String, image: String, tone: HomeTone) {
        switch raw {
        case "queued": return ("Queued", "tray", .neutral)
        case "awaiting-approval", "waiting": return ("Waiting on you", "hand.raised.fill", .needsYou)
        case "done": return ("Done", "checkmark.circle", .neutral)
        case "failed": return ("Failed", "xmark.octagon.fill", .failed)
        case "killed": return ("Killed", "stop.circle", .neutral)
        default: return ("Unknown (\(raw))", "questionmark.circle", .neutral)
        }
    }

    private static func isFinished(_ state: String) -> Bool { ["done", "failed", "killed"].contains(state) }
    private static func isInFlight(_ state: String) -> Bool { ["executing", "planning", "working", "running"].contains(state) }

    /// Live state is claimed only where a source can know it:
    ///  - a RUN is Running only when the core verified its worker (pid alive and
    ///    start time matching the recorded one): `live_verified`.
    ///  - a LANE can show its app-owned turn-boundary state only when the Go
    ///    collector verified both owner and proxy process generations.
    /// Everything else is a recorded state with its source named, or Unknown.
    static func rows(_ tracker: [ProjectDashboardSnapshot.TrackerRow],
                     receipts: [OverviewReceipt]?, cap: Int = 6, now: Date) -> OverviewAgentList {
        var out: [OverviewAgentRow] = []
        var folded: [String: Int] = [:]
        var older: [String: Int] = [:]
        for r in tracker {
            let agent = (r.agent?.isEmpty == false ? r.agent! : "Unknown agent").capitalized
            let receipt = r.runID.flatMap { id in receipts?.first(where: { $0.runID == id }) }
            let result = resultLine(for: r, receipt: receipt, now: now)
            let task = r.currentTask ?? r.recordedTask

            if r.kind == "run", isFinished(r.state) {
                let at = OverviewDates.parse(receipt?.finishedAt ?? r.lastCompleted?.finishedAt)
                guard let at, now.timeIntervalSince(at) <= recentWindow else {
                    older[describe(state: r.state).label.lowercased(), default: 0] += 1
                    continue
                }
            }

            var label: String, image: String, tone: HomeTone, note: String?
            if r.kind == "lane" {
                tone = .neutral
                if r.appOwnedState == true && r.state == "busy" {
                    label = "Working"; image = "bolt.circle.fill"
                } else if r.appOwnedState == true && r.state == "idle" {
                    label = "Idle"; image = "pause.circle"
                } else if r.appOwnedState == true && r.state == "awaiting-approval" {
                    label = "Waiting on you"; image = "hand.raised.fill"; tone = .needsYou
                } else {
                    label = "Unknown"; image = "questionmark.circle"
                }
                note = r.appOwnedState == true
                    ? ProjectDashboardPresentation.age(r.lastTurnEnd, now: now).map { "Last turn \($0)" } : nil
            } else if isInFlight(r.state) {
                if r.liveVerified {
                    label = "Running"; image = "bolt.circle.fill"; tone = .neutral
                    note = "Worker verified alive"
                } else {
                    label = "Unknown"; image = "questionmark.circle"; tone = .neutral
                    note = nil
                }
            } else {
                let d = describe(state: r.state)
                label = d.label; image = d.image; tone = d.tone; note = nil
            }

            if task == nil, result == nil, note == nil {
                let key = "\(r.kind)|\(agent)|\(label)|\(note ?? "")"
                if let at = folded[key] {
                    var old = out[at]
                    old = OverviewAgentRow(id: old.id, title: old.title, stateLabel: old.stateLabel,
                        stateImage: old.stateImage, stateTone: old.stateTone, stateNote: old.stateNote,
                        task: nil, taskIsRecorded: false, result: nil, count: old.count + 1,
                        destination: old.destination, destinationLabel: old.destinationLabel)
                    out[at] = old
                } else {
                    folded[key] = out.count
                    out.append(OverviewAgentRow(
                        id: key, title: agent + (r.kind == "lane" ? " lane" : " run"),
                        stateLabel: label, stateImage: image, stateTone: tone, stateNote: note,
                        task: nil, taskIsRecorded: false, result: nil, count: 1,
                        destination: r.kind == "lane" ? .chat : nil,
                        destinationLabel: r.kind == "lane" ? "Open chat" : nil))
                }
                continue
            }
            let hasReport = r.kind == "run" && r.runID != nil && receipt != nil
            out.append(OverviewAgentRow(
                id: r.id, title: agent + (r.kind == "lane" ? " lane" : " run"),
                stateLabel: label, stateImage: image, stateTone: tone, stateNote: note,
                task: task, taskIsRecorded: r.currentTask == nil && r.recordedTask != nil,
                result: result, count: 1,
                destination: hasReport ? .receiptRun(r.runID!) : (r.kind == "lane" ? .chat : nil),
                destinationLabel: hasReport ? "View report" : (r.kind == "lane" ? "Open chat" : nil)))
        }
        let shown = Array(out.prefix(cap))
        let hidden = out.dropFirst(cap).reduce(0) { $0 + $1.count }
        let olderTotal = older.values.reduce(0, +)
        let breakdown = older.sorted { $0.key < $1.key }.map { "\($0.value) \($0.key)" }.joined(separator: ", ")
        return OverviewAgentList(rows: shown, hiddenCount: hidden,
                                 older: olderTotal > 0 ? OverviewOlderRuns(count: olderTotal, breakdown: breakdown) : nil)
    }

    /// Last result only from an exact run identity (a receipt with the same run id,
    /// or the tracker's own last_completed). Never inferred from timing or project.
    static func resultLine(for r: ProjectDashboardSnapshot.TrackerRow,
                           receipt: OverviewReceipt?, now: Date) -> OverviewResult? {
        if let rc = receipt {
            let o = rc.outcome
            return OverviewResult(outcome: o, text: (o?.label ?? "Result not classified") + age(rc.finishedAt, now: now),
                                  note: rc.outcomeNote)
        }
        if let lc = r.lastCompleted {
            // last_completed carries a reason, not a verdict: say so.
            return OverviewResult(outcome: nil, text: "Trust not reported" + age(lc.finishedAt, now: now), note: nil)
        }
        return nil
    }

    private static func age(_ ts: String, now: Date) -> String {
        ProjectDashboardPresentation.age(ts, now: now).map { ", \($0)" } ?? ""
    }
}

// MARK: Missions, needs you, changes, health

struct OverviewMissionRow: Equatable, Identifiable {
    let id: String
    let title: String
    let status: String          // "now" | "next" | other as supplied
    let done: Int
    let total: Int
    /// nil when the Mission has no tasks: no bar is drawn for it.
    var fraction: Double? { total > 0 ? min(1, Double(done) / Double(total)) : nil }
}

struct OverviewMissionList: Equatable {
    let rows: [OverviewMissionRow]
    let hasMore: Bool
}

/// One thing waiting on the owner, in the core's real row shape
/// (projectdashboard.NeedsItem: kind, title, detail, ref, created).
struct OverviewNeed: Equatable, Identifiable {
    let id: String
    let kind: String
    let title: String
    let detail: String?
    let ref: String
    let created: String?
    var isPrivacyRecovery = false
    // Saved project-dashboard blocked rows originate only from runs. Live
    // inbox rows must identify themselves as report actions.
    var blockedRunCanOpenReport = true
    var destination: OverviewDestination? {
        if isPrivacyRecovery { return ref.isEmpty ? nil : .inboxReview(ref) }
        switch kind {
        case "approval": return .approvals
        case "plan": return .agents
        case "blocked":
            return blockedRunCanOpenReport && DebriefDoc.isValidRunID(ref) ? .receiptRun(ref) : nil
        case "run", "killed", "failedRun", "finishedRun": return ref.isEmpty ? nil : .receiptRun(ref)
        // Live needs-you rows (the one shared list): a failing check or other
        // attention reason opens the project's checks; a quiet session opens chat.
        case "check": return .monitor
        case "stalled": return .chat
        default: return nil
        }
    }
    var actionLabel: String? {
        if isPrivacyRecovery { return destination == nil ? nil : "Review" }
        switch kind {
        case "approval": return "Review"
        case "plan": return "Review plan"
        case "run", "blocked", "killed", "failedRun", "finishedRun": return destination == nil ? nil : "View report"
        case "check": return "Open checks"
        case "stalled": return "Open chat"
        default: return nil
        }
    }
}

extension ProjectOverviewModel {
    /// This page with the ONE live needs-you list laid over the saved
    /// dashboard's: the list and the Waiting on you tile both read it. Pure, so
    /// a view body never reads a file or runs a process. Unknown stays saved.
    func withLiveNeeds(_ summary: NeedsYouSummary, project: String) -> ProjectOverviewModel {
        guard let rows = OverviewNeeds.live(summary, project: project) else { return self }
        var out = self
        out.needsYou = rows
        let tile = OverviewWorkTiles.waiting(needs: rows)
        if let i = out.workTiles.firstIndex(where: { $0.id == tile.id }) { out.workTiles[i] = tile }
        return out
    }
}

enum OverviewNeeds {
    /// This project's rows of the ONE shared list, or nil while that list is
    /// not known yet (the saved dashboard's own rows then stand in).
    static func live(_ summary: NeedsYouSummary, project: String) -> OverviewSource<[OverviewNeed]>? {
        guard summary.isKnown else { return nil }
        return .ok(summary.items(for: project).map(OverviewNeed.init(live:))) // owner steps count too: the tile and the sidebar do
    }

    /// Decodes the opaque rows against the real NeedsItem keys. A row without a
    /// title keeps its place as "An item needs you" instead of vanishing.
    static func rows(_ values: [ProjectDashboardSnapshot.OpaqueValue]) -> [OverviewNeed] {
        values.enumerated().map { i, v in
            guard case .object(let o) = v else {
                return OverviewNeed(id: "n\(i)", kind: "", title: "An item needs you", detail: "Details were not supplied", ref: "", created: nil)
            }
            func str(_ k: String) -> String? { if case .string(let s)? = o[k], !s.isEmpty { return s }; return nil }
            let ref = str("ref") ?? ""
            return OverviewNeed(id: ref.isEmpty ? "n\(i)" : ref, kind: str("kind") ?? "",
                                title: str("title") ?? "An item needs you", detail: str("detail"),
                                ref: ref, created: str("created"))
        }
    }
}

extension OverviewNeed {
    /// A row of the ONE shared needs-you list (NeedsYouSummary), reduced to
    /// this page's row shape so the Overview never keeps its own list.
    init(live item: NeedsYouItem) {
        self.init(id: item.id, kind: item.kind.rawValue,
                  title: item.kind.label.isEmpty ? "Needs you" : item.kind.label,
                  detail: item.reason, ref: item.ref ?? "", created: item.age,
                  isPrivacyRecovery: item.isPrivacyRecovery,
                  blockedRunCanOpenReport: item.inboxAction == "queue --receipts")
    }
}

enum OverviewChange: Equatable, Identifiable {
    case run(id: String, title: String, meta: String, outcome: OverviewOutcome?, note: String?)
    case news(id: String, title: String, meta: String)
    var id: String {
        switch self {
        case .run(let id, _, _, _, _): return "run:" + id
        case .news(let id, _, _): return "news:" + id
        }
    }
    var searchText: String {
        switch self {
        case .run(_, let t, let m, _, let n): return [t, m, n ?? ""].joined(separator: " ")
        case .news(_, let t, let m): return t + " " + m
        }
    }
}

struct OverviewChanges: Equatable {
    let finishedRuns: [OverviewChange]
    let news: [OverviewChange]
    /// Maintenance commits the news feed supplied; shown as one collapsed line.
    let collapsedCommits: [OverviewChange]
    var isEmpty: Bool { finishedRuns.isEmpty && news.isEmpty && collapsedCommits.isEmpty }
}

enum OverviewText {
    /// A run's row title: the receipt's own `title` when it has one (new
    /// receipts). An older receipt has none and keeps the earlier wording: the
    /// first line of the stored task, or, when that is only an environment
    /// preamble, the kind and diffstat. Nothing is inferred or fabricated.
    static func runTitle(_ r: OverviewReceipt) -> String {
        if let t = r.title, !t.isEmpty { return t }
        let h = headline(r.task)
        if !h.uppercased().hasPrefix("ENVIRONMENT") { return h }
        let kind = (r.kind?.isEmpty == false ? r.kind! : "agent").capitalized + " run"
        return [kind, r.diffStat].compactMap { $0 }.joined(separator: ": ")
    }

    static func headline(_ task: String, limit: Int = 110) -> String {
        let line = task.split(whereSeparator: \.isNewline).first.map(String.init) ?? task
        let t = line.trimmingCharacters(in: .whitespaces)
        guard t.count > limit else { return t }
        return String(t.prefix(limit - 1)) + "\u{2026}"
    }
}

struct OverviewChip: Equatable, Identifiable {
    let id: String
    let label: String
    let systemImage: String
    var tone: HomeTone = .neutral
    var destination: OverviewDestination? = nil
}

// MARK: The assembled model

struct ProjectOverviewModel: Equatable {
    var chatChecks: ProjectDashboardSnapshot.ChatCheckSummary? = nil
    var title: String
    var branch: String?
    /// Said once: that the figures are saved, and how old the read is.
    var savedLine: String?
    var tiles: [OverviewTile]
    var needsYou: OverviewSource<[OverviewNeed]>
    var agents: OverviewSource<OverviewAgentList>
    var missions: OverviewSource<OverviewMissionList>
    var commits: OverviewSource<[OverviewCommitBin]>
    var runs: OverviewSource<OverviewRunSeries>
    var receiptAttributionNote: String? = nil
    var agentActivity: OverviewSource<OverviewActivity> = .unavailable("Reading cached agent activity…")
    var changes: OverviewSource<OverviewChanges>
    var chips: [OverviewChip]
    /// Unread project updates (the News tab's count); nil when not known.
    var newsUnread: Int?
    /// Row 1 (work) and row 2 (repo) of the project Bridge Overview. `tiles`
    /// stays as it was; the page draws these two rows instead.
    var workTiles: [OverviewTile] = []
    var repoTiles: [OverviewTile] = []
    var agentTracker: OverviewSource<AgentTracker> = .unavailable("Not read yet")
    var tokensHeader = OverviewTokensHeader(value: "Unknown", subtitle: nil)
    var campaigns: OverviewSource<OverviewCampaignStrip> = .unavailable("The roadmap is still loading")

    static func make(_ i: ProjectOverviewInputs, now: Date, calendar: Calendar = .current) -> Self {
        let snap = i.dashboard.value
        func section<R: Decodable & Equatable & Sendable>(_ s: ProjectDashboardSnapshot.Section<R>?) -> OverviewSource<[R]> {
            guard let s else { return .unavailable(i.dashboard.reason ?? "Not read") }
            guard s.status.isAvailable else {
                let why = s.reason.isEmpty ? "No reason given" : s.reason
                return .unavailable(s.status.rawValue == "stale" ? "Saved data may be out of date. \(why)" : why)
            }
            return .ok(s.rows)
        }
        let git: OverviewSource<OverviewGit?> = {
            guard let snap else { return .unavailable(i.dashboard.reason ?? "Not read") }
            guard snap.health.status.isAvailable else { return .unavailable(snap.health.reason) }
            guard let g = snap.health.project?.git else { return .unavailable("Git facts not saved for this project") }
            return .ok(OverviewGit(g))
        }()
        let gitFacts = git.value ?? nil
        let gitWhy = git.reason ?? ""

        let tiles = [
            OverviewTiles.checks(i.checks),
            OverviewTiles.uncommitted(gitFacts, why: gitWhy),
            OverviewTiles.aheadBehind(gitFacts, why: gitWhy, now: now),
            OverviewTiles.missions(snap?.hasMissionCounts == true
                ? (snap?.missionCounts?.overview ?? .unavailable("Mission counts could not be decoded"))
                : i.missionCounts),
            OverviewTiles.runs7d(i.receipts, project: i.project, now: now, calendar: calendar),
            OverviewTiles.tokens30d(i.tokens),
        ]

        let needs: OverviewSource<[OverviewNeed]> = {
            switch section(snap?.needsYou) {
            case .ok(let rows): return .ok(OverviewNeeds.rows(rows))
            case .unavailable(let r): return .unavailable(r)
            }
        }()

        let receipts = i.receipts.value
        let agents: OverviewSource<OverviewAgentList> = {
            switch section(snap?.tracker) {
            case .ok(let rows): return .ok(OverviewAgents.rows(rows, receipts: receipts, now: now))
            case .unavailable(let r): return .unavailable(r)
            }
        }()

        let missions: OverviewSource<OverviewMissionList> = {
            guard let snap else { return .unavailable(i.dashboard.reason ?? "Not read") }
            switch section(snap.missions) {
            case .ok(let rows):
                let mapped = rows.filter { $0.status == "now" || $0.status == "next" }
                    .map { OverviewMissionRow(id: $0.id.isEmpty ? $0.title : $0.id, title: $0.title,
                                              status: $0.status, done: $0.done, total: $0.total) }
                return .ok(OverviewMissionList(rows: mapped, hasMore: snap.missions.hasMore))
            case .unavailable(let r): return .unavailable(r)
            }
        }()

        let commits: OverviewSource<[OverviewCommitBin]> = {
            switch i.commitDates {
            case .ok(let d): return .ok(OverviewBins.commits(d, now: now, calendar: calendar))
            case .unavailable(let r): return .unavailable(r)
            }
        }()
        let runs: OverviewSource<OverviewRunSeries> = {
            switch i.receipts {
            case .ok(let r): return .ok(OverviewBins.runs(r, now: now, calendar: calendar))
            case .unavailable(let r): return .unavailable(r)
            }
        }()

        let changes: OverviewSource<OverviewChanges> = {
            // Finished runs come from receipts; if that source failed, say so instead of
            // showing news alone as if no run ever finished.
            guard let receipts else {
                let reason = i.receipts.reason?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                return .unavailable(reason.isEmpty ? "Run receipts could not be read." : reason)
            }
            let finished: [OverviewChange] = receipts
                .compactMap { r in OverviewDates.parse(r.finishedAt).map { (r, $0) } }
                .sorted { $0.1 > $1.1 }
                .prefix(3)
                .map { r, _ in
                    .run(id: r.runID, title: OverviewText.runTitle(r),
                         meta: [r.agent?.capitalized, ProjectDashboardPresentation.age(r.finishedAt, now: now)]
                            .compactMap { $0 }.joined(separator: ", "),
                         outcome: r.outcome, note: r.outcomeNote)
                }
            var news: [OverviewChange] = [], collapsed: [OverviewChange] = []
            if case .ok(let rows) = section(snap?.news) {
                for n in rows {
                    let meta = ProjectDashboardPresentation.age(n.ts, now: now) ?? ""
                    let c = OverviewChange.news(id: n.id, title: n.title, meta: meta)
                    if n.significance == "maintenance" { collapsed.append(c) } else { news.append(c) }
                }
            }
            return .ok(OverviewChanges(finishedRuns: Array(finished), news: Array(news.prefix(4)),
                                       collapsedCommits: collapsed))
        }()

        return ProjectOverviewModel(
            chatChecks: snap?.chatChecks, title: i.project,
            branch: gitFacts?.branch,
            savedLine: snap.flatMap { ProjectDashboardPresentation.age($0.observedAt, now: now) }
                .map { "Saved data, read \($0)" } ?? (snap == nil ? "Saved data could not be read" : nil),
            tiles: tiles, needsYou: needs, agents: agents, missions: missions,
            commits: commits, runs: runs, receiptAttributionNote: i.receiptAttributionNote, agentActivity: i.agentActivity, changes: changes,
            chips: chips(snap: snap), newsUnread: i.newsUnread,
            workTiles: OverviewWorkTiles.make(
                tracker: snap?.tracker.status.isAvailable == true ? snap?.tracker.rows : nil,
                trackerWhy: snap == nil ? (i.dashboard.reason ?? "Not read") : (snap?.tracker.reason ?? "Not read"),
                needs: needs, receipts: i.receipts, project: i.project, now: now),
            repoTiles: tiles.filter { ["checks", "uncommitted", "sync", "missions"].contains($0.id) },
            agentTracker: AgentTrackerBuilder.build(
                workbenches: i.workbenches, squadrons: i.squadrons,
                lanes: snap?.tracker.status.isAvailable == true ? snap?.tracker.rows : nil,
                chatModels: i.chatModels, now: now),
            tokensHeader: OverviewTokensHeader.make(i.tokens),
            campaigns: OverviewCampaigns.build(i.campaigns))
    }

    /// Health shows only what the tiles do not: monitor and workbenches. (Checks
    /// and Git are tiles.)
    static func chips(snap: ProjectDashboardSnapshot?) -> [OverviewChip] {
        var out: [OverviewChip] = []
        if let m = snap?.health.project?.monitor {
            switch m.status {
            case "up", "ok": out.append(.init(id: "monitor", label: "\(WorkPane.monitor.title): URL up", systemImage: "checkmark.circle.fill", tone: .good, destination: .monitor))
            case "down": out.append(.init(id: "monitor", label: "\(WorkPane.monitor.title): URL down", systemImage: "xmark.octagon.fill", tone: .failed, destination: .monitor))
            default: out.append(.init(id: "monitor", label: "\(WorkPane.monitor.title): URL \(m.status)", systemImage: "questionmark.circle", destination: .monitor))
            }
        } else {
            out.append(.init(id: "monitor", label: "\(WorkPane.monitor.title): no saved result", systemImage: "questionmark.circle", destination: .monitor))
        }
        if let n = snap?.health.project?.workbenchCount {
            out.append(.init(id: "workbenches", label: n == 0 ? "No workbenches" : "\(n) workbenches", systemImage: "rectangle.stack"))
        } else {
            out.append(.init(id: "workbenches", label: "Workbenches unknown", systemImage: "questionmark.circle"))
        }
        return out
    }

    // MARK: Find

    /// "Find in Overview": keeps only rows whose text contains `query`
    /// (case-insensitive). An empty query returns the model unchanged. Vitals and
    /// charts are numbers, not text, and are left as they are.
    func filtered(by query: String) -> ProjectOverviewModel {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        guard !q.isEmpty else { return self }
        func has(_ parts: String?...) -> Bool { parts.contains { ($0 ?? "").lowercased().contains(q) } }
        var m = self
        if case .ok(let rows) = needsYou { m.needsYou = .ok(rows.filter { has($0.title, $0.detail, $0.kind) }) }
        if case .ok(let l) = agents {
            let rows = l.rows.filter { has($0.title, $0.task, $0.stateLabel, $0.stateNote) }
            m.agents = .ok(OverviewAgentList(rows: rows, hiddenCount: 0, older: nil))
        }
        if case .ok(var t) = agentTracker {
            t.rows = t.rows.filter { has($0.name, $0.agent, $0.model, $0.currentLine, $0.lastLine, $0.status.label) }
            m.agentTracker = .ok(t)
        }
        if case .ok(let l) = missions {
            m.missions = .ok(OverviewMissionList(rows: l.rows.filter { has($0.title, $0.status) }, hasMore: false))
        }
        if case .ok(let c) = changes {
            m.changes = .ok(OverviewChanges(
                finishedRuns: c.finishedRuns.filter { has($0.searchText) },
                news: c.news.filter { has($0.searchText) },
                collapsedCommits: c.collapsedCommits.filter { has($0.searchText) }))
        }
        return m
    }
}
