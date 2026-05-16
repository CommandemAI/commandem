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

    struct Report: Decodable {
        let total: Totals
        let projects: [Row]
    }

    static func fetch(polarisPath: String?) async -> Report? {
        let r = await PolarisExec.capture(polarisPath: polarisPath, ["usage", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8) else { return nil }
        return try? JSONDecoder().decode(Report.self, from: data)
    }
}
