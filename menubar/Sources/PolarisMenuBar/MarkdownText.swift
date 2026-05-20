import SwiftUI

// MarkdownText renders an assistant/user chat message with enough
// markdown to read like Claude's own chat instead of flat punctuation:
// fenced ``` code blocks (monospaced, scrollable), ATX headings,
// bullet/numbered lists with hanging indent, blockquotes, horizontal
// rules, and inline markdown (bold, italic, `code`, links) for prose.
// Deliberately dependency-free: SwiftUI's Text can't render
// block-level markdown structurally, so blocks are parsed here
// line-wise and styled with native views, and prose runs through
// inline AttributedString parsing with whitespace preserved. No
// markdown-engine dependency (stdlib-first doctrine intact). Known
// limit: GFM tables are left as monospaced prose, not gridded.
struct MarkdownText: View {
    let text: String

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(Array(Self.cachedBlocks(text).enumerated()), id: \.offset) { _, blk in
                switch blk {
                case .prose(let s):
                    Text(inlineMarkdown(s))
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)

                case .heading(let level, let s):
                    Text(inlineMarkdown(s))
                        .font(.system(size: headingSize(level),
                                      weight: .bold))
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(.top, level <= 2 ? 4 : 2)

                case .list(let items):
                    VStack(alignment: .leading, spacing: 4) {
                        ForEach(Array(items.enumerated()), id: \.offset) { _, it in
                            HStack(alignment: .firstTextBaseline, spacing: 6) {
                                Text(it.marker)
                                    .font(.callout.monospacedDigit())
                                    .foregroundStyle(.secondary)
                                Text(inlineMarkdown(it.body))
                                    .textSelection(.enabled)
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                            .padding(.leading, CGFloat(it.indent) * 16)
                        }
                    }

                case .quote(let s):
                    HStack(alignment: .top, spacing: 8) {
                        RoundedRectangle(cornerRadius: 1)
                            .fill(Color.secondary.opacity(0.5))
                            .frame(width: 3)
                        Text(inlineMarkdown(s))
                            .foregroundStyle(.secondary)
                            .textSelection(.enabled)
                            .fixedSize(horizontal: false, vertical: true)
                    }

                case .rule:
                    Divider()

                case .code(let s):
                    ScrollView(.horizontal, showsIndicators: false) {
                        Text(s)
                            .font(.system(.callout, design: .monospaced))
                            .textSelection(.enabled)
                            .padding(8)
                    }
                    .background(Color.black.opacity(0.20),
                                in: RoundedRectangle(cornerRadius: 6))
                }
            }
        }
    }

    private struct ListItem {
        let marker: String
        let body: String
        let indent: Int
    }

    private enum Block {
        case prose(String)
        case heading(Int, String)
        case list([ListItem])
        case quote(String)
        case rule
        case code(String)
    }

    private func headingSize(_ level: Int) -> CGFloat {
        switch level {
        case 1: return 22
        case 2: return 19
        case 3: return 17
        default: return 15
        }
    }

    // Process-wide block-parse cache. SwiftUI evaluates `body` per
    // view, per layout pass; for 150 historical messages in a resumed
    // chat, the block parser would otherwise re-run 150x per scroll /
    // re-render. Keyed by the raw text (immutable per ChatMessage),
    // FIFO-bounded so a long-running app session can't grow it
    // without limit.
    private static var blockCache: [String: [Block]] = [:]
    private static var blockCacheOrder: [String] = []
    private static let blockCacheLock = NSLock()
    private static let blockCacheLimit = 1000

    private static func cachedBlocks(_ text: String) -> [Block] {
        blockCacheLock.lock()
        defer { blockCacheLock.unlock() }
        if let cached = blockCache[text] { return cached }
        let result = parseBlocks(from: text)
        blockCache[text] = result
        blockCacheOrder.append(text)
        if blockCache.count > blockCacheLimit {
            let drop = blockCacheOrder.removeFirst()
            blockCache.removeValue(forKey: drop)
        }
        return result
    }

    // parseBlocks parses the message line-wise into typed blocks.
    // Fenced ``` toggles a verbatim code block (an unterminated fence
    // still renders as code so a streaming-in-progress block looks
    // right). Outside code: ATX headings, blockquotes, horizontal
    // rules, and bullet/ordered list runs are recognized; everything
    // else coalesces into prose paragraphs with newlines preserved.
    // Static so the cache wrapper can call it without a view
    // instance.
    private static func parseBlocks(from text: String) -> [Block] {
        let lines = text.components(separatedBy: "\n")
        var out: [Block] = []
        var prose: [String] = []
        var list: [ListItem] = []
        var code: [String] = []
        var inCode = false

        func flushProse() {
            let joined = prose.joined(separator: "\n")
            if !joined.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                out.append(.prose(joined))
            }
            prose = []
        }
        func flushList() {
            if !list.isEmpty { out.append(.list(list)); list = [] }
        }

        for line in lines {
            let trimmed = line.trimmingCharacters(in: .whitespaces)

            if trimmed.hasPrefix("```") {
                if inCode {
                    out.append(.code(code.joined(separator: "\n")))
                    code = []
                    inCode = false
                } else {
                    flushProse(); flushList()
                    inCode = true
                }
                continue
            }
            if inCode { code.append(line); continue }

            // Horizontal rule: a line of only ---, ***, or ___ (3+).
            if trimmed.count >= 3,
               trimmed.allSatisfy({ $0 == "-" }) ||
               trimmed.allSatisfy({ $0 == "*" }) ||
               trimmed.allSatisfy({ $0 == "_" }) {
                flushProse(); flushList()
                out.append(.rule)
                continue
            }
            // ATX heading: 1-6 leading # then a space.
            if let h = heading(trimmed) {
                flushProse(); flushList()
                out.append(.heading(h.0, h.1))
                continue
            }
            // Blockquote line.
            if trimmed.hasPrefix(">") {
                flushProse(); flushList()
                out.append(.quote(String(trimmed.dropFirst())
                    .trimmingCharacters(in: .whitespaces)))
                continue
            }
            // List item (bullet or ordered), indent from leading spaces.
            if let it = listItem(line) {
                flushProse()
                list.append(it)
                continue
            }
            // Blank line ends a list run; otherwise it's prose.
            if trimmed.isEmpty {
                flushList()
                if !prose.isEmpty { prose.append("") }
                continue
            }
            flushList()
            prose.append(line)
        }
        if inCode { out.append(.code(code.joined(separator: "\n"))) }
        flushProse(); flushList()
        return out
    }

    private static func heading(_ s: String) -> (Int, String)? {
        var n = 0
        for c in s {
            if c == "#" { n += 1 } else { break }
        }
        guard n >= 1, n <= 6 else { return nil }
        let rest = s.dropFirst(n)
        guard rest.first == " " else { return nil }
        return (n, rest.trimmingCharacters(in: .whitespaces))
    }

    private static func listItem(_ raw: String) -> ListItem? {
        let leading = raw.prefix { $0 == " " }.count
        let indent = min(leading / 2, 4)
        let s = raw.trimmingCharacters(in: .whitespaces)
        // Bullet: -, *, + then a space.
        if let f = s.first, "-*+".contains(f),
           s.dropFirst().first == " " {
            return ListItem(
                marker: "•",
                body: String(s.dropFirst(2)),
                indent: indent)
        }
        // Ordered: digits then '.' or ')' then a space.
        let digits = s.prefix { $0.isNumber }
        if !digits.isEmpty {
            let after = s.dropFirst(digits.count)
            if let sep = after.first, sep == "." || sep == ")",
               after.dropFirst().first == " " {
                return ListItem(
                    marker: "\(digits).",
                    body: String(after.dropFirst(2)),
                    indent: indent)
            }
        }
        return nil
    }

    private func inlineMarkdown(_ s: String) -> AttributedString {
        let opts = AttributedString.MarkdownParsingOptions(
            interpretedSyntax: .inlineOnlyPreservingWhitespace,
            failurePolicy: .returnPartiallyParsedIfPossible)
        if let a = try? AttributedString(markdown: s, options: opts) {
            return a
        }
        return AttributedString(s)
    }
}
