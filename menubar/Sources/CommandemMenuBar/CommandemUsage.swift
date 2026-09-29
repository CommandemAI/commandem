import Foundation

// CommandemUsage reads `commandem usage --json` — Claude usage summed
// across ALL registered projects, plus a per-project breakdown. The
// closest obtainable "total current usage" (Anthropic exposes no
// subscription-quota API; this is consumption, not headroom).
enum CommandemUsage {
    // Numeric fields are @DefaultZero (tolerant of a renamed/dropped
    // count): one drifted field shows 0, never blanks the whole pane.
    struct Totals: Decodable {
        @DefaultZero var sessions: Int
        @DefaultZero var userMessages: Int
        @DefaultZero var assistantMessages: Int
        @DefaultZero var inputTokens: Int
        @DefaultZero var outputTokens: Int
        enum CodingKeys: String, CodingKey {
            case sessions
            case userMessages = "user_messages"
            case assistantMessages = "assistant_messages"
            case inputTokens = "input_tokens"
            case outputTokens = "output_tokens"
        }
    }

    struct Row: Decodable, Identifiable {
        var id: String { name }
        let name: String
        @DefaultZero var sessions: Int
        @DefaultZero var userMessages: Int
        @DefaultZero var assistantMessages: Int
        @DefaultZero var inputTokens: Int
        @DefaultZero var outputTokens: Int
        enum CodingKeys: String, CodingKey {
            case name, sessions
            case userMessages = "user_messages"
            case assistantMessages = "assistant_messages"
            case inputTokens = "input_tokens"
            case outputTokens = "output_tokens"
        }
    }

    // Consumption within the current rate-limit rolling window
    // (claude's own resets_at). Hard accounting of commandem-observed
    // runs — NOT a quota %. nil when there's no telemetry yet.
    // Empirical estimate (phase 3). nil until ≥1 overage-flip was
    // ever observed. pctUsed is an UPPER bound vs the median observed
    // limit-hit — a commandem-observed proxy, not ground truth.
    struct Estimate: Decodable {
        @DefaultZero var samples: Int
        @DefaultZero var minOut: Int
        @DefaultZero var medianOut: Int
        @DefaultZero var maxOut: Int
        enum CodingKeys: String, CodingKey {
            case samples
            case minOut = "min_out"
            case medianOut = "median_out"
            case maxOut = "max_out"
        }
    }

    struct Window: Decodable {
        let type: String
        let status: String
        let overage: Bool
        let resetsAt: String   // RFC3339
        let stale: Bool
        let consumed: Totals
        let estimate: Estimate?
        let pctUsed: Int?
        enum CodingKeys: String, CodingKey {
            case type, status, overage, stale, consumed, estimate
            case resetsAt = "resets_at"
            case pctUsed = "pct_used"
        }
    }

    // A rate-limit window as a "traffic light": the three-state status +
    // reset, available HEADLESSLY (from every chat/agent run's rate_limit
    // events), unlike the exact `real` percentages which need an interactive
    // terminal. Both the 5h session and 7d weekly windows arrive in `windows`.
    struct LightWindow: Decodable, Identifiable {
        let type: String        // five_hour | seven_day
        let status: String      // allowed | allowed_warning | rejected
        let overage: Bool
        let resetsAt: String
        let stale: Bool
        var id: String { type }
        enum CodingKeys: String, CodingKey {
            case type, status, overage, stale
            case resetsAt = "resets_at"
        }
    }

    // Ground-truth subscription usage harvested by `commandem statusline`
    // from Claude Code's statusLine rate_limits -- the REAL /usage numbers.
    // Present only when the statusline is installed and has fired; prefer it
    // over the activity estimate (Window.pctUsed).
    struct RealWindow: Decodable {
        let usedPercentage: Double
        let status: String?
        enum CodingKeys: String, CodingKey {
            case usedPercentage = "used_percentage"
            case status
        }
    }
    struct Real: Decodable {
        let capturedAt: String?
        let model: String?
        let fiveHour: RealWindow?
        let sevenDay: RealWindow?
        let sevenDayOpus: RealWindow?
        let sevenDaySonnet: RealWindow?
        enum CodingKeys: String, CodingKey {
            case capturedAt = "captured_at"
            case model
            case fiveHour = "five_hour"
            case sevenDay = "seven_day"
            case sevenDayOpus = "seven_day_opus"
            case sevenDaySonnet = "seven_day_sonnet"
        }

        // Freshness.
        //
        // SUPERSEDED PREMISE (corrected 2026-09-15): this used to say usage
        // refreshes only from an INTERACTIVE terminal statusLine. That stopped
        // being true on 2026-09-08 -- headless rate_limit_event carries
        // unifiedWindows, and mapClaudeEvent (shared by the chat proxy AND
        // headless agent runs) calls PersistRealUsage on every turn.
        //
        // What that changes is WHICH GAP matters. commandem now sees every
        // claude turn IT drives, and none that it does not: a raw terminal
        // claude, a Claude Code session, or a script calling `claude -p`
        // directly all burn the same quota invisibly. So the cache is not
        // "days stale" any more -- it is stale for as long as you have been
        // working OUTSIDE commandem, which is routinely hours.
        //
        // The 20h threshold below was calibrated for the old, coarser world
        // and is far too lax for the 5-hour window, which can go 0 -> 100%
        // inside a single afternoon. A reading that is hours old is presented
        // as live today, which is the same "81% but I'm at 51%" complaint in a
        // shorter unit. Hence the tiered check.
        var ageHours: Double? {
            guard let c = capturedAt,
                  let d = ISO8601DateFormatter().date(from: c) else { return nil }
            return max(0, Date().timeIntervalSince(d) / 3600)
        }
        // Weekly usage decays over a rolling 7 days, so a reading older than a
        // day can be materially wrong. 20h keeps a same-day capture "fresh".
        var isStale: Bool { (ageHours ?? .infinity) > 20 }
        // The 5-HOUR window moves far faster than the weekly one: an hour of
        // work outside commandem can move it tens of points, so a reading this
        // old must be LABELLED even though the weekly figure is still usable.
        var isSessionStale: Bool { (ageHours ?? .infinity) > 1 }
        var ageShort: String {
            guard let h = ageHours else { return "" }
            if h < 1 { return "just now" }
            if h < 24 { return "\(Int(h))h ago" }
            return "\(Int(h / 24))d ago"
        }
    }

    // Weekly activity analysis from claude's stats-cache.json (the data
    // behind its in-app /usage), added to `usage --json` by `--analysis`.
    struct DailyTotals: Decodable {
        let messages: Int
        let sessions: Int
        let tools: Int
        let days: Int
    }
    struct ModelUsageStat: Decodable {
        let inputTokens: Int64
        let outputTokens: Int64
        let cacheReadInputTokens: Int64
    }
    struct ModelStat: Decodable {
        let model: String
        let usage: ModelUsageStat
    }
    struct Activity: Decodable {
        let asOf: String
        let week: DailyTotals
        let priorWeek: DailyTotals
        let models: [ModelStat]
        let busiestHour: Int        // 0-23, -1 if unknown
        let busiestWeekday: String  // "" if unknown
        let lifetimeSessions: Int
        let lifetimeMessages: Int
        let since: String
        enum CodingKeys: String, CodingKey {
            case asOf = "as_of"
            case week, models, since
            case priorWeek = "prior_week"
            case busiestHour = "busiest_hour"
            case busiestWeekday = "busiest_weekday"
            case lifetimeSessions = "lifetime_sessions"
            case lifetimeMessages = "lifetime_messages"
        }
    }

    struct Report: Decodable {
        let total: Totals
        let window: Window?
        // Both rate-limit windows (5h + 7d) as traffic lights -- the live,
        // headless-available signal. Empty until a chat/agent run records one.
        let windows: [LightWindow]?
        let projects: [Row]
        let real: Real?   // the REAL Claude numbers (nil unless statusline installed)
        let activity: Activity?  // weekly analysis (nil unless stats-cache present)
        enum CodingKeys: String, CodingKey {
            case total, window, windows, projects, activity
            case real = "claude"
        }
    }

    // Whole-registry session aggregation -- the heaviest verb here, and (before
    // this cache) re-spawned on EVERY project switch from 4 uncoordinated call
    // sites. A short TTL cache makes rapid switching free; `force` (a rate-limit
    // delta, when usage actually changed) bypasses it. On a fetch failure we
    // fall back to the last cached value rather than blanking the ring.
    // 60s (was 30): usage is GLOBAL yet re-fetched on every PROJECT switch via
    // the chat pane's .task(id: project). The ring is a seed ESTIMATE -- the
    // live escalation comes from chat.rateLimit (a forced, cache-bypassing
    // refresh) -- so a slightly staler estimate is fine, and a longer window
    // makes a switch a cache hit instead of a ~1.3s spawn.
    private static let cache = CommandemCache<Report>(freshWindow: 60)

    static func arguments(account: String = "default", refresh: Bool = false) -> [String] {
        let selected = account.isEmpty ? "default" : account
        var args = ["usage", "--agent", "claude", "--account", selected, "--json"]
        if refresh { args.insert("--refresh", at: args.count - 1) }
        return args
    }

    static func fetch(commandemPath: String?, account: String = "default",
                      force: Bool = false) async -> Report? {
        let key = account.isEmpty ? "default" : account
        if !force, let hit = cache.cached(key), hit.fresh { return hit.value }
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                             arguments(account: key))
        guard r.ok, let data = r.output.data(using: .utf8),
              let report = decodeJSON(Report.self, from: data, context: "usage") else {
            return cache.cached(key)?.value
        }
        cache.set(key, report)
        return report
    }
}
