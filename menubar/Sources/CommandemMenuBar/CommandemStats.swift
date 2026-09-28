import Foundation

// CommandemStats reads `commandem stats --json` for the window's Stats
// tab: provider/Profile archive inventory, reported run accounting, and cheap
// git facts. The legacy Claude field remains decodable during app/CLI skew.
enum CommandemStats {
    struct Stats: Decodable {
        let project: String
        let git: Git
        let claude: Claude
        let providers: [Provider]

        enum CodingKeys: String, CodingKey {
            case project, git, claude, providers
        }

        init(from decoder: Decoder) throws {
            let values = try decoder.container(keyedBy: CodingKeys.self)
            project = try values.decode(String.self, forKey: .project)
            git = try values.decode(Git.self, forKey: .git)
            claude = try values.decode(Claude.self, forKey: .claude)
            providers = try values.decodeIfPresent([Provider].self, forKey: .providers) ?? []
        }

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

        struct Provider: Decodable, Identifiable {
            let identity: Identity
            let archive: Archive
            let runs: Int
            let tokens: Quantity
            let cost: Quantity
            let gaps: [String]

            var id: String { "\(identity.provider)\u{0}\(identity.profile)" }

            enum CodingKeys: String, CodingKey {
                case identity, archive, runs, tokens, cost, gaps
            }

            init(from decoder: Decoder) throws {
                let values = try decoder.container(keyedBy: CodingKeys.self)
                identity = try values.decode(Identity.self, forKey: .identity)
                archive = try values.decode(Archive.self, forKey: .archive)
                runs = try values.decode(Int.self, forKey: .runs)
                tokens = try values.decode(Quantity.self, forKey: .tokens)
                cost = try values.decode(Quantity.self, forKey: .cost)
                gaps = try values.decodeIfPresent([String].self, forKey: .gaps) ?? []
            }
        }

        struct Identity: Decodable {
            let provider: String
            let profile: String
        }

        struct Archive: Decodable {
            let evidence: String
            let sessions: Int?
            let messages: Int?
            let partial: Bool

            enum CodingKeys: String, CodingKey {
                case evidence, sessions, messages, partial
            }

            init(from decoder: Decoder) throws {
                let values = try decoder.container(keyedBy: CodingKeys.self)
                evidence = try values.decode(String.self, forKey: .evidence)
                sessions = try values.decodeIfPresent(Int.self, forKey: .sessions)
                messages = try values.decodeIfPresent(Int.self, forKey: .messages)
                partial = try values.decodeIfPresent(Bool.self, forKey: .partial) ?? false
            }
        }

        struct Quantity: Decodable {
            let evidence: String
            let inputTokens: Int?
            let outputTokens: Int?
            let usd: Double?
            let reportedRuns: Int
            let unknownRuns: Int
            let partial: Bool

            enum CodingKeys: String, CodingKey {
                case evidence, usd, partial
                case inputTokens = "input_tokens"
                case outputTokens = "output_tokens"
                case reportedRuns = "reported_runs"
                case unknownRuns = "unknown_runs"
            }

            init(from decoder: Decoder) throws {
                let values = try decoder.container(keyedBy: CodingKeys.self)
                evidence = try values.decode(String.self, forKey: .evidence)
                inputTokens = try values.decodeIfPresent(Int.self, forKey: .inputTokens)
                outputTokens = try values.decodeIfPresent(Int.self, forKey: .outputTokens)
                usd = try values.decodeIfPresent(Double.self, forKey: .usd)
                reportedRuns = try values.decode(Int.self, forKey: .reportedRuns)
                unknownRuns = try values.decode(Int.self, forKey: .unknownRuns)
                partial = try values.decodeIfPresent(Bool.self, forKey: .partial) ?? false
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
