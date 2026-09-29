import Foundation

/// A visible, bounded bridge between provider-owned conversations.
///
/// Providers keep incompatible session stores, so Commandem cannot safely
/// resume a Claude ID in Codex (or vice versa). A handoff instead quotes the
/// recent human/assistant exchange into an editable draft for a fresh target
/// session. Tool traces stay out: they are noisy, can contain secrets, and the
/// target agent can inspect the working tree itself.
enum CrossAgentHandoff {
    static let maxMessages = 10
    static let maxMessageCharacters = 1_800
    static let maxCharacters = 12_000

    struct Pending: Equatable {
        let sourceAgent: String
        let sourceSession: String?
        let targetAgent: String
        let capsule: String
        // Matrix reviews bind the exact destination identity. Legacy editable
        // capsules leave these nil and retain the provider's saved choices.
        let targetAccount: String?
        let targetModel: String?
        let targetEffort: String?
        let targetWorkbench: Bool?
        let matrixBridgeDelivery: MatrixBridgeDelivery.Pending?

        init(sourceAgent: String, sourceSession: String?, targetAgent: String,
             capsule: String, targetAccount: String? = nil,
             targetModel: String? = nil, targetEffort: String? = nil,
             targetWorkbench: Bool? = nil,
             matrixBridgeDelivery: MatrixBridgeDelivery.Pending? = nil) {
            self.sourceAgent = sourceAgent
            self.sourceSession = sourceSession
            self.targetAgent = targetAgent
            self.capsule = capsule
            self.targetAccount = targetAccount
            self.targetModel = targetModel
            self.targetEffort = targetEffort
            self.targetWorkbench = targetWorkbench
            self.matrixBridgeDelivery = matrixBridgeDelivery
        }
    }

    static func make(messages: [CommandemChat.ChatMessage], project: String,
                     sourceAgent: String, sourceSession: String?,
                     targetAgent: String) -> Pending {
        let eligible = messages.filter {
            ($0.role == "user" || $0.role == "assistant")
                && !$0.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        }
        let recent = eligible.suffix(maxMessages)
        let source = ChatAgentPrefs.label(sourceAgent)
        let target = ChatAgentPrefs.label(targetAgent)
        let session = sourceSession.map { String($0.prefix(12)) } ?? "local draft"
        var parts = [
            "Continue this Commandem conversation in a fresh \(target) session.",
            "Source: \(source) session \(session) · Project: \(project)",
            "Quoted context (last \(recent.count) user/assistant messages; tool traces omitted):",
        ]
        for message in recent {
            let label = message.role == "user" ? "User" : source
            let trimmed = message.text.trimmingCharacters(in: .whitespacesAndNewlines)
            let excerpt = String(trimmed.prefix(maxMessageCharacters))
            parts.append("[\(label)]\n\(excerpt)")
        }
        let closing = "Continue from this context. Confirm what you understand before making changes."
        let bodyLimit = max(0, maxCharacters - closing.count - 2)
        let body = String(parts.joined(separator: "\n\n").prefix(bodyLimit))
        let capsule = body + "\n\n" + closing
        return Pending(sourceAgent: sourceAgent, sourceSession: sourceSession,
                       targetAgent: targetAgent, capsule: capsule)
    }
}
