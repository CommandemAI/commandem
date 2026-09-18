import Foundation

// `model` is the resolved role of the session, not a provider-specific model
// alias. The caller compares configured bindings before entering this policy.
enum ChatTierRouting {
    static func sameModel(_ lhs: String, _ rhs: String) -> Bool {
        func family(_ value: String) -> String {
            let value = value.lowercased()
            for name in ["opus", "sonnet", "haiku", "fable"] {
                if value == name || value.hasPrefix("claude-" + name + "-") { return name }
            }
            return value
        }
        return !lhs.isEmpty && !rhs.isEmpty && family(lhs) == family(rhs)
    }

    static func decide(model: String, tier: String, floor: String, draft: String) -> String {
        let summons = draft.range(of: #"(?i)(?<!\w)@super\b"#, options: .regularExpression) != nil
            || CommanderSummon.parse(draft, agentName: AgentIdentityPrefs.name) != nil
        if summons { return "super" }
        guard model == "super", floor != "off" else { return model }
        switch tier {
        case "trivial", "simple": return "worker"
        case "moderate": return floor == "hard" ? "worker" : "super"
        default: return "super"
        }
    }

    static func escalationQuestion(_ text: String) -> String? {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.hasPrefix("ESCALATE:") else { return nil }
        let question = String(trimmed.dropFirst("ESCALATE:".count)).trimmingCharacters(in: .whitespacesAndNewlines)
        return question.isEmpty ? nil : question
    }
}
