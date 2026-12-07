import Foundation

/// The tools a selected agent install needs and the machine lacks, read from
/// the additive `prerequisite` field of `commandem setup agents --json`. The Go
/// side decides what is missing; this only decodes it and picks the first one
/// that blocks the selected agents, so the first-run card can say so before it
/// starts any install. Not wired into the card yet.
enum FirstRunPrerequisites {
    struct Row: Decodable, Equatable {
        let id: String
        let installed: Bool
        let prerequisite: String?
    }

    private struct Report: Decodable { let agents: [Row] }

    static func decode(_ text: String) -> [Row]? {
        guard let data = text.data(using: .utf8) else { return nil }
        return (try? JSONDecoder().decode(Report.self, from: data))?.agents
    }

    /// The first missing prerequisite among the selected, not-yet-installed
    /// agents, in the order the agents are listed. Nil when nothing blocks.
    static func firstMissing(selected: Set<String>, skipped: Set<String> = [], rows: [Row]) -> String? {
        rows.first { selected.contains($0.id) && !skipped.contains($0.id) && !$0.installed && $0.prerequisite != nil }?.prerequisite
    }

    /// Plain words for the card. The Node download link stays in the card.
    static func message(for prerequisite: String) -> String {
        switch prerequisite {
        case "npm": return "Node.js and npm are needed to install the selected agents. Install Node.js, then recheck."
        default: return "A tool needed to install the selected agents is missing: \(prerequisite)."
        }
    }
}
