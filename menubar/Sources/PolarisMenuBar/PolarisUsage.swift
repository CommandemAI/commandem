import Foundation

// PolarisUsage reads `polaris usage --json` — Claude usage summed
// across ALL registered projects, plus a per-project breakdown. The
// closest obtainable "total current usage" (Anthropic exposes no
// subscription-quota API; this is consumption, not headroom).
enum PolarisUsage {
    struct Totals: Decodable {
        let sessions: Int
        let userMessages: Int
        let assistantMessages: Int
        let inputTokens: Int
        let outputTokens: Int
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
        let sessions: Int
        let userMessages: Int
        let assistantMessages: Int
        let inputTokens: Int
        let outputTokens: Int
        enum CodingKeys: String, CodingKey {
            case name, sessions
            case userMessages = "user_messages"
            case assistantMessages = "assistant_messages"
            case inputTokens = "input_tokens"
            case outputTokens = "output_tokens"
        }
    }

    // Consumption within the current rate-limit rolling window
    // (claude's own resets_at). Hard accounting of polaris-observed
    // runs — NOT a quota %. nil when there's no telemetry yet.
    // Empirical estimate (phase 3). nil until ≥1 overage-flip was
    // ever observed. pctUsed is an UPPER bound vs the median observed
    // limit-hit — a polaris-observed proxy, not ground truth.
    struct Estimate: Decodable {
        let samples: Int
        let minOut: Int
        let medianOut: Int
        let maxOut: Int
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

    struct Report: Decodable {
        let total: Totals
        let window: Window?
        let projects: [Row]
    }

    static func fetch(polarisPath: String?) async -> Report? {
        let r = await PolarisExec.capture(polarisPath: polarisPath, ["usage", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8) else { return nil }
        return try? JSONDecoder().decode(Report.self, from: data)
    }
}
