import AppKit

/// A text-only projection for the local document pane. This accepts source,
/// never a URL: no view, image decoder, HTML importer or resource loader runs.
/// Unsupported Markdown stays literal. File eligibility belongs to the caller.
@MainActor
enum PassiveMarkdownDocument {
    struct Result {
        let attributed: NSAttributedString
        /// Characters excluded by the input budgets plus characters omitted
        /// from the projection budget (which may include expanded references).
        let hiddenCharacters: Int
    }

    static func render(_ source: String) -> Result {
        // Slice BEFORE either block or inline parsing. A physical bound also
        // handles a single grapheme containing arbitrarily many combining marks.
        let slice = DisplaySlice.head(source)
        let physical = prefix(String(slice.shown), utf16Limit: DisplaySlice.cap)
        let blocks = blocksPreservingHTML(physical.shown)
        let references = referenceDefinitions(in: blocks)
        let writer = Writer(hidden: slice.hidden + physical.hidden)
        let body = NSFont.systemFont(ofSize: NSFont.systemFontSize)
        for (index, block) in blocks.enumerated() {
            if index > 0 { writer.append("\n\n", font: body) }
            switch block {
            case .prose(let text):
                inline(text, font: body, references: references, writer: writer)
            case .heading(let level, let text):
                inline(text, font: .boldSystemFont(ofSize: MarkdownText.headingSize(level, scale: 1)),
                       references: references, writer: writer)
            case .list(let items):
                for (itemIndex, item) in items.enumerated() {
                    if itemIndex > 0 { writer.append("\n", font: body) }
                    writer.append(String(repeating: "  ", count: min(item.indent, 16)) + item.marker + " ", font: body)
                    inline(item.body, font: body, references: references, writer: writer)
                }
            case .quote(let text):
                writer.append("│ ", font: body)
                inline(text, font: body, references: references, writer: writer)
            case .rule:
                writer.append("───", font: body)
            case .code(let text, _):
                writer.append(text, font: .monospacedSystemFont(ofSize: body.pointSize, weight: .regular))
            case .image(let alt, _):
                writer.append(alt, font: body)
            case .table(let table):
                for (rowIndex, row) in ([table.headers] + table.rows).enumerated() {
                    if rowIndex > 0 { writer.append("\n", font: body) }
                    for (column, cell) in row.enumerated() {
                        if column > 0 { writer.append("\t", font: body) }
                        inline(cell, font: rowIndex == 0 ? .boldSystemFont(ofSize: body.pointSize) : body,
                               references: references, writer: writer)
                    }
                }
            }
        }
        let range = NSRange(location: 0, length: writer.text.length)
        // Defense in depth; only native, explicitly chosen attributes are
        // constructed below. Never bridge a parsed Markdown/HTML attachment.
        writer.text.removeAttribute(.link, range: range)
        writer.text.removeAttribute(.attachment, range: range)
        return Result(attributed: NSAttributedString(attributedString: writer.text), hiddenCharacters: writer.hidden)
    }

    private static func prefix(_ text: String, utf16Limit: Int) -> (shown: String, hidden: Int) {
        var used = 0
        var end = text.startIndex
        while end < text.endIndex {
            let next = text.index(after: end)
            let size = text[end..<next].utf16.count
            guard size <= utf16Limit - used else { break }
            used += size
            end = next
        }
        return (String(text[..<end]), text[end...].count)
    }

    private static func blocksPreservingHTML(_ source: String) -> [MarkdownText.Block] {
        var inCode = false
        var literalStart: String.Index?
        // CRLF is one Swift Character; Foundation's line ranges preserve its
        // boundaries without missing a raw block after an earlier paragraph.
        source.enumerateSubstrings(in: source.startIndex..<source.endIndex, options: .byLines) { line, range, _, stop in
            let trimmed = (line ?? "").trimmingCharacters(in: .whitespaces)
            if trimmed.hasPrefix("```") { inCode.toggle() }
            if !inCode, trimmed.hasPrefix("<") || trimmed.hasPrefix("{") {
                // Conservative boundary: once a raw HTML/MDX block starts,
                // the remainder is literal, including Markdown-looking lines
                // within tags. No HTML parser is needed to guess its end.
                literalStart = range.lowerBound
                stop = true
            }
        }
        if let literalStart {
            // Block separators are emitted below. Strip only trailing line
            // terminators from the parsed prefix: CRLF blank lines otherwise
            // survive the shared parser as an extra prose block.
            var parsedPrefix = String(source[..<literalStart])
            while parsedPrefix.last?.isNewline == true { parsedPrefix.removeLast() }
            var blocks = blocksPreservingImageLines(parsedPrefix)
            blocks.append(.code(String(source[literalStart...]), nil))
            return blocks
        }
        return blocksPreservingImageLines(source)
    }

    private static func escapable(_ value: Character) -> Bool {
        guard value.unicodeScalars.count == 1, let scalar = value.unicodeScalars.first else { return false }
        switch scalar.value {
        case 33...47, 58...64, 91...96, 123...126: return true
        default: return false
        }
    }

    private static func blocksPreservingImageLines(_ source: String) -> [MarkdownText.Block] {
        // The shared standalone-image recognizer intentionally keeps only
        // the first alt and URL. Recover the source line so multiple inline
        // images or trailing prose do not disappear in a passive document.
        var imageLines: [String] = []
        var inCode = false
        for line in source.components(separatedBy: "\n") {
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if trimmed.hasPrefix("```") { inCode.toggle(); continue }
            if !inCode, MarkdownText.blockImage(trimmed) != nil { imageLines.append(line) }
        }
        var imageIndex = 0
        return MarkdownText.parseBlocksUncapped(from: source).map { block in
            guard case .image = block, imageIndex < imageLines.count else { return block }
            let line = imageLines[imageIndex]
            imageIndex += 1
            return .prose(line)
        }
    }

    @MainActor
    private final class Writer {
        let text = NSMutableAttributedString()
        var hidden: Int
        // Bound delimiter lookahead as well as output; malformed repeated
        // openers must not make a capped input quadratic on the main actor.
        var scanBudget = DisplaySlice.cap * 8
        init(hidden: Int) { self.hidden = hidden }

        func append(_ value: String, font: NSFont, characterCount: Int? = nil) {
            let remaining = DisplaySlice.cap - text.length
            guard remaining > 0 else {
                hidden += characterCount ?? value.count
                return
            }
            let bounded = PassiveMarkdownDocument.prefix(value, utf16Limit: remaining)
            hidden += bounded.hidden
            text.append(NSAttributedString(string: bounded.shown,
                                           attributes: [.font: font, .foregroundColor: NSColor.labelColor]))
        }
    }

    private struct Reference {
        let destination: String
        let characterCount: Int
    }

    private static func key(_ value: String) -> String {
        value.split(whereSeparator: { $0.isWhitespace }).joined(separator: " ").lowercased()
    }

    private static func referenceDefinitions(in blocks: [MarkdownText.Block]) -> [String: Reference] {
        var result: [String: Reference] = [:]
        // Code blocks are excluded. Definitions remain visibly literal in the
        // document rather than silently hiding source that resembles metadata.
        for block in blocks {
            guard case .prose(let text) = block else { continue }
            for line in text.components(separatedBy: "\n") {
                if let (normalized, reference) = definition(line), result[normalized] == nil {
                    result[normalized] = reference
                }
            }
        }
        return result
    }

    private static func definition(_ line: String) -> (String, Reference)? {
        let value = line.trimmingCharacters(in: .whitespaces)
        guard value.hasPrefix("["), let close = value.range(of: "]:") else { return nil }
        let label = String(value[value.index(after: value.startIndex)..<close.lowerBound])
        let target = destination(String(value[close.upperBound...]))
        let normalized = key(label)
        guard !normalized.isEmpty, !target.isEmpty else { return nil }
        return (normalized, Reference(destination: target, characterCount: target.count))
    }

    private static func destination(_ value: String) -> String {
        let trimmed = value.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.hasPrefix("<"), let end = trimmed.dropFirst().firstIndex(of: ">") {
            return String(trimmed[trimmed.index(after: trimmed.startIndex)..<end])
        }
        return String(trimmed.prefix(while: { !$0.isWhitespace }))
    }

    private struct Link {
        let label: String
        let destination: String
        let destinationCount: Int
        let end: Int
    }

    /// Balanced delimiters only; malformed/unknown forms remain source text.
    private static func closing(_ characters: [Character], from start: Int,
                                open: Character, close: Character, writer: Writer) -> Int? {
        var depth = 0
        var position = start
        while position < characters.count {
            guard writer.scanBudget > 0 else { return nil }
            writer.scanBudget -= 1
            let value = characters[position]
            if value == "\\" { position += 2; continue }
            if value == open { depth += 1 }
            if value == close {
                depth -= 1
                if depth == 0 { return position }
            }
            position += 1
        }
        return nil
    }

    private static func link(_ characters: [Character], at start: Int,
                             references: [String: Reference], writer: Writer) -> Link? {
        guard let endLabel = closing(characters, from: start, open: "[", close: "]", writer: writer) else { return nil }
        let label = String(characters[(start + 1)..<endLabel])
        let next = endLabel + 1
        if next < characters.count, characters[next] == "(",
           let end = closing(characters, from: next, open: "(", close: ")", writer: writer) {
            let target = destination(String(characters[(next + 1)..<end]))
            return Link(label: label, destination: target, destinationCount: target.count, end: end + 1)
        }
        if next < characters.count, characters[next] == "[",
           let end = closing(characters, from: next, open: "[", close: "]", writer: writer) {
            let explicit = String(characters[(next + 1)..<end])
            guard let target = references[key(explicit.isEmpty ? label : explicit)] else { return nil }
            return Link(label: label, destination: target.destination,
                        destinationCount: target.characterCount, end: end + 1)
        }
        guard let target = references[key(label)] else { return nil }
        return Link(label: label, destination: target.destination,
                    destinationCount: target.characterCount, end: next)
    }

    private static func inline(_ source: String, font: NSFont,
                               references: [String: Reference], writer: Writer, depth: Int = 0) {
        // HTML/MDX is source text, including its attributes and expressions.
        // Never pass it to an importer or a Markdown parser that may hide tags.
        guard depth < 8 else { writer.append(source, font: font); return }
        let lines = source.components(separatedBy: "\n")
        if lines.contains(where: { definition($0) != nil }) {
            for (index, line) in lines.enumerated() {
                if index > 0 { writer.append("\n", font: font) }
                if definition(line) != nil { writer.append(line, font: font) }
                else { inline(line, font: font, references: references, writer: writer, depth: depth + 1) }
            }
            return
        }
        let characters = Array(source)
        var position = 0
        var plain = ""
        func flush() {
            guard !plain.isEmpty else { return }
            // Only emphasis is interpreted in ordinary spans. Link/image/code
            // delimiters are handled separately and never reach this parser.
            if plain.contains("[") || plain.contains("`") {
                writer.append(plain, font: font)
            } else {
                let options = AttributedString.MarkdownParsingOptions(
                    interpretedSyntax: .inlineOnlyPreservingWhitespace,
                    failurePolicy: .returnPartiallyParsedIfPossible)
                let parsed = (try? AttributedString(markdown: plain, options: options)) ?? AttributedString(plain)
                for run in parsed.runs {
                    var resolved = font
                    if let intent = run.inlinePresentationIntent {
                        if intent.contains(.stronglyEmphasized) {
                            resolved = NSFontManager.shared.convert(resolved, toHaveTrait: .boldFontMask)
                        }
                        if intent.contains(.emphasized) {
                            resolved = NSFontManager.shared.convert(resolved, toHaveTrait: .italicFontMask)
                        }
                    }
                    writer.append(String(parsed.characters[run.range]), font: resolved)
                }
            }
            plain = ""
        }
        while position < characters.count {
            if writer.scanBudget <= 0 || characters[position] == "<" || characters[position] == "{" {
                flush()
                writer.append(String(characters[position...]), font: font)
                return
            }
            if characters[position] == "\\", position + 1 < characters.count,
               escapable(characters[position + 1]) {
                flush()
                writer.append(String(characters[position + 1]), font: font)
                position += 2
                continue
            }
            if characters[position] == "`" {
                var ticks = 1
                while position + ticks < characters.count, characters[position + ticks] == "`" { ticks += 1 }
                var end = position + ticks
                var found: Int?
                while end < characters.count {
                    guard writer.scanBudget > 0 else { break }
                    writer.scanBudget -= 1
                    if characters[end] != "`" { end += 1; continue }
                    var count = 1
                    while end + count < characters.count, characters[end + count] == "`" { count += 1 }
                    if count == ticks { found = end; break }
                    end += count
                }
                if let end = found {
                    flush()
                    writer.append(String(characters[(position + ticks)..<end]),
                                  font: .monospacedSystemFont(ofSize: font.pointSize, weight: .regular))
                    position = end + ticks
                    continue
                }
                plain += String(repeating: "`", count: ticks)
                position += ticks
                continue
            }
            let image = characters[position] == "!" && position + 1 < characters.count && characters[position + 1] == "["
            if image || characters[position] == "[",
               let token = link(characters, at: position + (image ? 1 : 0), references: references, writer: writer) {
                flush()
                if image {
                    writer.append(token.label, font: font)
                } else {
                    inline(token.label, font: font, references: references, writer: writer, depth: depth + 1)
                    writer.append(" (", font: font)
                    writer.append(token.destination, font: font, characterCount: token.destinationCount)
                    writer.append(")", font: font)
                }
                position = token.end
                continue
            }
            plain.append(characters[position])
            position += 1
        }
        flush()
    }
}
