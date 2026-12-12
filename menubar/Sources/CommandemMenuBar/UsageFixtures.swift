#if DEBUG
import Foundation

// Deterministic Usage-pane data for the snapshot harness and the unit tests.
// The shape is exactly what `commandem tokens --all-agents --archive-only
// --json` emits (see UsageTokens). Dates are generated relative to `now` so the
// chart's contiguous range always includes them.
enum UsageFixtures {
    /// `scale` shrinks the per-day totals (a single project's tokens, not a fleet's);
    /// `weekendDip` quiets Saturday and Sunday so a dated chart has a visible rhythm.
    static func report(now: Date = Date(), days: Int = 7, unknownCodexCost: Bool = true,
                       scale: Double = 1, weekendDip: Bool = false, includeGemini: Bool = true) -> UsageTokens.Report {
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = TimeZone.current
        let today = cal.startOfDay(for: now)
        func key(_ back: Int) -> String {
            let d = cal.date(byAdding: .day, value: -back, to: today) ?? today
            let c = cal.dateComponents([.year, .month, .day], from: d)
            return String(format: "%04d-%02d-%02d", c.year ?? 0, c.month ?? 0, c.day ?? 0)
        }
        var daily: [String] = []
        for back in stride(from: days - 1, through: 0, by: -1) {
            // A weekday-ish rhythm, Codex absent two days, Gemini on one.
            let i = days - 1 - back
            var factor = scale
            if weekendDip, let d = cal.date(byAdding: .day, value: -back, to: today),
               cal.isDateInWeekend(d) { factor *= 0.3 }
            let claude = Int64(Double(2_400_000_000 + (i % 3) * 900_000_000 + (i * 137_000_000) % 700_000_000) * factor)
            let codex: Int64 = (i == 1 || i == 4) ? 0
                : Int64(Double(1_100_000_000 + (i * 211_000_000) % 900_000_000) * factor)
            let gemini: Int64 = includeGemini && (i % 5 == 0 || i == 5) ? Int64(48_000_000 * factor) : 0
            var agents = ["{\"provider\":\"claude\",\"tokens\":\(claude),\"cache_read_tokens\":\(claude * 97 / 100)}"]
            if codex > 0 { agents.append("{\"provider\":\"codex\",\"tokens\":\(codex),\"cache_read_tokens\":\(codex * 95 / 100)}") }
            if gemini > 0 { agents.append("{\"provider\":\"gemini\",\"tokens\":\(gemini),\"cache_read_tokens\":\(gemini * 40 / 100)}") }
            let total = claude + codex + gemini
            daily.append("{\"day\":\"\(key(back))\",\"tokens\":\(total),\"cache_read_tokens\":\(total * 96 / 100),\"by_agent\":[\(agents.joined(separator: ","))]}")
        }
        let codexCost = unknownCodexCost ? "null" : "0"
        let json = """
        {"all_agents":{"schema":1,"total":{"tokens":83119965483,"cache_read_share":0.9765,"transcripts":2118,"events":412000},
        "est_cost_usd":14470.5,"cost_note":"Dollar estimate covers Claude only.",
        "daily":[\(daily.joined(separator: ","))],"daily_tz":"\(TimeZone.current.identifier)",
        "by_project":[
        {"project":"Commandem","tokens":71926149399,"cache_read_share":0.9801,"claude_est_cost_usd":12040.2,"events":300000,"transcripts":1500,"last_activity":"2026-11-05T09:00:00Z"},
        {"project":"Exampleapp","tokens":6204113220,"cache_read_share":0.9412,"claude_est_cost_usd":1311.7,"events":60000,"transcripts":300,"last_activity":"2026-11-04T18:00:00Z"},
        {"project":"Nimbus","tokens":2990412008,"cache_read_share":0.9533,"claude_est_cost_usd":640.15,"events":30000,"transcripts":160,"last_activity":"2026-11-03T12:00:00Z"},
        {"project":"demo-site","tokens":1104512000,"cache_read_share":0.9102,"claude_est_cost_usd":322.4,"events":9000,"transcripts":70,"last_activity":"2026-11-02T12:00:00Z"},
        {"project":"pool-lint","tokens":480000000,"cache_read_share":0.93,"claude_est_cost_usd":0,"events":2000,"transcripts":22,"last_activity":"2026-10-30T12:00:00Z"}],
        "by_model":[
        {"provider":"claude","model":"claude-opus-5-5","tokens":38200000000,"cache_read_share":0.981,"events":120000,"est_cost_usd":7211.4,"cost_evidence":"estimated"},
        {"provider":"claude","model":"claude-sonnet-5","tokens":28100000000,"cache_read_share":0.972,"events":200000,"est_cost_usd":6990.2,"cost_evidence":"estimated"},
        {"provider":"codex","model":"gpt-5.1-codex","tokens":16219965483,"cache_read_share":0.951,"events":90000,"est_cost_usd":\(codexCost),"cost_evidence":"unknown"},
        {"provider":"gemini","model":"","tokens":600000000,"cache_read_share":0.4,"events":1200,"est_cost_usd":null,"cost_evidence":"unknown"}],
        "by_account":[
        {"provider":"claude","profile":"default","tokens":66300000000,"cache_read_share":0.977,"events":320000,"transcripts":1800,"est_cost_usd":14201.6,"cost_evidence":"estimated"},
        {"provider":"codex","profile":"default","tokens":9100000000,"cache_read_share":0.95,"events":50000,"transcripts":160,"est_cost_usd":null,"cost_evidence":"unknown"},
        {"provider":"codex","profile":"work","tokens":7119965483,"cache_read_share":0.952,"events":40000,"transcripts":150,"est_cost_usd":null,"cost_evidence":"unknown"},
        {"provider":"gemini","profile":"default","tokens":600000000,"cache_read_share":0.4,"events":1200,"transcripts":8,"est_cost_usd":null,"cost_evidence":"unknown"}],
        "coverage":[
        {"provider":"claude","profile":"default","evidence":"reported"},{"provider":"codex","profile":"default","evidence":"reported"},
        {"provider":"aider","evidence":"not_read","partial":true},{"provider":"copilot","evidence":"not_read","partial":true},
        {"provider":"goose","evidence":"not_read","partial":true},{"provider":"grok","evidence":"not_read","partial":true},
        {"provider":"local","evidence":"not_read","partial":true},{"provider":"antigravity","evidence":"not_read","partial":true}],
        "cache":{"cold":false,"cache_only":false,"files_pending":0},
        "unattributed":{"tokens":153121041},"evidence":"partial"},
        "receipts":{"schema":1,"evidence":"reported","truncated":false,"retained":120,"in_window":27,"runs_listed":3,
        "by_mission":[
        {"mission_ref":"Commandem@m-876bd604","title":"Home redesign","project":"Commandem","runs":9,"tokens":1850000,"runs_without_tokens":2,"cost_usd":3.42,"runs_without_cost":6,"turns":88,"duration_s":5400,"latest_task":"Polish the empty states"},
        {"mission_ref":"","runs":14,"tokens":null,"runs_without_tokens":14,"cost_usd":null,"runs_without_cost":14,"turns":40,"duration_s":2100,"latest_task":"Fix the flaky test"},
        {"mission_ref":"Nimbus@m-5aa0c0de","title":"","project":"Nimbus","runs":4,"tokens":420000,"runs_without_tokens":0,"cost_usd":0.9,"runs_without_cost":3,"turns":21,"duration_s":1300,"latest_task":"Ship the parser"}],
        "by_project":[{"project":"Commandem","runs":23,"tokens":2270000,"cost_usd":4.32,"turns":149,"duration_s":8800},{"project":"Nimbus","runs":4,"tokens":420000,"cost_usd":0.9,"turns":21,"duration_s":1300}],
        "by_run":[
        {"run_id":"run-1a2b","project":"Commandem","task":"Polish the empty states in the Home cards","agent":"claude","model":"claude-sonnet-5","mission_ref":"Commandem@m-876bd604","tokens":412000,"cost_usd":0.88,"turns":14,"duration_s":610,"finished_at":"2026-11-05T08:00:00Z"},
        {"run_id":"run-3c4d","project":"Commandem","task":"Fix the flaky test in internal/tokens","agent":"codex","mission_ref":"","tokens":null,"cost_usd":null,"turns":6,"duration_s":240,"finished_at":"2026-11-04T20:00:00Z"},
        {"run_id":"","project":"Nimbus","task":"Ship the parser","agent":"claude","mission_ref":"Nimbus@m-5aa0c0de","tokens":130000,"cost_usd":null,"turns":null,"duration_s":null,"finished_at":"2026-11-03T20:00:00Z"}]}}
        """
        return UsageTokens.decode(json)!
    }

    /// A report with no usage at all (a fresh machine, or an empty period).
    static func empty() -> UsageTokens.Report {
        UsageTokens.decode(#"{"all_agents":{"schema":1,"total":{"tokens":0,"cache_read_share":0,"transcripts":0},"daily":[],"daily_tz":"UTC","by_project":[],"by_model":[],"by_account":[],"coverage":[{"provider":"claude","profile":"default","evidence":"none_found"},{"provider":"aider","evidence":"not_read","partial":true}],"cache":{"cold":false,"cache_only":false,"files_pending":0},"unattributed":{"tokens":0},"evidence":"partial"},"receipts":{"schema":1,"evidence":"reported","truncated":false,"retained":0,"in_window":0,"runs_listed":0,"by_mission":[],"by_project":[],"by_run":[]}}"#)!
    }
}
#endif
