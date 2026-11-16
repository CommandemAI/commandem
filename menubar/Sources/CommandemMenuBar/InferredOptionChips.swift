import Foundation

/// Inferred option chips: when an assistant message ends with a short list of
/// choices but carries no ```options fence (Codex, Gemini CLI and Antigravity
/// do not emit one), the list is rewritten to the same fence at DOCUMENT-BUILD
/// time so every provider's choices render as the same tappable chips.
///
/// Pure: no I/O, no state, no view access. Callers pass only committed
/// (complete) assistant messages; the live streaming bubble never goes
/// through here. A wrong inference is harmless by construction because a
/// chip tap only FILLS THE COMPOSER (`copyToComposer`); it never sends.
enum InferredOptionChips {
    struct Inference: Equatable {
        /// Message text before the list, trailing blank lines trimmed.
        let lead: String
        /// Item text with the marker stripped.
        let items: [String]
    }

    /// The text to render: the original, or the original with the trailing
    /// list replaced by an ```options fence.
    static func rewrite(_ text: String, role: String) -> String {
        guard let inf = infer(text, role: role) else { return text }
        return inf.lead + (inf.lead.isEmpty ? "" : "\n\n")
            + "```options\n" + inf.items.joined(separator: "\n") + "\n```\n"
    }

    static let minItems = 2
    static let maxItems = 6
    static let maxItemLength = 80

    static func infer(_ text: String, role: String) -> Inference? {
        guard role == "assistant", text.count <= 4_000 else { return nil }
        // A message that already carries a fence is the agent's own choice
        // block (Claude); never second-guess it.
        if text.range(of: "```options", options: .caseInsensitive) != nil { return nil }
        var lines = text.components(separatedBy: "\n")
        while let l = lines.last, l.trimmingCharacters(in: .whitespaces).isEmpty { lines.removeLast() }

        // The trailing run of list lines. A non-marker line directly above an
        // item (a wrapped continuation, or the lead-in) ends the run.
        var rawItems: [String] = []
        while let l = lines.last, isListLine(l) {
            // Nested (indented) items are a structure, not a menu.
            if l.hasPrefix("\t") || l.hasPrefix("  ") { return nil }
            rawItems.insert(l, at: 0)
            lines.removeLast()
        }
        guard (minItems...maxItems).contains(rawItems.count) else { return nil }
        // A wrapped item leaves an indented continuation line above the run.
        if let above = lines.last, above.hasPrefix("  ") || above.hasPrefix("\t"),
           !above.trimmingCharacters(in: .whitespaces).isEmpty { return nil }

        var items: [String] = []
        for raw in rawItems {
            guard let item = itemText(raw), !item.isEmpty,
                  item.count <= maxItemLength, !isLinkOnly(item), !hasLongCodeSpan(item) else { return nil }
            items.append(item.replacingOccurrences(of: "**", with: ""))
        }

        // The paragraph directly above the list.
        var para: [String] = []
        var j = lines.count - 1
        while j >= 0, lines[j].trimmingCharacters(in: .whitespaces).isEmpty { j -= 1 }
        while j >= 0, !lines[j].trimmingCharacters(in: .whitespaces).isEmpty { para.insert(lines[j], at: 0); j -= 1 }
        let lead = para.joined(separator: " ").trimmingCharacters(in: .whitespaces)
        guard asksForChoice(lead: lead) else { return nil }

        var head = lines
        while let l = head.last, l.trimmingCharacters(in: .whitespaces).isEmpty { head.removeLast() }
        return Inference(lead: head.joined(separator: "\n"), items: items)
    }

    static func isListLine(_ line: String) -> Bool { itemText(line) != nil }

    static func itemText(_ line: String) -> String? {
        guard let r = line.range(of: "^\\s*(?:[-*\u{2022}]|\\d+[.)])\\s+", options: .regularExpression) else { return nil }
        return String(line[r.upperBound...]).trimmingCharacters(in: .whitespaces)
    }

    private static func isLinkOnly(_ item: String) -> Bool {
        item.range(of: "^(\\[[^\\]]*\\]\\([^)]*\\)|<?https?://\\S+>?)$", options: .regularExpression) != nil
    }

    /// A code span that is both long in absolute terms and more than half the
    /// item reads as a command or path being reported, not a choice. Short
    /// spans (`fetchAll`) are fine: agents backtick option names.
    private static func hasLongCodeSpan(_ item: String) -> Bool {
        if item.count <= 40 { return false }
        var longest = 0
        let parts = item.components(separatedBy: "`")
        guard parts.count >= 3 else { return false }
        for (i, p) in parts.enumerated() where i % 2 == 1 { longest = max(longest, p.count) }
        return longest > 24 && longest * 2 > item.count
    }

    private static let reportWords = "changed|changes|found|updated|added|fixed|ran|created|made|completed|summary|finished|touched|checked|observations"
    private static let strongCue = "choose|pick|let me know|tell me|should i|do you want|would you like|which (?:one|of|do|should|would|option|approach|direction|do)|confirm|your call|report back|up to you|let me know which|tell me which|which of these"
    private static let leadCue = strongCue + "|options?|prefer|decide|decision|how should|what should|what would|what do"
    /// First-person agent intent or a changelog lead-in: a hard negative even
    /// when a choice cue is present ("I considered a few options:").
    private static let intent = "i'm going to|i am going to|i will|i'll|here is|here are|i changed|i considered|i've|i have (?:changed|added|made|updated)"

    /// Only the paragraph directly above the list is read. It asks when it
    /// ends "?" or carries a choice cue, unless its last sentence states what
    /// the agent itself did or will do. A colon alone never qualifies.
    static func asksForChoice(lead: String) -> Bool {
        let l = lead.lowercased()
        func has(_ pattern: String, in s: String) -> Bool {
            s.range(of: "\\b(?:\(pattern))\\b", options: .regularExpression) != nil
        }
        let lastSentence = l.components(separatedBy: CharacterSet(charactersIn: ".?!"))
            .map { $0.trimmingCharacters(in: .whitespaces) }.last { !$0.isEmpty } ?? l
        let lastWithMark = l.hasSuffix("?") ? "" : lastSentence
        if has(intent, in: lastWithMark) { return false }
        if has(reportWords, in: l) && !l.hasSuffix("?") && !has(strongCue, in: l) { return false }
        if l.hasSuffix("?") { return true }
        return has(leadCue, in: l)
    }
}
