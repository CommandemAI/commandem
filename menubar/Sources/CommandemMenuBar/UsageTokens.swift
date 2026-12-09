import Foundation

// The Usage pane's data layer: what `commandem tokens --all-agents
// --archive-only --json` returns (tokens per day, project, model, account from
// every agent archive Commandem can read, plus per-run and per-Mission figures
// from finished-run receipts), and the PURE functions that turn it into the
// pane's tiles, chart days and table rows. No view code lives here, so every
// rule below is unit-tested.
//
// Honesty rules the Go side states and this file keeps:
//   - a number the source did not report is nil ("unknown"), never 0;
//   - Claude dollars are a list-price estimate, Codex/Gemini dollars are
//     unknown, and there is no blended total;
//   - run tokens (receipts: input + output) are a different basis from the
//     archive total (four buckets), so they are never added to it.

// MARK: - Tolerant scalars

protocol UsageDefaultValue { init() }
extension Int64: UsageDefaultValue {}
extension Int: UsageDefaultValue {}
extension Double: UsageDefaultValue {}
extension String: UsageDefaultValue {}
extension Bool: UsageDefaultValue {}

/// A scalar that decodes to its zero value when the key is missing or has an
/// unexpected type, so one drifted field degrades one number, never the pane.
@propertyWrapper
struct UsageTol<T: Decodable & UsageDefaultValue>: Decodable {
    var wrappedValue: T
    init(wrappedValue: T) { self.wrappedValue = wrappedValue }
    init(from decoder: Decoder) throws {
        wrappedValue = (try? decoder.singleValueContainer().decode(T.self)) ?? T()
    }
}
extension UsageTol: Equatable where T: Equatable {}
extension KeyedDecodingContainer {
    func decode<T>(_ type: UsageTol<T>.Type, forKey key: Key) throws -> UsageTol<T> {
        try decodeIfPresent(type, forKey: key) ?? UsageTol(wrappedValue: T())
    }
}

/// Missing, negative or malformed numeric evidence is unknown. Keeping this
/// separate from tolerant text/bools prevents format drift inventing a zero.
@propertyWrapper
struct UsageNumber<T: Decodable & Numeric & Comparable>: Decodable, Equatable {
    var wrappedValue: T?
    init(wrappedValue: T?) {
        self.wrappedValue = wrappedValue.flatMap { $0 >= .zero ? $0 : nil }
    }
    init(from decoder: Decoder) throws {
        let value = try? decoder.singleValueContainer().decode(T.self)
        self.init(wrappedValue: value)
    }
}
extension KeyedDecodingContainer {
    func decode<T>(_ type: UsageNumber<T>.Type, forKey key: Key) throws -> UsageNumber<T> {
        try decodeIfPresent(type, forKey: key) ?? UsageNumber(wrappedValue: nil)
    }
}

// MARK: - Wire models

enum UsageTokens {
    struct AgentDay: Decodable, Equatable {
        @UsageTol var provider: String
        @UsageNumber var tokens: Int64?
        @UsageNumber var cacheRead: Int64?
        enum CodingKeys: String, CodingKey { case provider, tokens, cacheRead = "cache_read_tokens" }
    }

    struct Day: Decodable, Equatable {
        @UsageTol var day: String
        @UsageNumber var tokens: Int64?
        @UsageNumber var cacheRead: Int64?
        var byAgent: [AgentDay]?
        enum CodingKeys: String, CodingKey { case day, tokens, cacheRead = "cache_read_tokens", byAgent = "by_agent" }
    }

    struct ProjectRow: Decodable, Equatable {
        @UsageTol var project: String
        @UsageNumber var tokens: Int64?
        @UsageNumber var cacheReadShare: Double?
        @UsageNumber var claudeCost: Double?
        @UsageNumber var events: Int?
        @UsageNumber var transcripts: Int?
        var lastActivity: String?
        enum CodingKeys: String, CodingKey {
            case project, tokens, events, transcripts
            case cacheReadShare = "cache_read_share", claudeCost = "claude_est_cost_usd", lastActivity = "last_activity"
        }
    }

    struct ModelRow: Decodable, Equatable {
        @UsageTol var provider: String
        @UsageTol var model: String
        @UsageNumber var tokens: Int64?
        @UsageNumber var cacheReadShare: Double?
        @UsageNumber var events: Int?
        @UsageNumber var estCost: Double?
        var lastActivity: String?
        enum CodingKeys: String, CodingKey {
            case provider, model, tokens, events
            case cacheReadShare = "cache_read_share", estCost = "est_cost_usd", lastActivity = "last_activity"
        }
    }

    struct AccountRow: Decodable, Equatable {
        @UsageTol var provider: String
        @UsageTol var profile: String
        @UsageNumber var tokens: Int64?
        @UsageNumber var cacheReadShare: Double?
        @UsageNumber var events: Int?
        @UsageNumber var transcripts: Int?
        @UsageNumber var estCost: Double?
        var lastActivity: String?
        enum CodingKeys: String, CodingKey {
            case provider, profile, tokens, events, transcripts
            case cacheReadShare = "cache_read_share", estCost = "est_cost_usd", lastActivity = "last_activity"
        }
    }

    struct Coverage: Decodable, Equatable {
        @UsageTol var provider: String
        @UsageTol var profile: String
        @UsageTol var evidence: String
        @UsageTol var partial: Bool
        @UsageTol var filesPending: Int
        @UsageTol var filesUnreadable: Int
        @UsageTol var linesSkipped: Int
        var gaps: [String]?
        enum CodingKeys: String, CodingKey { case provider, profile, evidence, partial, gaps, filesPending = "files_pending"
            case filesUnreadable = "files_unreadable", linesSkipped = "lines_skipped" }
    }

    struct Total: Decodable, Equatable {
        @UsageNumber var tokens: Int64?
        @UsageNumber var cacheReadShare: Double?
        @UsageNumber var transcripts: Int?
        enum CodingKeys: String, CodingKey { case tokens, transcripts, cacheReadShare = "cache_read_share" }
    }

    struct Cache: Decodable, Equatable {
        @UsageTol var cold: Bool
        @UsageTol var cacheOnly: Bool
        @UsageNumber var filesPending: Int?
        // elapsed_ms is deliberately not decoded: it changes on every run and
        // would make an unchanged report compare unequal (a re-render per poll).
        enum CodingKeys: String, CodingKey {
            case cold, cacheOnly = "cache_only", filesPending = "files_pending"
        }
    }

    struct Unattributed: Decodable, Equatable {
        @UsageNumber var tokens: Int64?
    }

    struct Archive: Decodable, Equatable {
        var total: Total?
        @UsageNumber var estCostUSD: Double?
        var daily: [Day]?
        @UsageTol var dailyTZ: String
        var byAgent: [AgentDay]?
        var byProject: [ProjectRow]?
        var byModel: [ModelRow]?
        var byAccount: [AccountRow]?
        var coverage: [Coverage]?
        var cache: Cache?
        var unattributed: Unattributed?
        @UsageTol var evidence: String
        @UsageTol var costNote: String
        var notes: [String]?
        enum CodingKeys: String, CodingKey {
            case total, daily, coverage, cache, unattributed, evidence, notes
            case estCostUSD = "est_cost_usd", dailyTZ = "daily_tz", byProject = "by_project", byAgent = "by_agent"
            case byModel = "by_model", byAccount = "by_account", costNote = "cost_note"
        }
    }

    struct ReceiptRun: Decodable, Equatable {
        @UsageTol var runID: String
        @UsageTol var project: String
        @UsageTol var task: String
        @UsageTol var agent: String
        @UsageTol var model: String
        @UsageTol var account: String
        @UsageTol var missionRef: String
        @UsageNumber var tokens: Int64?
        @UsageNumber var costUSD: Double?
        @UsageNumber var turns: Int?
        @UsageNumber var durationS: Int?
        var finishedAt: String?
        enum CodingKeys: String, CodingKey {
            case project, task, agent, model, account, tokens, turns
            case runID = "run_id", missionRef = "mission_ref", costUSD = "cost_usd"
            case durationS = "duration_s", finishedAt = "finished_at"
        }
    }

    struct ReceiptMission: Decodable, Equatable {
        @UsageTol var missionRef: String
        @UsageTol var title: String
        @UsageTol var project: String
        @UsageNumber var runs: Int?
        @UsageNumber var tokens: Int64?
        @UsageTol var runsWithoutTokens: Int
        @UsageNumber var costUSD: Double?
        @UsageTol var runsWithoutCost: Int
        @UsageNumber var turns: Int?
        @UsageNumber var durationS: Int?
        @UsageTol var latestTask: String
        enum CodingKeys: String, CodingKey {
            case title, project, runs, tokens, turns
            case missionRef = "mission_ref", runsWithoutTokens = "runs_without_tokens"
            case costUSD = "cost_usd", runsWithoutCost = "runs_without_cost"
            case durationS = "duration_s", latestTask = "latest_task"
        }
    }

    struct ReceiptProject: Decodable, Equatable {
        @UsageTol var project: String
        @UsageNumber var runs: Int?
        @UsageNumber var tokens: Int64?
        @UsageNumber var costUSD: Double?
        @UsageNumber var turns: Int?
        @UsageNumber var durationS: Int?
        enum CodingKeys: String, CodingKey {
            case project, runs, tokens, turns
            case costUSD = "cost_usd", durationS = "duration_s"
        }
    }

    struct Receipts: Decodable, Equatable {
        @UsageTol var evidence: String
        @UsageTol var truncated: Bool
        @UsageNumber var inWindow: Int?
        @UsageTol var runsListed: Int
        var byMission: [ReceiptMission]?
        var byProject: [ReceiptProject]?
        var byRun: [ReceiptRun]?
        var notes: [String]?
        enum CodingKeys: String, CodingKey {
            case evidence, truncated, notes
            case inWindow = "in_window", runsListed = "runs_listed"
            case byMission = "by_mission", byProject = "by_project", byRun = "by_run"
        }
    }

    struct Report: Decodable, Equatable {
        var allAgents: Archive?
        var receipts: Receipts?
        enum CodingKeys: String, CodingKey { case allAgents = "all_agents", receipts }
    }

    // MARK: - Period and request

    enum Period: String, CaseIterable, Identifiable {
        case today, week, month, all
        var id: String { rawValue }
        var label: String {
            switch self {
            case .today: return "Today"
            case .week: return "7 days"
            case .month: return "30 days"
            case .all: return "All"
            }
        }
        /// nil = no `--period` (all time).
        var cliValue: String? {
            switch self {
            case .today: return "today"
            case .week: return "7d"
            case .month: return "30d"
            case .all: return nil
            }
        }
    }

    /// `cacheOnly` reads no transcript (about 1.4 s on a 17,000-file fleet,
    /// always safe); the full call parses what changed (about 1.4 s warm, about
    /// 16 s on a first run).
    static func arguments(period: Period, project: String?, cacheOnly: Bool) -> [String] {
        var args = ["tokens"]
        if let project, !project.isEmpty { args.append(project) }
        args += ["--all-agents", "--archive-only"]
        if cacheOnly { args.append("--cache-only") }
        if let p = period.cliValue { args += ["--period", p] }
        args.append("--json")
        return args
    }

    static func decode(_ json: String) -> Report? {
        guard let data = json.data(using: .utf8) else { return nil }
        return decodeJSON(Report.self, from: data, context: "usage tokens")
    }

    // MARK: - Loading

    enum Load: Equatable {
        /// Nothing yet. `pending` is true while the first transcript read is
        /// still running (a cold cache can take many seconds).
        case loading
        /// `partial`: some transcripts had no cache entry yet, so the numbers
        /// are a lower bound until the full read lands.
        case ready(Report, partial: Bool, at: Date)
        case failed(String)
    }

    private static let cache = CommandemCache<Report>(freshWindow: 90, limit: 12)

    static func cacheKey(_ period: Period, _ project: String?, commandemPath: String? = nil) -> String { "\(commandemPath ?? "")|\(period.rawValue)|\(project ?? "")" }

    static func cachedReport(period: Period, project: String?, commandemPath: String? = nil) -> Report? {
        cache.cached(cacheKey(period, project, commandemPath: commandemPath))?.value
    }

    /// The pane's two-step read. `onPartial` is called with the cache-only
    /// numbers as soon as they exist; the return value is the full read, or the
    /// reason it failed. Both subprocesses run off the main thread.
    static func fetch(commandemPath: String?, period: Period, project: String?,
                      onPartial: @escaping @MainActor (Report) async -> Void) async -> Result<Report, UsageLoadError> {
        let lifetime = UsageReadLifetime()
        return await withTaskCancellationHandler {
            guard !Task.isCancelled else { return .failure(.cancelled) }
            let result = await UsageTokenRead.shared.load(commandemPath: commandemPath, period: period, project: project) { report in
                guard lifetime.active else { return }
                await onPartial(report)
            }
            guard lifetime.active, !Task.isCancelled else { return .failure(.cancelled) }
            return result
        } onCancel: { lifetime.cancel() }
    }

    fileprivate static func read(commandemPath: String?, period: Period, project: String?,
                                 onPartial: @escaping @MainActor (Report) async -> Void) async -> Result<Report, UsageLoadError> {
        let key = cacheKey(period, project, commandemPath: commandemPath)
        if let hit = cache.cached(key), hit.fresh { return .success(hit.value) }
        #if DEBUG
        // Debug harness seam (live snapshots): render a recorded `tokens
        // --all-agents --archive-only --json` output through the same decode
        // and views, for when the installed CLI predates the flag. Never in a
        // release build.
        if let path = ProcessInfo.processInfo.environment["COMMANDEM_USAGE_TOKENS_JSON"],
           let text = try? String(contentsOfFile: path, encoding: .utf8) {
            if let report = decode(text), report.allAgents != nil { cache.set(key, report); return .success(report) }
            return .failure(.command("COMMANDEM_USAGE_TOKENS_JSON did not decode."))
        }
        #endif
        var sawPartial = false
        let quick = await CommandemExec.capture(commandemPath: commandemPath,
                                                arguments(period: period, project: project, cacheOnly: true),
                                                timeout: 30)
        if quick.ok {
            let decoded = await Task.detached(priority: .utility) { decode(quick.output) }.value
            if let r = decoded, r.allAgents != nil {
                if let pending = r.allAgents?.cache?.filesPending, pending == 0 {
                    // Cache-only inventories changed files. With none pending,
                    // this is the same current report the full read would give.
                    cache.set(key, r)
                    return .success(r)
                }
                sawPartial = true
                await onPartial(r)
            }
        }
        if Task.isCancelled { return .failure(.cancelled) }
        let full = await CommandemExec.capture(commandemPath: commandemPath,
                                               arguments(period: period, project: project, cacheOnly: false),
                                               timeout: 300)
        if Task.isCancelled { return .failure(.cancelled) }
        guard full.ok else {
            return .failure(.command(UsageLoadError.explain(stderr: full.stderr, output: full.output, sawPartial: sawPartial)))
        }
        let decoded = await Task.detached(priority: .utility) { decode(full.output) }.value
        guard let report = decoded, report.allAgents != nil else {
            return .failure(.command("Commandem returned data this app could not read. Update the app and the command line together."))
        }
        cache.set(key, report)
        return .success(report)
    }
}

/// Consumers may disappear while a shared local archive read is still running.
/// Cancellation fences their callbacks, without canceling another pane's read.
final class UsageReadLifetime: @unchecked Sendable {
    private let lock = NSLock()
    private var cancelled = false
    var active: Bool { lock.lock(); defer { lock.unlock() }; return !cancelled }
    func cancel() { lock.lock(); defer { lock.unlock() }; cancelled = true }
}

/// In-progress requests share Usage's existing read and persistent report cache.
/// A joining pane stays pending until completion; only the initiating consumer
/// receives the intermediate cached report, so no stale partial can arrive late.
private actor UsageTokenRead {
    static let shared = UsageTokenRead()
    private var jobs: [String: Task<Result<UsageTokens.Report, UsageLoadError>, Never>] = [:]

    func load(commandemPath: String?, period: UsageTokens.Period, project: String?,
              onPartial: @escaping @MainActor (UsageTokens.Report) async -> Void) async -> Result<UsageTokens.Report, UsageLoadError> {
        let key = UsageTokens.cacheKey(period, project, commandemPath: commandemPath)
        if let current = jobs[key] { return await current.value }
        let job = Task.detached(priority: .utility) {
            await UsageTokens.read(commandemPath: commandemPath, period: period, project: project, onPartial: onPartial)
        }
        jobs[key] = job
        let result = await job.value
        jobs[key] = nil
        return result
    }
}

enum UsageLoadError: Error, Equatable {
    case cancelled
    case command(String)

    var message: String {
        switch self {
        case .cancelled: return "Cancelled."
        case .command(let m): return m
        }
    }

    static func explain(stderr: String, output: String, sawPartial: Bool) -> String {
        let text = (stderr.isEmpty ? output : stderr).trimmingCharacters(in: .whitespacesAndNewlines)
        // An older installed commandem does not know --archive-only.
        if text.contains("unknown flag") || text.contains("archive-only") {
            return "The installed commandem is older than this app (it lacks tokens --archive-only). Update the command line, then reload."
        }
        let first = text.split(separator: "\n").first.map(String.init) ?? ""
        let base = first.isEmpty ? "The usage read did not finish." : first
        return sawPartial ? base + " The numbers shown before it failed were a partial read and have been removed." : base
    }
}

// MARK: - Pure presentation

enum UsageFormat {
    /// 1,284 / 12.9K / 4.2M / 83.1B. Under 10,000 in full, then compact.
    static func tokens(_ n: Int64) -> String {
        let v = Double(n)
        switch abs(n) {
        case ..<10_000: return n.formatted(.number.grouping(.automatic))
        case ..<1_000_000: return String(format: "%.1fK", v / 1e3)
        case ..<1_000_000_000: return String(format: "%.1fM", v / 1e6)
        default: return String(format: "%.1fB", v / 1e9)
        }
    }

    static func tokensOrUnknown(_ n: Int64?) -> String { n.map(tokens) ?? "unknown" }

    static func percent(_ share: Double) -> String { String(format: "%.0f%%", share * 100) }

    static func dollars(_ d: Double) -> String {
        d >= 1000 ? String(format: "$%.1fK", d / 1000) : (d >= 100 ? String(format: "$%.0f", d) : String(format: "$%.2f", d))
    }

    static func duration(_ seconds: Int) -> String {
        if seconds < 60 { return "\(seconds)s" }
        if seconds < 3600 { return "\(seconds / 60)m \(seconds % 60)s" }
        return "\(seconds / 3600)h \((seconds % 3600) / 60)m"
    }

    /// "claude" -> "Claude"; an agent the app does not know keeps its own id.
    static func agent(_ provider: String) -> String {
        switch ProviderIdentityPalette.Identity(rawValue: provider) {
        case .claude?: return AgentIconKind.claude.displayName
        case .codex?: return AgentIconKind.codex.displayName
        case .gemini?: return AgentIconKind.gemini.displayName
        case .antigravity?: return AgentIconKind.antigravity.displayName
        case .copilot?: return AgentIconKind.copilot.displayName
        default: return provider.isEmpty ? "Unknown agent" : provider
        }
    }

    /// Model ids keep their own name; an empty id (the transcript never named
    /// one) is said so rather than guessed.
    static func model(_ id: String) -> String { id.isEmpty ? "Model not recorded" : id }
}

/// One day of the chart, after bucketing: the label, the per-agent split in the
/// fixed agent order, and the total.
struct UsageChartDay: Equatable, Identifiable, Sendable {
    var id: String { key }
    let key: String            // first day of the bucket, YYYY-MM-DD
    let label: String          // "Nov 5" or "Nov 3 week"
    let perAgent: [String: Int64]
    let cacheRead: Int64
    var total: Int64 { perAgent.values.reduce(0, +) }
}

enum UsageChart {
    static func numericIssue(_ daily: [UsageTokens.Day]?) -> String? {
        guard let daily else { return "Daily usage is unknown; dated records were not reported." }
        if daily.contains(where: { $0.tokens == nil || $0.cacheRead == nil ||
            ($0.byAgent ?? []).contains(where: { $0.tokens == nil || $0.cacheRead == nil }) }) {
            return "Daily usage is unknown; some numeric fields could not be read."
        }
        return nil
    }

    /// Agents in their fixed stacking order (also their fixed colour slots).
    /// An agent outside this list is appended in name order and drawn grey, so
    /// a future provider never silently takes another agent's colour.
    static let knownAgents = ["claude", "codex", "gemini"]

    static func agents(in days: [UsageChartDay]) -> [String] {
        var seen = Set<String>()
        for d in days { for (k, v) in d.perAgent where v > 0 { seen.insert(k) } }
        let known = knownAgents.filter(seen.contains)
        let extra = seen.subtracting(knownAgents).sorted()
        return known + extra
    }

    private static func calendar(_ tz: String) -> Calendar {
        var c = Calendar(identifier: .gregorian)
        c.timeZone = TimeZone(identifier: tz) ?? .current
        return c
    }

    private static func parse(_ day: String, _ cal: Calendar) -> Date? {
        let p = day.split(separator: "-").compactMap { Int($0) }
        guard p.count == 3 else { return nil }
        return cal.date(from: DateComponents(year: p[0], month: p[1], day: p[2]))
    }

    private static func key(_ d: Date, _ cal: Calendar) -> String {
        let c = cal.dateComponents([.year, .month, .day], from: d)
        return String(format: "%04d-%02d-%02d", c.year ?? 0, c.month ?? 0, c.day ?? 0)
    }

    /// Makes the series contiguous: a day with no usage in the archives that
    /// were read is drawn as zero (the sources are named elsewhere; an unread
    /// agent is never zero-filled, it is listed as not read). The range runs
    /// from the period start (or the first day with usage, for All) to today,
    /// and past `maxBars` days it groups by calendar week so bars stay at least
    /// a few points wide.
    static func days(_ daily: [UsageTokens.Day], period: UsageTokens.Period, tz: String,
                     now: Date = Date(), maxBars: Int = 62) -> [UsageChartDay] {
        guard numericIssue(daily) == nil else { return [] }
        let cal = calendar(tz.isEmpty || tz == "Local" ? TimeZone.current.identifier : tz)
        let today = cal.startOfDay(for: now)
        let byKey = Dictionary(daily.map { ($0.day, $0) }, uniquingKeysWith: { first, _ in first })
        var start: Date?
        switch period {
        case .today: start = today
        case .week: start = cal.date(byAdding: .day, value: -7, to: today)
        case .month: start = cal.date(byAdding: .day, value: -30, to: today)
        case .all:
            start = daily.compactMap { parse($0.day, cal) }.min()
        }
        guard let first = start else { return [] }
        var out: [UsageChartDay] = []
        var d = first
        let fmt = DateFormatter(); fmt.calendar = cal; fmt.timeZone = cal.timeZone; fmt.dateFormat = "MMM d"
        while d <= today {
            let k = key(d, cal)
            let row = byKey[k]
            var per: [String: Int64] = [:]
            for a in row?.byAgent ?? [] { per[a.provider, default: 0] += a.tokens ?? 0 }
            out.append(UsageChartDay(key: k, label: fmt.string(from: d), perAgent: per, cacheRead: row?.cacheRead ?? 0))
            guard let next = cal.date(byAdding: .day, value: 1, to: d) else { break }
            d = next
        }
        guard out.count > maxBars else { return out }
        // Group by week (weeks start on the calendar's first weekday).
        var weeks: [UsageChartDay] = []
        var bucketKey = ""; var per: [String: Int64] = [:]; var cache: Int64 = 0; var label = ""
        func flush() {
            if !bucketKey.isEmpty { weeks.append(UsageChartDay(key: bucketKey, label: label + " week", perAgent: per, cacheRead: cache)) }
            per = [:]; cache = 0
        }
        for day in out {
            guard let date = parse(day.key, cal) else { continue }
            let wk = cal.dateInterval(of: .weekOfYear, for: date)?.start ?? date
            let wkKey = key(wk, cal)
            if wkKey != bucketKey { flush(); bucketKey = wkKey; label = fmt.string(from: wk) }
            for (a, v) in day.perAgent { per[a, default: 0] += v }
            cache += day.cacheRead
        }
        flush()
        return weeks
    }

    /// A round axis maximum at or above `value`: 1, 2, 2.5, 5 x 10^n.
    static func niceMax(_ value: Int64) -> Int64 {
        guard value > 0 else { return 1 }
        let v = Double(value)
        let mag = pow(10, floor(log10(v)))
        for m in [1.0, 2.0, 2.5, 5.0, 10.0] where m * mag >= v { return Int64(m * mag) }
        return Int64(10 * mag)
    }
}

// MARK: - Tiles

struct UsageTile: Equatable, Identifiable {
    var id: String { label }
    let label: String
    let value: String
    let note: String
}

enum UsageTiles {
    static func make(_ report: UsageTokens.Report) -> [UsageTile] {
        let a = report.allAgents
        let total = a?.total
        let tokens = UsageFormat.tokensOrUnknown(total?.tokens)
        let cache = (total?.tokens ?? 0) > 0 ? total?.cacheReadShare.map(UsageFormat.percent) ?? "unknown" : "unknown"
        var runsValue = "unknown", runsNote = "Work Commandem dispatched; chats you started yourself are not counted."
        if let r = report.receipts {
            if r.evidence == "reported", !r.truncated, let n = r.inWindow { runsValue = "\(n)" }
            else if (r.evidence == "partial" || r.truncated), let n = r.inWindow, n > 0 { runsValue = "at least \(n)" }
            if r.evidence != "reported" || r.truncated { runsNote += " Receipt data is incomplete; this is not a complete run count." }
            if r.truncated { runsNote += " The receipt log is full, so older runs may be missing." }
        }
        var cost = "unknown", costNote = "Claude only, at list price. Codex and Gemini dollars are unknown."
        if let c = a?.estCostUSD { cost = UsageFormat.dollars(c) } else { costNote = "Claude cost unknown. Codex and Gemini dollars are unknown." }
        let agents = Set((a?.daily ?? []).flatMap { ($0.byAgent ?? []).map(\.provider) })
        let basis = agents.isEmpty ? "" : " across " + UsageChart.knownAgents.filter(agents.contains).map(UsageFormat.agent).joined(separator: ", ")
        return [
            UsageTile(label: "All-agents tokens", value: tokens, note: "Input, cache and output" + basis + "."),
            UsageTile(label: "Cache share", value: cache, note: "Share of all tokens read from the prompt cache."),
            UsageTile(label: "Agent work", value: runsValue, note: runsNote),
            UsageTile(label: "Claude list-price estimate", value: cost, note: costNote),
        ]
    }
}

// MARK: - Tables

enum UsageDimension: String, CaseIterable, Identifiable {
    case project, mission, run, model, account
    var id: String { rawValue }
    var label: String {
        switch self {
        case .project: return "Project"
        case .mission: return "Mission or task"
        case .run: return "Run"
        case .model: return "Model"
        case .account: return "Account"
        }
    }
    /// Missions and runs come from receipts (a different token basis).
    var fromReceipts: Bool { self == .mission || self == .run }
}

enum UsageSort: String, CaseIterable, Identifiable {
    case tokens, cache, cost, name
    var id: String { rawValue }
    var label: String {
        switch self {
        case .tokens: return "Tokens"
        case .cache: return "Cache share"
        case .cost: return "Cost"
        case .name: return "Name"
        }
    }
}

struct UsageRow: Equatable, Identifiable {
    let id: String
    let name: String
    let subtitle: String
    /// nil = unknown (never 0).
    let tokens: Int64?
    /// nil = not applicable or unknown for this source.
    let cacheShare: Double?
    let cost: Double?
    /// What "cost" means when nil: unknown (no price table / not reported).
    let detail: String
    /// An existing route for this row, or nil.
    let destination: URL?
}

enum UsageTable {
    static func rows(_ dim: UsageDimension, report: UsageTokens.Report) -> [UsageRow] {
        let a = report.allAgents
        switch dim {
        case .project:
            let runsByProject = Dictionary((report.receipts?.byProject ?? []).map { ($0.project, $0) }, uniquingKeysWith: { first, _ in first })
            return (a?.byProject ?? []).map { p in
                var detail = p.events.map { "\($0.formatted()) events" } ?? "Events unknown"
                if let r = runsByProject[p.project] { detail += r.runs.map { " · \($0) run\($0 == 1 ? "" : "s")" } ?? " · Run count unknown" }
                return UsageRow(id: "p|" + p.project, name: p.project, subtitle: "", tokens: p.tokens,
                                cacheShare: (p.tokens ?? 0) > 0 ? p.cacheReadShare : nil,
                                cost: (p.claudeCost ?? 0) > 0 ? p.claudeCost : nil, detail: detail,
                                destination: openURL(project: p.project))
            }
        case .model:
            return (a?.byModel ?? []).map { m in
                UsageRow(id: "m|\(m.provider)|\(m.model)", name: UsageFormat.model(m.model),
                         subtitle: UsageFormat.agent(m.provider), tokens: m.tokens,
                         cacheShare: (m.tokens ?? 0) > 0 ? m.cacheReadShare : nil, cost: m.estCost,
                         detail: m.events.map { "\($0.formatted()) events" } ?? "Events unknown", destination: nil)
            }
        case .account:
            return (a?.byAccount ?? []).map { c in
                UsageRow(id: "a|\(c.provider)|\(c.profile)",
                         name: c.profile.isEmpty ? "default" : c.profile,
                         subtitle: UsageFormat.agent(c.provider), tokens: c.tokens,
                         cacheShare: (c.tokens ?? 0) > 0 ? c.cacheReadShare : nil, cost: c.estCost,
                         detail: c.transcripts.map { "\($0.formatted()) transcripts" } ?? "Transcripts unknown", destination: nil)
            }
        case .mission:
            return (report.receipts?.byMission ?? []).map { m in
                let tied = !m.missionRef.isEmpty
                var bits = [m.runs.map { "\($0) run\($0 == 1 ? "" : "s")" } ?? "Run count unknown"]
                if let t = m.turns { bits.append("\(t) turns") }
                if let d = m.durationS { bits.append(UsageFormat.duration(d)) }
                if m.runsWithoutTokens > 0 { bits.append("\(m.runsWithoutTokens) reported no tokens") }
                if m.runsWithoutCost > 0, m.costUSD != nil {
                    if let runs = m.runs, runs >= m.runsWithoutCost {
                        bits.insert("Partial cost: \(runs - m.runsWithoutCost) of \(runs) runs", at: 0)
                    } else {
                        bits.insert("Partial cost: some runs have no price", at: 0)
                    }
                }
                let name = tied ? (m.title.isEmpty ? m.missionRef : m.title) : "Not tied to a Mission"
                return UsageRow(id: "mi|" + m.missionRef, name: name,
                                subtitle: tied ? (m.title.isEmpty ? "" : m.missionRef) : "",
                                tokens: m.tokens, cacheShare: nil, cost: m.costUSD,
                                detail: bits.joined(separator: " · "),
                                destination: tied ? roadmapURL(m.missionRef) : nil)
            }
        case .run:
            return (report.receipts?.byRun ?? []).map { r in
                var bits: [String] = []
                if let t = r.turns { bits.append("\(t) turns") }
                if let d = r.durationS { bits.append(UsageFormat.duration(d)) }
                if bits.isEmpty { bits.append("turns and duration not recorded") }
                let label = r.task.isEmpty ? "(no task text)" : r.task
                return UsageRow(id: "r|" + (r.runID.isEmpty ? "\(r.project)|\(r.finishedAt ?? "")|\(r.task)" : r.runID),
                                name: label, subtitle: r.project, tokens: r.tokens, cacheShare: nil,
                                cost: r.costUSD, detail: bits.joined(separator: " · "),
                                destination: r.runID.isEmpty ? nil : URL(string: "commandem://debrief/" + r.runID))
            }
        }
    }

    static func sorted(_ rows: [UsageRow], by sort: UsageSort, descending: Bool) -> [UsageRow] {
        func key(_ r: UsageRow) -> Double? {
            switch sort {
            case .tokens: return r.tokens.map(Double.init)
            case .cache: return r.cacheShare
            case .cost: return r.cost
            case .name: return nil
            }
        }
        return rows.sorted { l, r in
            if sort == .name {
                let c = l.name.localizedCaseInsensitiveCompare(r.name)
                if c != .orderedSame { return descending ? c == .orderedDescending : c == .orderedAscending }
                return l.id < r.id
            }
            // Unknown sorts last in either direction: it is not a small number.
            switch (key(l), key(r)) {
            case let (a?, b?):
                if a != b { return descending ? a > b : a < b }
                return l.id < r.id
            case (nil, nil): return l.id < r.id
            case (_?, nil): return true
            case (nil, _?): return false
            }
        }
    }

    static func openURL(project: String) -> URL? {
        guard let enc = project.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) else { return nil }
        return URL(string: "commandem://open/" + enc)
    }

    /// `Project@m-xxxxxxxx` -> the durable Mission deep link; a legacy
    /// `Project#N` ref has no stable destination here and gets none.
    static func roadmapURL(_ ref: String) -> URL? {
        guard let at = ref.lastIndex(of: "@"), !ref[ref.index(after: at)...].isEmpty else { return nil }
        let project = String(ref[..<at]), id = String(ref[ref.index(after: at)...])
        guard let p = project.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) else { return nil }
        return URL(string: "commandem://roadmap/\(p)/\(id)")
    }
}

// MARK: - Source notices

enum UsageNotices {
    /// Render the core's counting explanation verbatim, as one bounded document.
    /// The shell never infers a date or parses a human note for business logic.
    static func countingBasis(_ report: UsageTokens.Report) -> String? {
        let notes = (report.allAgents?.notes ?? []).prefix(32)
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { !$0.isEmpty }
        guard !notes.isEmpty else { return nil }
        let text = notes.joined(separator: "\n\n")
        return text.count <= 8192 ? text : String(text.prefix(8191)) + "…"
    }

    private static func boundedNote(_ text: String) -> String {
        let one = text.split(whereSeparator: { $0.isNewline || $0 == "\t" }).joined(separator: " ")
        return one.count <= 240 ? one : String(one.prefix(239)) + "…"
    }
    /// Agents Commandem knows about but cannot read, plus any source that could
    /// not be read: named, never left as an absent zero.
    static func lines(_ report: UsageTokens.Report) -> [String] {
        let cov = report.allAgents?.coverage ?? []
        var out: [String] = []
        let notRead = cov.filter { $0.evidence == "not_read" }.map { UsageFormat.agent($0.provider) }
        if !notRead.isEmpty {
            out.append("Not read: " + notRead.joined(separator: ", ") + ". These agents keep no usage record Commandem can read, so their usage is unknown, not zero.")
        }
        for c in cov where c.evidence == "unknown" {
            out.append("\(UsageFormat.agent(c.provider)) \(c.profile.isEmpty ? "" : "(\(c.profile)) ")could not be read. Its usage is missing from these numbers.")
        }
        let pending = cov.reduce(0) { $0 + $1.filesPending }
        if pending > 0 { out.append("\(pending) transcripts are still being read. Totals are a lower bound until that finishes.") }
        for c in cov.prefix(64) where c.evidence != "not_read" &&
            (c.partial || c.filesUnreadable > 0 || c.linesSkipped > 0 || !(c.gaps ?? []).isEmpty) {
            var causes: [String] = []
            if c.filesUnreadable > 0 { causes.append("\(c.filesUnreadable) unreadable transcripts") }
            if c.linesSkipped > 0 { causes.append("\(c.linesSkipped) usage records could not be parsed") }
            causes += (c.gaps ?? []).prefix(3).map(boundedNote)
            let detail = causes.isEmpty ? "some records were not counted" : causes.joined(separator: "; ")
            out.append("\(UsageFormat.agent(c.provider)) \(c.profile.isEmpty ? "" : "(\(boundedNote(c.profile))) ")is partial: \(detail). Totals are a lower bound.")
        }
        if report.allAgents?.evidence == "partial", out.isEmpty {
            out.append("Archive totals are partial; some sources or records were not counted.")
        }
        if let r = report.receipts, r.evidence != "reported" {
            out.append("Receipt data is incomplete; the run count may be unknown or a lower bound.")
            out += (r.notes ?? []).prefix(4).map { "Receipts: " + boundedNote($0) }
        }
        if let n = report.allAgents?.unattributed?.tokens, n > 0 {
            out.append("\(UsageFormat.tokens(n)) more tokens ran outside every registered project. They are not in these totals or in any project row.")
        }
        return out
    }
}
