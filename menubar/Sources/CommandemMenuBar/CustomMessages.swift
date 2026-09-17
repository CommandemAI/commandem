import Foundation

// CustomMessages centralizes the app's user-facing FLAVOR TEXT so it can be
// customized in Settings -- the "very high customizability" ask. Each message
// family has a built-in default and an optional user override stored as plain
// text under an @AppStorage key (empty override => the default is used, so a
// blank field is never a broken UI). Parsing is forgiving: newline- OR
// comma-separated, trimmed, blanks dropped.
//
// Only human-read PROSE lives here -- never a wire string, a verb name, or
// anything a contract parses. Adding a new customizable family = one static
// default + one key + a parse call, and a Settings field bound to the key.
enum CustomMessages {
    // MARK: chat "thinking" words

    // The rotating gerunds under the composer while an agent replies (Claude
    // Code style). Lowercase to match the composer's quiet voice; the ellipsis
    // is added at render.
    static let defaultThinkingWords: [String] = [
        "cerebrating", "percolating", "ruminating", "conjuring", "noodling",
        "marinating", "tinkering", "pondering", "finagling", "computing",
        "cogitating", "brewing", "simmering", "synthesizing", "manifesting",
        "reticulating", "mulling", "hatching", "crafting", "vibing",
        "coalescing", "puttering", "scheming", "ideating", "transmuting",
    ]
    static let thinkingWordsKey = "commandem.msg.thinkingWords"

    // MARK: chat idle "replying" label

    // Shown in the reply indicator's off state (a fixed-height placeholder), and
    // as the a11y label. Single line.
    static func defaultReplyingLabel(agent: String = ChatAgentPrefs.globalAgent) -> String {
        "\(ChatAgentPrefs.label(agent)) is replying…"
    }
    static let replyingLabelKey = "commandem.msg.replyingLabel"

    // MARK: parsing helpers

    // Split a user override into a clean list. Empty/blank => the fallback.
    static func words(_ raw: String, fallback: [String]) -> [String] {
        let parsed = raw
            .split(whereSeparator: { $0 == "\n" || $0 == "," })
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { !$0.isEmpty }
        return parsed.isEmpty ? fallback : parsed
    }

    // A single-line override, trimmed; blank => the fallback.
    static func line(_ raw: String, fallback: String) -> String {
        let t = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        return t.isEmpty ? fallback : t
    }
}
