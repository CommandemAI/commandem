import Foundation

/// The "Review" action: hands `/code-review` (optionally with a branch or PR
/// target) to a Claude chat for a project as an editable draft. It tees the
/// text into the composer via `CommandemChat.pendingDraft` and never sends.
///
/// Cost guard: Claude's `/code-review ultra` and the `ultrareview` command run
/// in the cloud and are billed. The builder refuses any target that mentions
/// "ultra", so no surface here can draft either one.
enum ReviewAction {
    static let command = "/code-review"
    static let agent = "claude"
    static let menuTitle = "Review with Claude (/code-review)"
    static let buttonTitle = "Review with /code-review"
    static let help = "Drafts /code-review in this project's Claude chat. Nothing is sent until you press Send."

    /// The draft text, or nil when the target is refused (mentions "ultra",
    /// or carries a newline or other control character).
    static func draft(target: String? = nil) -> String? {
        let t = (target ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if t.isEmpty { return command }
        if t.lowercased().contains("ultra") { return nil }
        if t.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }) { return nil }
        return command + " " + t
    }

    /// Non-Claude chats fall back to Claude: /code-review is a Claude Code
    /// command, so the draft must land in a Claude chat.
    static func targetAgent(current: String) -> String { agent }

    /// Opens the project's chat on Claude with the draft in the composer.
    @MainActor static func open(project: String, target: String? = nil) {
        guard let text = draft(target: target) else { return }
        let registry = ChatRegistry.shared
        let state = registry.viewState(for: project)
        if state.chatAgent != targetAgent(current: state.chatAgent) {
            state.chatAgent = targetAgent(current: state.chatAgent)
        }
        state.tab = .chat
        registry.chat(for: project, agent: agent).pendingDraft = text
    }
}
