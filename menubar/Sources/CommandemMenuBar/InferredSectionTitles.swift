import Foundation

/// Inferred section titles: Claude marks a section with a markdown "##"
/// heading; Codex, Gemini and Antigravity mostly mark it with a short line
/// ending in a colon or a bold-only line. This rewrites those lines to a
/// "## Title" heading at DOCUMENT-BUILD time so every provider's sections
/// share one look.
///
/// Pure, no state. Callers pass only committed (complete) assistant messages;
/// the streaming bubble never goes through here.
enum InferredSectionTitles {
    static func rewrite(_ text: String, role: String) -> String {
        let hits = titleLines(text, role: role)
        guard !hits.isEmpty else { return text }
        var lines = text.components(separatedBy: "\n")
        for (index, title) in hits { lines[index] = "## " + title }
        return lines.joined(separator: "\n")
    }

    /// (line index, title text) for every accepted line, in order.
    static func titleLines(_ text: String, role: String) -> [(Int, String)] {
        guard role == "assistant", text.count <= 20_000 else { return [] }
        // Cheap exit: no colon and no bold line means nothing to scan.
        guard text.contains(":") || text.contains("**") else { return [] }
        let lines = text.components(separatedBy: "\n")
        var out: [(Int, String)] = []
        var direct: [(Int, String)] = []
        var inFence = false
        for (i, raw) in lines.enumerated() {
            let trimmed = raw.trimmingCharacters(in: .whitespaces)
            if trimmed.hasPrefix("```") || trimmed.hasPrefix("~~~") { inFence.toggle(); continue }
            guard !inFence, let title = candidate(raw) else { continue }
            // Alone in its paragraph: start of message or a blank line before.
            if i > 0, !lines[i - 1].trimmingCharacters(in: .whitespaces).isEmpty { continue }
            // Followed by content, not the end of the message.
            guard let next = lines[(i + 1)...].first(where: { !$0.trimmingCharacters(in: .whitespaces).isEmpty }) else { continue }
            let nextTrim = next.trimmingCharacters(in: .whitespaces)
            // A title directly above prose is a label on that sentence unless the
            // message has two or more such lines (a repeated structure); held
            // here and admitted below only in that case.
            let directProse = i + 1 < lines.count
                && !lines[i + 1].trimmingCharacters(in: .whitespaces).isEmpty
                && !InferredOptionChips.isListLine(lines[i + 1])
            // Leave a choice lead-in to the option-chip rewrite.
            if nextTrim.lowercased().hasPrefix("```options") { continue }
            if directProse { direct.append((i, title)) } else { out.append((i, title)) }
        }
        if out.count + direct.count >= 2 { out = (out + direct).sorted { $0.0 < $1.0 } }
        let words = text.split(whereSeparator: \.isWhitespace).count
        return out.count >= 2 || words >= 120 ? out : []
    }

    private static let questionStarters: Set<String> = [
        "which", "should", "do", "does", "can", "could", "would", "will", "is", "are",
        "did", "why", "where", "when", "who", "here", "there", "this", "these", "those", "that", "following",
    ]
    private static let pronouns: Set<String> = ["i", "i'll", "i'm", "i've", "you", "your", "we", "let's", "me", "my"]

    /// The title if this single line looks like one, else nil. Line-local rules
    /// only; paragraph position and message-level rules are in `titleLines`.
    static func candidate(_ raw: String) -> String? {
        // Indented lines are list continuations or nested labels.
        if raw.hasPrefix(" ") || raw.hasPrefix("\t") { return nil }
        var s = raw.trimmingCharacters(in: .whitespaces)
        guard !s.isEmpty, s.count <= 60 else { return nil }
        if InferredOptionChips.isListLine(s) || s.hasPrefix("#") || s.hasPrefix(">") || s.hasPrefix("|") { return nil }
        if s.contains("://") || s.contains("`") { return nil }
        var bold = false
        if s.hasPrefix("**"), s.hasSuffix("**"), s.count > 4 {
            s = String(s.dropFirst(2).dropLast(2)).trimmingCharacters(in: .whitespaces)
            bold = true
            if s.contains("**") { return nil }
        }
        let colon = s.hasSuffix(":")
        if colon { s = String(s.dropLast()).trimmingCharacters(in: .whitespaces) }
        guard bold || colon, !s.isEmpty else { return nil }
        // No other sentence punctuation and no further colon (key: value data).
        if s.contains(where: { ".!?;:,".contains($0) }) { return nil }
        guard let first = s.first, !first.isLowercase, first.isLetter || first.isNumber else { return nil }
        let words = s.split(separator: " ").map { $0.lowercased() }
        guard words.count <= 8, let head = words.first else { return nil }
        // "What I changed" / "What I checked" are ordinary report titles, so a
        // first-person "I" is allowed right after "what"; every other
        // first or second person wording marks a sentence, not a title.
        let reportsOwnWork = words.count == 3 && head == "what" && words[1] == "i"
        if questionStarters.contains(head) { return nil }
        if !reportsOwnWork, words.contains(where: { pronouns.contains($0) }) { return nil }
        return s
    }
}
