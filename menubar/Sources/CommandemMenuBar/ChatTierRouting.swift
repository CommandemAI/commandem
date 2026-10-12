import Foundation

// `model` is the resolved role of the session, not a provider-specific model
// alias. The caller compares configured bindings before entering this policy.
enum ChatTierRouting {
    enum ClassificationSource: String, Equatable {
        case draft
        case structuredOption = "structured_option"
    }

    struct ClassificationInput: Equatable {
        let draft: String
        let priorUser: String?
        let source: ClassificationSource
    }

    private struct OptionBlock {
        let multi: Bool
        let choices: Set<String>
    }

    /// Restores only the context that the options renderer can prove. A reply
    /// inherits the immediately preceding user turn when every selected line
    /// exactly matches a choice in the latest assistant's `options` fence.
    /// Ordinary short replies remain draft-only, so words such as "Both" do
    /// not become expensive merely because an earlier message was complex.
    static func classificationInput(draft: String, assistant: String?,
                                    priorUser: String?) -> ClassificationInput {
        let chosen = normalizedChoiceLines(draft)
        guard !chosen.isEmpty,
              let assistant,
              optionBlocks(in: assistant).contains(where: { block in
                  (block.multi || chosen.count == 1)
                      && chosen.allSatisfy(block.choices.contains)
              }),
              let priorUser = boundedPriorTurn(priorUser) else {
            return ClassificationInput(draft: draft, priorUser: nil, source: .draft)
        }
        return ClassificationInput(draft: draft, priorUser: priorUser,
                                   source: .structuredOption)
    }

    /// A proven structured-option continuation can retain prior complexity,
    /// but it can never lower the tier earned by the current draft. Unknown
    /// values rank with hard so estimator drift fails toward the current super.
    static func effectiveTier(draft: String, prior: String) -> String {
        func rank(_ tier: String) -> Int {
            switch tier {
            case "trivial": return 0
            case "simple": return 1
            case "moderate": return 2
            default: return 3
            }
        }
        return rank(prior) >= rank(draft) ? prior : draft
    }

    private static func boundedPriorTurn(_ value: String?) -> String? {
        guard let value else { return nil }
        let trimmed = value.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        // Complexity saturates at 120 words. This cap bounds the local argv
        // without hiding the opening request that established the task.
        return String(trimmed.prefix(4_096))
    }

    private static func normalizedChoiceLines(_ text: String) -> [String] {
        text.components(separatedBy: .newlines)
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() }
            .filter { !$0.isEmpty }
    }

    private static func optionBlocks(in text: String) -> [OptionBlock] {
        var blocks: [OptionBlock] = []
        var active: (multi: Bool, choices: Set<String>)?
        for raw in text.components(separatedBy: .newlines) {
            let line = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            let marker = line.lowercased()
            if active == nil, marker == "```options" || marker == "```options-multi" {
                active = (marker == "```options-multi", [])
                continue
            }
            guard var block = active else { continue }
            if marker.hasPrefix("```") {
                if !block.choices.isEmpty {
                    blocks.append(OptionBlock(multi: block.multi, choices: block.choices))
                }
                active = nil
                continue
            }
            if !marker.isEmpty { block.choices.insert(marker) }
            active = block
        }
        return blocks
    }

    /// A short, human-readable name for a role binding's model (falling back
    /// to the agent name when the model is "default"/empty) -- e.g. "sonnet"
    /// or "opus" -- used by the demotion countdown banner and insist chip so
    /// they read as "Sending on Sonnet..." rather than a raw agent/model id.
    static func modelLabel(agent: String, model: String) -> String {
        let name = model.isEmpty || model == "default" ? agent : model
        guard let first = name.first else { return name }
        return String(first).uppercased() + name.dropFirst()
    }

    /// A short label for a complexity tier, used in the countdown banner
    /// ("Sending on Sonnet (simple request) in 8s").
    static func tierLabel(_ tier: String) -> String {
        switch tier {
        case "trivial": return "trivial request"
        case "simple": return "simple request"
        case "moderate": return "moderate request"
        default: return "request"
        }
    }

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
