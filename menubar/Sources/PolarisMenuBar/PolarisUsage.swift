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
    struct Window: Decodable {
        let type: String
        let status: String
        let overage: Bool
        let resetsAt: String   // RFC3339
        let stale: Bool
        let consumed: Totals
        enum CodingKeys: String, CodingKey {
            case type, status, overage, stale, consumed
            case resetsAt = "resets_at"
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
