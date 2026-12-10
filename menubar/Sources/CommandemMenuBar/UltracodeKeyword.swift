import SwiftUI

/// Per-chat "Ultracode" opt-in for Claude chats.
///
/// Mechanism (claude 2.1.322, read from the binary, no model call): there is
/// no CLI flag. The CLI turns a human-typed prompt that contains the keyword
/// "ultracode" into a meta message opting that turn into multi-agent
/// orchestration. So this toggle prepends the keyword to each owner-typed turn,
/// and the user's bubble shows it (nothing is hidden on the wire).
///
/// NOT VERIFIED: whether a stream-json stdin user message counts as a "human
/// typed prompt" for that keyword check. Verifying costs a model call. Treat
/// the toggle as "sends the keyword", not as "Ultracode is guaranteed on".
///
/// State is in-memory on the tab's `CommandemChat` (`ultracode`), default off,
/// never a preference, so toggling writes nothing per message.
enum UltracodeKeyword {
    static let keyword = "ultracode"
    static let menuTitle = "Ultracode (this chat)"
    static let chipTitle = "Ultracode"
    static let chipHelp = "The Ultracode keyword is added to each message you send in this chat. Turn it off in the chat options menu."

    static func appliesTo(agent: String) -> Bool { agent == "claude" }

    /// The text an owner-typed turn is sent as. Unchanged when the toggle is
    /// off, the agent is not Claude, the text is empty, is a slash command
    /// (a leading keyword would stop it being one), or already starts with the
    /// keyword.
    static func outgoing(_ text: String, agent: String, enabled: Bool) -> String {
        guard enabled, appliesTo(agent: agent) else { return text }
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, !trimmed.hasPrefix("/") else { return text }
        let lower = trimmed.lowercased()
        if lower == keyword || lower.hasPrefix(keyword + " ") || lower.hasPrefix(keyword + "\n") { return text }
        return keyword + " " + trimmed
    }

    @MainActor static func menuItem(chat: CommandemChat) -> DeferredMenu.Item {
        .init(title: menuTitle, checked: chat.ultracode) { chat.ultracode.toggle() }
    }
}

/// The mode chip shown in the composer header row while the toggle is on.
struct UltracodeChip: View {
    var body: some View {
        Text(UltracodeKeyword.chipTitle)
            .font(.system(size: ComposerChip.fontSize()).monospaced().weight(.semibold))
            .foregroundStyle(Color.purple)
            .padding(.horizontal, 6).padding(.vertical, 2)
            .background(Color.purple.opacity(0.16), in: RoundedRectangle(cornerRadius: 5))
            .help(UltracodeKeyword.chipHelp)
            .accessibilityLabel("Ultracode on")
    }
}
