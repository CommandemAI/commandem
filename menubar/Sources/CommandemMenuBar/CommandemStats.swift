import Foundation

// CommandemStats reads `commandem stats --json` for the window's Stats
// tab: Claude usage (your vs agent messages, tokens) + cheap git
// facts. The Go verb owns aggregation; this just decodes.
enum CommandemStats {
    struct Stats: Decodable {
        let project: String
        let git: Git
        let claude: Claude

        struct Git: Decodable {
            let isRepo: Bool
            let branch: String
            let commits: Int
            let trackedFiles: Int
            enum CodingKeys: String, CodingKey {
                case branch, commits
                case isRepo = "is_repo"
                case trackedFiles = "tracked_files"
            }
        }
        struct Claude: Decodable {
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
    }

    static func fetch(commandemPath: String?, project: String) async -> Stats? {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                          ["stats", "--json", project])
        guard r.ok, let data = r.output.data(using: .utf8) else { return nil }
        return decodeJSON(Stats.self, from: data, context: "stats")
    }
}
