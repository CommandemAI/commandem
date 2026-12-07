import Foundation

/// A leading adapter address selects one turn; ordinary mentions stay prose.
/// Admiral (and its old name Commander) is reserved for CommanderSummon, even if supplied in knownAgents.
enum MentionRoute {
    static let agents = ["claude", "codex", "antigravity", "gemini", "goose", "local"]

    static func completions(query: String, commander: String, knownAgents: [String]) -> [String] {
        var seen = Set<String>()
        // The orchestrator is offered as Admiral; @commander stays a hidden alias, never completed.
        let first = CommanderSummon.isOrchestratorName(commander) ? AdmiralBranding.name : commander
        return ([first] + knownAgents).filter {
            !$0.isEmpty && seen.insert($0.lowercased()).inserted
                && $0.lowercased().hasPrefix(query.lowercased())
        }.map { "@\($0) " }
    }

    static func parse(_ text: String, knownAgents: [String]) -> (agent: String?, remainder: String) {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.hasPrefix("@") else { return (nil, text) }
        let address = trimmed.dropFirst().prefix { !$0.isWhitespace && $0 != ":" && $0 != "," }
        let name = address.lowercased()
        guard !CommanderSummon.isOrchestratorName(name), knownAgents.contains(where: { $0.lowercased() == name }) else {
            return (nil, text)
        }
        let remainder = trimmed.dropFirst(address.count + 1)
            .drop { $0.isWhitespace || $0 == ":" || $0 == "," }
            .trimmingCharacters(in: .whitespacesAndNewlines)
        guard !remainder.isEmpty else { return (nil, text) }
        return (name, remainder)
    }
}
