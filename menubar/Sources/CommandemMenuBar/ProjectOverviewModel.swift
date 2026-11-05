import Foundation

// Pure presentation logic for the Overview prototype (design render, not wired
// as the live tab). Every decision about unknown versus zero lives here so it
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
struct OverviewReceipt: Equatable, Decodable, Sendable {
    let project: String
    let task: String
    let reason: String
    let runID: String
    let finishedAt: String
    let agent: String?
    let model: String?
    let checkOutcome: String?
    let gate: GateStub?
    let kind: String?
    let diffStat: String?
    struct GateStub: Equatable, Decodable, Sendable { let status: String? }
    enum CodingKeys: String, CodingKey {
        case project, task, reason, agent, model, gate, kind
        case runID = "run_id", finishedAt = "finished_at", checkOutcome = "check_outcome"
        case diffStat = "diff_stat"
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
    /// `tokens --period 30d` total.est_cost_usd. A list-price estimate.
    var estCost30d: OverviewSource<Double>
    var commitDates: OverviewSource<[Date]>
    var checks: OverviewSource<[OverviewCheck]>
}

// MARK: Outcome classification (mirrors Debrief's gate reading)

enum OverviewOutcome: String, CaseIterable, Equatable, Sendable {
    case verified, unverified, failed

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

    private static let failedReasons: Set<String> = [
        "error", "quota_exhausted", "blocked", "gate-rejected", "gate-tampered",
        "gate-infrastructure-error", "budget"]
    private static let verifiedReasons: Set<String> = ["verified", "until"]
    private static let unverifiedReasons: Set<String> = [
        "done", "sentinel", "gate-vacuous", "gate-inconclusive", "max-turns", "stopped"]

    /// Verified means Debrief's gate state is "passed". Debrief counts a run's
    /// own passing verify command as passed too (source verify_command), so
    /// reason "verified" is verified here. A run with no gate record reads
    /// unverified, never success. nil: a reason this build does not know. It is
    /// counted separately and never folded into a bar.
    static func classify(reason: String, checkOutcome: String?, gateStatus: String?) -> OverviewOutcome? {
        if failedReasons.contains(reason) { return .failed }
        if verifiedReasons.contains(reason) || checkOutcome == "passed" || gateStatus == "passed" {
            return .verified
        }
        if unverifiedReasons.contains(reason) { return .unverified }
        return nil
    }

    static func classify(_ r: OverviewReceipt) -> OverviewOutcome? {
        classify(reason: r.reason, checkOutcome: r.checkOutcome, gateStatus: r.gate?.status)
    }
}

// MARK: Dates and day bins

enum OverviewDates {
    static func parse(_ text: String?) -> Date? {
        guard let text else { return nil }
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let d = f.date(from: text) { return d }
        return ISO8601DateFormatter().date(from: text)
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
    /// Runs whose reason this build cannot classify. Shown as a count, never drawn.
    let unclassified: Int
    var total: Int { bins.reduce(0) { $0 + $1.total } }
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
        for r in receipts {
            guard let at = OverviewDates.parse(r.finishedAt) else { unclassified += 1; continue }
            let day = calendar.startOfDay(for: at)
            guard day >= days[0] else { continue }
            switch OverviewOutcome.classify(r) {
            case .verified: v[day, default: 0] += 1
            case .unverified: u[day, default: 0] += 1
            case .failed: f[day, default: 0] += 1
            case nil: unclassified += 1
            }
        }
        return OverviewRunSeries(
            bins: days.map { OverviewRunBin(day: $0, verified: v[$0] ?? 0, unverified: u[$0] ?? 0, failed: f[$0] ?? 0) },
            unclassified: unclassified)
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
                                    detail: "No check results saved", systemImage: base.systemImage, unknown: true)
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
                                tone: fail > 0 ? .failed : .neutral, unknown: fail == 0 && pass == 0)
        }
    }

    static func uncommitted(_ git: OverviewGit?, why: String) -> OverviewTile {
        guard let git else {
            return OverviewTile(id: "uncommitted", label: "Uncommitted", value: "Unknown", detail: why,
                                systemImage: "pencil.line", unknown: true)
        }
        if !git.dirty {
            return OverviewTile(id: "uncommitted", label: "Uncommitted", value: "0",
                                detail: "Working tree clean", systemImage: "pencil.line")
        }
        if let n = git.dirtyFileCount {
            return OverviewTile(id: "uncommitted", label: "Uncommitted", value: "\(n)",
                                detail: n == 1 ? "file changed" : "files changed", systemImage: "pencil.line")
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
                                systemImage: "flag.checkered")
        }
    }

    static func runs7d(_ s: OverviewSource<[OverviewReceipt]>, now: Date,
                       calendar: Calendar = .current) -> OverviewTile {
        switch s {
        case .unavailable(let r):
            return OverviewTile(id: "runs", label: "Runs, 7 days", value: "Unknown", detail: r,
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
            return OverviewTile(id: "runs", label: "Runs, 7 days", value: "\(series.total)",
                                detail: parts.isEmpty ? "No finished runs" : parts.joined(separator: ", "),
                                systemImage: f > 0 ? "xmark.octagon.fill" : "play.circle",
                                tone: f > 0 ? .failed : .neutral)
        }
    }

    static func cost30d(_ s: OverviewSource<Double>) -> OverviewTile {
        switch s {
        case .unavailable(let r):
            return OverviewTile(id: "cost", label: "Est. cost, 30 days", value: "Unknown", detail: r,
                                systemImage: "dollarsign.circle", unknown: true)
        case .ok(let usd):
            if usd <= 0 {
                return OverviewTile(id: "cost", label: "Est. cost, 30 days", value: "None",
                                    detail: "No usage found", systemImage: "dollarsign.circle")
            }
            return OverviewTile(id: "cost", label: "Est. cost, 30 days", value: compactUSD(usd),
                                detail: "Estimate at list price, not an invoice", systemImage: "dollarsign.circle")
        }
    }

    static func compactUSD(_ v: Double) -> String {
        if v >= 1_000_000 { return String(format: "$%.1fM", v / 1_000_000) }
        if v >= 10_000 { return String(format: "$%.0fK", v / 1_000) }
        if v >= 1_000 { return String(format: "$%.1fK", v / 1_000) }
        return v >= 100 ? String(format: "$%.0f", v) : String(format: "$%.2f", v)
    }
}

// MARK: Agents

struct OverviewResult: Equatable {
    let outcome: OverviewOutcome?   // nil: recorded, but not classifiable
    let text: String
}

struct OverviewAgentRow: Equatable, Identifiable {
    let id: String
    let title: String
    let stateLabel: String
    let stateImage: String
    let stateTone: HomeTone
    let task: String?
    /// True when `task` is a stored label, not evidence of current work.
    let taskIsRecorded: Bool
    let result: OverviewResult?
    let count: Int
}

struct OverviewAgentList: Equatable {
    let rows: [OverviewAgentRow]
    let hiddenCount: Int
    /// Every lane and run supplied, folded rows counted individually.
    var totalCount: Int { rows.reduce(0) { $0 + $1.count } + hiddenCount }
}

enum OverviewAgents {
    static func describe(state raw: String) -> (label: String, image: String, tone: HomeTone) {
        switch raw {
        case "executing", "working", "running": return ("Working", "bolt.circle", .neutral)
        case "planning": return ("Planning", "doc.text", .neutral)
        case "queued": return ("Queued", "tray", .neutral)
        case "awaiting-approval", "waiting": return ("Waiting on you", "hand.raised.fill", .needsYou)
        case "done": return ("Done", "checkmark.circle", .neutral)
        case "failed": return ("Failed", "xmark.octagon.fill", .failed)
        case "killed": return ("Killed", "stop.circle", .neutral)
        case "idle": return ("Idle", "moon.zzz", .neutral)
        default: return ("Unknown (\(raw))", "questionmark.circle", .neutral)
        }
    }

    /// One row per lane or run. Identical task-less rows (same kind, agent, state)
    /// fold into one row with a count; a row with a task never folds.
    static func rows(_ tracker: [ProjectDashboardSnapshot.TrackerRow],
                     receipts: [OverviewReceipt]?, cap: Int = 6, now: Date) -> OverviewAgentList {
        var out: [OverviewAgentRow] = []
        var folded: [String: Int] = [:]
        for r in tracker {
            let st = describe(state: r.state)
            let agent = (r.agent?.isEmpty == false ? r.agent! : "Unknown agent")
            let task = r.currentTask ?? r.recordedTask
            let result = resultLine(for: r, receipts: receipts, now: now)
            if task == nil, result == nil {
                let key = "\(r.kind)|\(agent)|\(r.state)"
                if let at = folded[key] {
                    let old = out[at]
                    out[at] = OverviewAgentRow(id: old.id, title: old.title, stateLabel: old.stateLabel,
                                               stateImage: old.stateImage, stateTone: old.stateTone,
                                               task: nil, taskIsRecorded: false, result: nil, count: old.count + 1)
                } else {
                    folded[key] = out.count
                    out.append(OverviewAgentRow(
                        id: key, title: agent.capitalized + (r.kind == "lane" ? " lane" : " run"),
                        stateLabel: st.label, stateImage: st.image, stateTone: st.tone,
                        task: nil, taskIsRecorded: false, result: nil, count: 1))
                }
                continue
            }
            out.append(OverviewAgentRow(
                id: r.id, title: agent.capitalized + (r.kind == "lane" ? " lane" : " run"),
                stateLabel: st.label, stateImage: st.image, stateTone: st.tone,
                task: task, taskIsRecorded: r.currentTask == nil && r.recordedTask != nil,
                result: result, count: 1))
        }
        let shown = Array(out.prefix(cap))
        let hidden = out.dropFirst(cap).reduce(0) { $0 + $1.count }
        return OverviewAgentList(rows: shown, hiddenCount: hidden)
    }

    /// Last result only from an exact run identity (a receipt with the same run id,
    /// or the tracker's own last_completed). Never inferred from timing or project.
    static func resultLine(for r: ProjectDashboardSnapshot.TrackerRow,
                           receipts: [OverviewReceipt]?, now: Date) -> OverviewResult? {
        if let id = r.runID, let rc = receipts?.first(where: { $0.runID == id }) {
            let o = OverviewOutcome.classify(rc)
            return OverviewResult(outcome: o, text: (o?.label ?? "Result not classified")
                + age(rc.finishedAt, now: now))
        }
        if let lc = r.lastCompleted {
            let o = OverviewOutcome.classify(reason: lc.reason, checkOutcome: nil, gateStatus: nil)
            return OverviewResult(outcome: o, text: (o?.label ?? "Result not classified")
                + age(lc.finishedAt, now: now))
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

struct OverviewNeed: Equatable, Identifiable {
    let id: Int
    let title: String
    let detail: String?
}

enum OverviewNeeds {
    static func rows(_ values: [ProjectDashboardSnapshot.OpaqueValue]) -> [OverviewNeed] {
        values.enumerated().map { i, v in
            guard case .object(let o) = v else {
                return OverviewNeed(id: i, title: "An item needs you", detail: "Details were not supplied")
            }
            func str(_ k: String) -> String? { if case .string(let s)? = o[k], !s.isEmpty { return s }; return nil }
            return OverviewNeed(id: i, title: str("title") ?? "An item needs you",
                                detail: str("detail") ?? str("reason"))
        }
    }
}

enum OverviewChange: Equatable, Identifiable {
    case run(id: String, title: String, meta: String, outcome: OverviewOutcome?)
    case news(id: String, title: String, meta: String)
    var id: String {
        switch self {
        case .run(let id, _, _, _): return "run:" + id
        case .news(let id, _, _): return "news:" + id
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
    /// First readable line of a stored task, bounded. No inference.
    /// A run's row title. Autopilot task text is mostly a fixed environment
    /// preamble, so a task that starts with one is not a title: fall back to the
    /// recorded kind and diffstat, which are facts, and say nothing about the goal.
    static func runTitle(_ r: OverviewReceipt) -> String {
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
}

// MARK: The assembled model

struct ProjectOverviewModel: Equatable {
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
    var changes: OverviewSource<OverviewChanges>
    var chips: [OverviewChip]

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
            OverviewTiles.missions(i.missionCounts),
            OverviewTiles.runs7d(i.receipts, now: now, calendar: calendar),
            OverviewTiles.cost30d(i.estCost30d),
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
            guard let receipts else { return .unavailable("Run receipts could not be read. " + (i.receipts.reason ?? "")) }
            let finished: [OverviewChange] = receipts
                .compactMap { r in OverviewDates.parse(r.finishedAt).map { (r, $0) } }
                .sorted { $0.1 > $1.1 }
                .prefix(3)
                .map { r, _ in
                    .run(id: r.runID, title: OverviewText.runTitle(r),
                         meta: [r.agent?.capitalized, ProjectDashboardPresentation.age(r.finishedAt, now: now)]
                            .compactMap { $0 }.joined(separator: ", "),
                         outcome: OverviewOutcome.classify(r))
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
            title: i.project,
            branch: gitFacts?.branch,
            savedLine: snap.flatMap { ProjectDashboardPresentation.age($0.observedAt, now: now) }
                .map { "Saved data, read \($0)" } ?? (snap == nil ? "Saved data could not be read" : nil),
            tiles: tiles, needsYou: needs, agents: agents, missions: missions,
            commits: commits, runs: runs, changes: changes,
            chips: chips(i, snap: snap, git: gitFacts, gitWhy: gitWhy))
    }

    static func chips(_ i: ProjectOverviewInputs, snap: ProjectDashboardSnapshot?,
                      git: OverviewGit?, gitWhy: String) -> [OverviewChip] {
        var out: [OverviewChip] = []
        // Checks
        switch i.checks {
        case .unavailable: out.append(.init(id: "checks", label: "Checks unknown", systemImage: "questionmark.circle"))
        case .ok(let list):
            let fail = list.filter { $0.ok == false }.count
            if list.isEmpty { out.append(.init(id: "checks", label: "No checks saved", systemImage: "minus.circle")) }
            else if fail > 0 { out.append(.init(id: "checks", label: fail == 1 ? "1 check failing" : "\(fail) checks failing", systemImage: "xmark.octagon.fill", tone: .failed)) }
            else if list.contains(where: { $0.ok == nil }) { out.append(.init(id: "checks", label: "Checks partly unknown", systemImage: "questionmark.circle")) }
            else { out.append(.init(id: "checks", label: "Checks passing", systemImage: "checkmark.circle.fill", tone: .good)) }
        }
        // Monitor
        if let m = snap?.health.project?.monitor {
            switch m.status {
            case "up", "ok": out.append(.init(id: "monitor", label: "Monitor up", systemImage: "checkmark.circle.fill", tone: .good))
            case "down": out.append(.init(id: "monitor", label: "Monitor down", systemImage: "xmark.octagon.fill", tone: .failed))
            default: out.append(.init(id: "monitor", label: "Monitor \(m.status)", systemImage: "questionmark.circle"))
            }
        } else {
            out.append(.init(id: "monitor", label: "Monitor: no saved result", systemImage: "questionmark.circle"))
        }
        // Git
        if let g = git {
            var parts = [g.branch]
            parts.append(g.dirty ? (g.dirtyFileCount.map { "\($0) uncommitted" } ?? "uncommitted changes") : "clean")
            out.append(.init(id: "git", label: parts.joined(separator: ", "), systemImage: "arrow.triangle.branch"))
        } else {
            out.append(.init(id: "git", label: "Git unknown", systemImage: "questionmark.circle"))
        }
        // Workbenches
        if let n = snap?.health.project?.workbenchCount {
            out.append(.init(id: "workbenches", label: n == 0 ? "No workbenches" : "\(n) workbenches",
                             systemImage: "rectangle.stack"))
        } else {
            out.append(.init(id: "workbenches", label: "Workbenches unknown", systemImage: "questionmark.circle"))
        }
        return out
    }
}
