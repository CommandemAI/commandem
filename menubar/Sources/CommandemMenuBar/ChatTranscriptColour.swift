import AppKit

// The colour layer's PURE helpers (design review 14). Every function here is
// deterministic text/attribute work with no view, no I/O and no theme read
// beyond the palette it is handed, so each is unit-testable and none can add
// layout cost: a colour is a foreground attribute baked into the cached
// fragment.

extension TranscriptDoc {

    // MARK: Code

    /// A code block coloured with the PALETTE (the active theme's syntax
    /// tokens, forced AA against the card) instead of the fixed dark/light
    /// sets. `diff`/`patch` get a line-prefix colouriser (SyntaxHighlight has
    /// no diff language); it colours foreground only here, and the Vivid
    /// bands are drawn by the layout manager, never as `.backgroundColor`.
    static func paletteCode(_ src: String, language: String?, style: Style) -> NSMutableAttributedString {
        let palette = style.palette
        let out = NSMutableAttributedString(string: src, attributes: [
            .font: style.mono, .foregroundColor: NSColor.labelColor,
        ])
        let lang = language?.lowercased()
        if lang == "diff" || lang == "patch" {
            if style.colour.atLeast(.balanced) {
                colourDiff(out, palette: palette, bands: style.colour == .vivid)
            }
            return out
        }
        // Each token ink is re-solved against the card it actually sits on (the washed card at Balanced
        // and Vivid), once per token per block.
        let card = palette.codeCardFill(style.colour)
        var solved: [TranscriptPalette.Token: NSColor] = [:]
        for run in SyntaxHighlight.tokenRuns(code: src, language: language) {
            guard NSMaxRange(run.range) <= out.length else { continue }
            let token = syntaxToken(run.token)
            let ink = solved[token] ?? legible(palette.color(token), on: card)
            solved[token] = ink
            out.addAttribute(.foregroundColor, value: ink, range: run.range)
        }
        return out
    }

    static func syntaxToken(_ t: SyntaxHighlight.Token) -> TranscriptPalette.Token {
        switch t {
        case .keyword: return .synKeyword
        case .string: return .synString
        case .comment: return .synComment
        case .number: return .synNumber
        case .type: return .synType
        }
    }

    enum DiffLineKind: Equatable { case add, del, hunk, file, context }

    /// Classify one diff line by its prefix. `+++`/`---` are file headers
    /// (not additions or deletions); `@@` is a hunk header.
    static func diffLineKind(_ line: Substring) -> DiffLineKind {
        if line.hasPrefix("+++") || line.hasPrefix("---") { return .file }
        if line.hasPrefix("@@") { return .hunk }
        if line.hasPrefix("+") { return .add }
        if line.hasPrefix("-") { return .del }
        return .context
    }

    static func colourDiff(_ text: NSMutableAttributedString, palette: TranscriptPalette, bands: Bool = false) {
        let ns = text.string as NSString
        var loc = 0
        while loc < ns.length {
            let line = ns.lineRange(for: NSRange(location: loc, length: 0))
            let body = ns.substring(with: line).trimmingCharacters(in: .newlines)
            let colour: NSColor?
            switch diffLineKind(Substring(body)) {
            case .add: colour = palette.color(.diffAdd)
            case .del: colour = palette.color(.diffDel)
            case .hunk, .file: colour = palette.color(.meta)
            case .context: colour = nil
            }
            if let colour { text.addAttribute(.foregroundColor, value: colour, range: line) }
            let kind = diffLineKind(Substring(body))
            if kind == .file, body.hasPrefix("+++") {
                // The file line becomes a pill, hugged to its text (drawn, not
                // `.backgroundColor`, which would fill the whole line fragment).
                let content = NSRange(location: line.location, length: (body as NSString).length)
                text.addAttributes([bandAttr: BandDecoration(kind: .pill, color: palette.color(.info), alpha: 0.16),
                                    .foregroundColor: palette.color(.ink)], range: content)
            } else if bands, kind == .add || kind == .del {
                text.addAttribute(bandAttr, value: BandDecoration(kind: .line,
                    color: palette.color(kind == .add ? .diffAdd : .diffDel), alpha: 0.12), range: line)
            }
            loc = NSMaxRange(line)
        }
    }
}

// MARK: - Tool families (review 14 section 1)

/// Three families, not seven hues: what the agent LOOKED at, CHANGED, or ACTED
/// with. Only the Claude tool names are mapped; Codex, Gemini and local tool
/// names fall to the neutral gear and their raw name (not verified against
/// those adapters, so not guessed).
enum ToolFamily: Equatable {
    case look, change, act, other

    static func of(_ toolName: String) -> ToolFamily {
        switch toolName {
        case "Read", "Grep", "Glob", "LS", "NotebookRead", "WebFetch", "WebSearch": return .look
        case "Edit", "Write", "MultiEdit", "NotebookEdit": return .change
        case "Bash", "BashOutput", "KillShell", "Task", "Agent": return .act
        default: return .other
        }
    }

    var glyph: String {
        switch self {
        case .look: return "\u{25C7}"    // ◇
        case .change: return "\u{270E}"  // ✎
        case .act: return "\u{276F}"     // ❯
        case .other: return "\u{2699}"   // ⚙
        }
    }

    var token: TranscriptPalette.Token? {
        switch self {
        case .look: return .toolLook
        case .change: return .toolChange
        case .act: return .toolAct
        case .other: return nil
        }
    }

    /// The whole collapsed row for an agent start: `Started agent: <description> (<type>)` from the call's
    /// arguments, never the raw JSON, at every colour level (owner wording, 2026-11-13). Missing fields
    /// degrade (description only, type only) and a call with neither shows the tool name. nil for any
    /// other tool. One formatter for the settled document and the live row, so both say the same thing.
    static let agentStartVerb = "Started"
    static let agentSummaryCap = 110
    static func agentSummary(name: String, input: String) -> String? {
        guard name == "Task" || name == "Agent" else { return nil }
        var description = "", type = ""
        if let data = input.data(using: .utf8),
           let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any] {
            description = (object["description"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            type = (object["subagent_type"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        }
        description = description.replacingOccurrences(of: "\n", with: " ")
        if description.count > agentSummaryCap { description = String(description.prefix(agentSummaryCap)) + "\u{2026}" }
        if type.count > 40 { type = String(type.prefix(40)) + "\u{2026}" }
        switch (description.isEmpty, type.isEmpty) {
        case (false, false): return "\(agentStartVerb) agent: \(description) (\(type))"
        case (false, true): return "\(agentStartVerb) agent: \(description)"
        case (true, false): return "\(agentStartVerb) agent (\(type))"
        case (true, true): return name
        }
    }

    /// "Read", "Searched", "Fetched", "Edited", "Wrote", "Ran", "Started";
    /// nil for an unmapped tool (the caller keeps the raw name).
    static func verb(_ toolName: String) -> String? {
        switch toolName {
        case "Read", "NotebookRead", "LS": return "Read"
        case "Grep", "Glob", "WebSearch": return "Searched"
        case "WebFetch": return "Fetched"
        case "Edit", "MultiEdit", "NotebookEdit": return "Edited"
        case "Write": return "Wrote"
        case "Bash", "BashOutput", "KillShell": return "Ran"
        case "Task", "Agent": return "Started"
        default: return nil
        }
    }
}

/// How a tool row ends: the mark and the semantic token it is coloured with.
/// Only the failed part is red (review 14): a neutral exit stays meta.
enum ToolOutcome: Equatable {
    case running, ok, failed, declined, neutral(String)

    var mark: String {
        switch self {
        case .running: return "\u{2026}"
        case .ok: return "\u{2713}"
        case .failed: return "\u{2715}"
        case .declined: return "?"
        case .neutral(let label): return label
        }
    }

    var token: TranscriptPalette.Token {
        switch self {
        case .running: return .info
        case .ok: return .good
        case .failed: return .bad
        case .declined: return .warn
        case .neutral: return .meta
        }
    }
}

// MARK: - Folded step summary (review 14 section 2.3)

/// `◇ Read 4 files · ✎ Edited 2 · ❯ Ran 3 commands · ✕ 1 failed`: family
/// counts in plain words, glyph in the family token, words in meta, ONLY the
/// failed segment in bad.
enum StepSummary {
    struct Segment: Equatable {
        var text: String
        var token: TranscriptPalette.Token?
        /// Glyph prefix, coloured by `token`; `text` is the words after it.
        var glyph: String?
    }

    static func segments(toolNames: [String], failed: Int) -> [Segment] {
        var perFamily: [ToolFamily: [String]] = [:]
        var others: [String] = [], otherCounts: [String: Int] = [:]
        for name in toolNames where !name.isEmpty {
            let f = ToolFamily.of(name)
            if f == .other {
                if otherCounts[name] == nil { others.append(name) }
                otherCounts[name, default: 0] += 1
            } else { perFamily[f, default: []].append(name) }
        }
        var out: [Segment] = []
        if let look = perFamily[.look] {
            let allRead = look.allSatisfy { ["Read", "NotebookRead", "LS"].contains($0) }
            let n = look.count
            out.append(.init(text: allRead ? "Read \(n) file\(n == 1 ? "" : "s")" : "Looked up \(n)",
                             token: .toolLook, glyph: ToolFamily.look.glyph))
        }
        if let change = perFamily[.change] {
            out.append(.init(text: "Edited \(change.count)", token: .toolChange, glyph: ToolFamily.change.glyph))
        }
        if let act = perFamily[.act] {
            let tasks = act.filter { ["Task", "Agent"].contains($0) }.count
            let cmds = act.count - tasks
            var words: [String] = []
            if cmds > 0 { words.append("Ran \(cmds) command\(cmds == 1 ? "" : "s")") }
            if tasks > 0 { words.append("Started \(tasks) agent\(tasks == 1 ? "" : "s")") }
            out.append(.init(text: words.joined(separator: ", "), token: .toolAct, glyph: ToolFamily.act.glyph))
        }
        for name in others.prefix(2) {
            let n = otherCounts[name] ?? 0
            out.append(.init(text: n > 1 ? "\(name) \u{00D7}\(n)" : name, token: nil, glyph: ToolFamily.other.glyph))
        }
        if failed > 0 {
            out.append(.init(text: "\(failed) failed", token: .bad, glyph: "\u{2715}"))
        }
        return out
    }

    /// The plain string of the segments, e.g. for tests and accessibility.
    static func plain(_ segments: [Segment]) -> String {
        segments.map { ($0.glyph.map { $0 + " " } ?? "") + $0.text }.joined(separator: "  \u{00B7}  ")
    }
}

// MARK: - Callouts (review 14 section 1)

/// Deterministic triggers apply at every level; the "ends with ?" heuristic is
/// Vivid only. Vivid is the DEFAULT level by owner decision (2026-11-12), so
/// the heuristic is on by default; it is unscored beyond the small labelled
/// corpus in ChatColourCorpusTests, whose precision is reported, not gated.
enum Callout {
    /// A GitHub alert quote: `> [!NOTE]`, `[!WARNING]`, `[!IMPORTANT]`, ...
    static func alertKind(_ quote: String) -> String? {
        let first = quote.trimmingCharacters(in: .whitespacesAndNewlines)
            .split(separator: "\n", maxSplits: 1, omittingEmptySubsequences: true).first.map(String.init) ?? ""
        let t = first.trimmingCharacters(in: CharacterSet(charactersIn: "> ").union(.whitespaces)).uppercased()
        for kind in ["NOTE", "TIP", "IMPORTANT", "WARNING", "CAUTION"] where t == "[!\(kind)]" { return kind }
        return nil
    }

    /// True when the block after `index` is an `options` fence: the paragraph
    /// directly before it is the question being asked.
    static func precedesOptions(_ blocks: [MarkdownText.Block], at index: Int) -> Bool {
        guard index + 1 < blocks.count, case .code(_, let lang) = blocks[index + 1] else { return false }
        let l = lang?.lowercased()
        return l == "options" || l == "options-multi"
    }

    /// The Vivid-only heuristic: a final paragraph ending in a question mark.
    static func endsWithQuestion(_ prose: String) -> Bool {
        prose.trimmingCharacters(in: .whitespacesAndNewlines).hasSuffix("?")
    }
}

// MARK: - Status words (Vivid only, strict match)

/// Colour for a status word, matched STRICTLY (review 14): glyphs anywhere;
/// UPPER-CASE words anywhere; lower/title-case forms only as the first word of
/// a list item, a whole table cell, or after a trailing colon. "error" in the
/// middle of a sentence stays ink. Unscored heuristic: it runs only at Vivid,
/// which is the default level by owner decision (2026-11-12), so it is on by
/// default. A small labelled corpus (ChatColourCorpusTests) reports its
/// precision; it is not a gate. Bounded: 12,000 characters, 60 matches.
enum StatusWords {
    enum Context { case prose, listItem, tableCell }

    static let maxCharacters = 12_000
    static let maxMatches = 60

    private static let glyphs: [Character: TranscriptPalette.Token] = [
        "\u{2713}": .good, "\u{2714}": .good, "\u{2705}": .good,
        "\u{2717}": .bad, "\u{2715}": .bad, "\u{274C}": .bad, "\u{26A0}": .warn,
    ]
    private static let words: [String: TranscriptPalette.Token] = [
        "PASS": .good, "PASSED": .good, "OK": .good, "DONE": .good,
        "FAIL": .bad, "FAILED": .bad, "ERROR": .bad, "BLOCKED": .bad,
        "WARNING": .warn, "TODO": .info, "SKIPPED": .meta,
    ]
    // UPPER-CASE anywhere.
    private static let upper = try! NSRegularExpression(
        pattern: "\\b(PASSED|PASS|FAILED|FAIL|ERROR|WARNING|BLOCKED|DONE|TODO|OK|SKIPPED)\\b")
    private static let firstWord = try! NSRegularExpression(
        pattern: "^\\s*([A-Za-z]+)\\b")
    private static let afterColonAtLineEnd = try! NSRegularExpression(
        pattern: ":\\s+([A-Za-z]+)\\s*$", options: [.anchorsMatchLines])

    static func runs(in text: String, context: Context) -> [(range: NSRange, token: TranscriptPalette.Token)] {
        guard text.count <= maxCharacters else { return [] }
        let ns = text as NSString
        let full = NSRange(location: 0, length: ns.length)
        var out: [(NSRange, TranscriptPalette.Token)] = []
        func add(_ r: NSRange, _ t: TranscriptPalette.Token) {
            if out.count < maxMatches, !out.contains(where: { NSIntersectionRange($0.0, r).length > 0 }) { out.append((r, t)) }
        }
        var i = 0
        for ch in text {
            let len = (String(ch) as NSString).length
            if let t = glyphs[ch] { add(NSRange(location: i, length: len), t) }
            i += len
        }
        for m in upper.matches(in: text, range: full) {
            if let t = words[ns.substring(with: m.range)] { add(m.range, t) }
        }
        func lower(_ r: NSRange) {
            let w = ns.substring(with: r)
            if let t = words[w.uppercased()], w.uppercased() != w { add(r, t) }
        }
        switch context {
        case .listItem:
            if let m = firstWord.firstMatch(in: text, range: full) { lower(m.range(at: 1)) }
        case .tableCell:
            let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
            let r = ns.range(of: trimmed)
            if !trimmed.isEmpty, trimmed.allSatisfy({ $0.isLetter }), r.location != NSNotFound { lower(r) }
        case .prose:
            for m in afterColonAtLineEnd.matches(in: text, range: full) { lower(m.range(at: 1)) }
        }
        return out.sorted { $0.0.location < $1.0.location }
    }
}

// MARK: - Inline tints (Vivid)

extension TranscriptDoc {
    /// Inline code is resolved with a tinted background (resolveInline); a link
    /// carries `.link`. Neither may be recoloured. (Not "is the font fixed
    /// pitch": a Monospaced chat design makes ALL prose fixed pitch.)
    static func isLinkOrInlineCode(_ text: NSAttributedString, at location: Int) -> Bool {
        guard location < text.length else { return false }
        if text.attribute(.link, at: location, effectiveRange: nil) != nil { return true }
        if text.attribute(.backgroundColor, at: location, effectiveRange: nil) != nil { return true }
        return false
    }

    /// Colour status words in an already-resolved run, by the strict rules in
    /// `StatusWords`. Foreground only; never inside code.
    static func tintStatusWords(_ text: NSMutableAttributedString, context: StatusWords.Context,
                                palette: TranscriptPalette) {
        for run in StatusWords.runs(in: text.string, context: context) {
            guard NSMaxRange(run.range) <= text.length else { continue }
            // Never recolour a link or inline code (they carry their own ink).
            if Self.isLinkOrInlineCode(text, at: run.range.location) { continue }
            text.addAttribute(.foregroundColor, value: palette.color(run.token), range: run.range)
        }
    }

    private static let figure = try! NSRegularExpression(
        pattern: "\\b\\d+(?:\\.\\d+)?(?:(?:ms|s|KB|MB|GB|x)\\b|%)")
    private static let path = try! NSRegularExpression(
        pattern: "(?:(?<=\\s)|^)(?:~|\\.{1,2})?/[A-Za-z0-9_.\\-]+(?:/[A-Za-z0-9_.\\-]+)+")

    /// Numbers with a unit take the number token; file paths the code ink.
    /// Vivid only; on by default because Vivid is the default (owner decision
    /// 2026-11-12). The noisiest detector; unscored (see ChatColourCorpusTests).
    static func tintFigures(_ text: NSMutableAttributedString, palette: TranscriptPalette) {
        guard text.length <= StatusWords.maxCharacters else { return }
        let full = NSRange(location: 0, length: text.length)
        var n = 0
        for m in figure.matches(in: text.string, range: full) where n < StatusWords.maxMatches {
            if !isLinkOrInlineCode(text, at: m.range.location) {
                text.addAttribute(.foregroundColor, value: palette.color(.synNumber), range: m.range)
                n += 1
            }
        }
        for m in path.matches(in: text.string, range: full) where n < StatusWords.maxMatches {
            if !isLinkOrInlineCode(text, at: m.range.location) {
                text.addAttribute(.foregroundColor, value: palette.color(.codeInk), range: m.range)
                n += 1
            }
        }
    }
}
