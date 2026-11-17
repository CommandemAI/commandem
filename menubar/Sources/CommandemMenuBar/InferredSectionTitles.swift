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

    private enum Shape { case bold, colon, numbered }
    private struct Entry { let index: Int; let title: String; let shape: Shape; let packed: Bool; let direct: Bool }

    /// Words that label a callout, not a section: a lone one in a long message
    /// is left as prose.
    private static let calloutLabels: Set<String> = [
        "note", "important", "warning", "tip", "caution", "reminder", "heads up", "update", "fyi", "tl;dr",
    ]

    /// (line index, title text) for every accepted line, in order.
    static func titleLines(_ text: String, role: String) -> [(Int, String)] {
        guard role == "assistant", text.count <= 20_000 else { return [] }
        // Cheap exit: no colon and no bold line means nothing to scan.
        guard text.contains(":") || text.contains("**") else { return [] }
        let lines = text.components(separatedBy: "\n")
        var entries: [Entry] = []
        var fence: (char: Character, length: Int)?
        for (i, raw) in lines.enumerated() {
            let trimmed = raw.trimmingCharacters(in: .whitespaces)
            if let run = fenceRun(trimmed) {
                if let open = fence {
                    // Only the same character, at least as long, with nothing
                    // after it closes the block (a ~~~ inside ``` does not).
                    if run.char == open.char, run.length >= open.length, run.rest.isEmpty { fence = nil }
                } else {
                    fence = (run.char, run.length)
                }
                continue
            }
            guard fence == nil else { continue }
            let found: (String, Shape)
            if let n = numberedCandidate(raw) { found = (n, .numbered) }
            else if let t = candidate(raw) { found = (t, trimmed.hasPrefix("**") ? .bold : .colon) }
            else { continue }
            // Followed by content, not the end of the message.
            guard let next = lines[(i + 1)...].first(where: { !$0.trimmingCharacters(in: .whitespaces).isEmpty }) else { continue }
            // Leave a choice lead-in to the option-chip rewrite.
            if next.trimmingCharacters(in: .whitespaces).lowercased().hasPrefix("```options") { continue }
            let packed = i > 0 && !lines[i - 1].trimmingCharacters(in: .whitespaces).isEmpty
            let direct = i + 1 < lines.count
                && !lines[i + 1].trimmingCharacters(in: .whitespaces).isEmpty
                && !InferredOptionChips.isListLine(lines[i + 1])
            entries.append(Entry(index: i, title: found.0, shape: found.1, packed: packed, direct: direct))
        }
        // A title alone in its paragraph with a blank line or list after it
        // always counts. Directly above prose it needs a second such line;
        // with no blank line before it, a repeated shape of three; numbered
        // Step/Phase/Part lines need a second numbered line.
        let plain = entries.filter { $0.shape != .numbered }
        let directOK = plain.filter { !$0.packed }.count >= 2
        let numberedOK = entries.filter { $0.shape == .numbered }.count >= 2
        // A title opening a packed run (nothing before it, prose after) joins the run.
        let packedShapes = Set(plain.filter { e in e.packed && plain.filter({ $0.shape == e.shape }).count >= 3 }.map(\.shape))
        var out: [Entry] = []
        for e in entries {
            switch e.shape {
            case .numbered: if numberedOK { out.append(e) }
            default:
                if e.packed {
                    if plain.filter({ $0.shape == e.shape }).count >= 3 { out.append(e) }
                } else if !e.direct || directOK || packedShapes.contains(e.shape) { out.append(e) }
            }
        }
        let words = text.split(whereSeparator: \.isWhitespace).count
        guard out.count >= 2 || words >= 120, !out.isEmpty else { return [] }
        if out.count == 1, calloutLabels.contains(out[0].title.lowercased()) { return [] }
        return out.map { ($0.index, $0.title) }
    }

    /// A run of three or more backticks or tildes opening or closing a fence.
    private static func fenceRun(_ trimmed: String) -> (char: Character, length: Int, rest: String)? {
        guard let first = trimmed.first, first == "`" || first == "~" else { return nil }
        let run = trimmed.prefix { $0 == first }
        guard run.count >= 3 else { return nil }
        return (first, run.count, String(trimmed.dropFirst(run.count)).trimmingCharacters(in: .whitespaces))
    }

    /// "Step 2: Rebuild", "Phase 1: Schema", "Part 3: Notes", "Option A: Local",
    /// optionally wrapped in bold. Text after the colon is part of the title.
    static func numberedCandidate(_ raw: String) -> String? {
        if raw.hasPrefix(" ") || raw.hasPrefix("\t") { return nil }
        var s = raw.trimmingCharacters(in: .whitespaces)
        guard s.count <= 60 else { return nil }
        if s.hasPrefix("**"), s.hasSuffix("**"), s.count > 4 {
            s = String(s.dropFirst(2).dropLast(2)).trimmingCharacters(in: .whitespaces)
        }
        guard s.range(of: "^(?:Step|Phase|Part|Stage|Option)\\s+[A-Za-z0-9]{1,3}:\\s+\\S", options: .regularExpression) != nil,
              !s.contains(where: { ".!?;`".contains($0) }), !s.contains("**"),
              s.split(separator: " ").count <= 10 else { return nil }
        return s
    }

    private static let questionStarters: Set<String> = [
        "which", "should", "do", "does", "can", "could", "would", "will", "is", "are",
        "did", "why", "where", "when", "who", "here", "there", "this", "these", "those", "that", "following",
    ]
    private static let clauseVerbs: Set<String> = [
        "is", "are", "was", "were", "be", "been", "become", "becomes", "should", "will", "would",
        "can", "could", "must", "may", "might", "has", "have", "had", "does", "do", "did",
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
        // A plain colon line is a label, not a clause: real replies lead lists with
        // sentences like "A practical workflow is:" or "Take each module in turn:".
        // Such a lead-in has a verb of being or a modal, or runs past six words.
        // Bold lines keep the looser limit.
        if !bold {
            if words.count > 6 { return nil }
            if words.contains(where: { clauseVerbs.contains($0) }) { return nil }
        }
        // "What I changed" / "What I checked" are ordinary report titles, so a
        // first-person "I" is allowed right after "what"; every other
        // first or second person wording marks a sentence, not a title.
        let reportsOwnWork = words.count == 3 && head == "what" && words[1] == "i"
        if questionStarters.contains(head) { return nil }
        if !reportsOwnWork, words.contains(where: { pronouns.contains($0) }) { return nil }
        return s
    }
}
