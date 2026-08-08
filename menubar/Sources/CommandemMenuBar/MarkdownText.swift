import SwiftUI

// MarkdownText renders an assistant/user chat message with enough
// markdown to read like Claude's own chat instead of flat punctuation:
// fenced ``` code blocks (syntax-highlighted, scrollable), ATX headings,
// bullet/numbered lists with hanging indent, blockquotes, horizontal
// rules, GFM tables (pipe-delimited, alignment-aware), and inline
// markdown (bold, italic, `code`, links) for prose. Deliberately
// dependency-free: SwiftUI's Text can't render block-level markdown
// structurally, so blocks are parsed here line-wise and styled with
// native views, and prose runs through inline AttributedString parsing
// with whitespace preserved. No markdown-engine dependency (stdlib-first
// doctrine intact).
struct MarkdownText: View {
    let text: String
    // Base directory for resolving relative/local image paths (the doc's
    // own folder in the Files viewer). nil in chat (only remote images).
    var baseURL: URL? = nil
    // Zoom factor for the heading ramp. Body text inherits the ambient font
    // (which the chat pane already scales with its zoom pref), but headings
    // are an absolute size ramp -- without this, a 150% chat zoom left h3s
    // SMALLER than body text. 1 everywhere outside chat.
    var scale: CGFloat = 1
    // Context-menu items attached DIRECTLY to each selectable Text. A
    // selectable Text is AppKit-hosted on macOS and CONSUMES right-clicks
    // (system selection menu when a selection exists, nothing otherwise), so
    // an ancestor .contextMenu never fires over the text itself -- the chat
    // bubble's menu existed but was reachable only on its padding. nil = no
    // menu (non-chat surfaces). Content is cheap Buttons; rows are Equatable-
    // gated, so the per-paragraph eager build stays negligible.
    var menu: (() -> AnyView)? = nil

    @ViewBuilder private func withMenu<V: View>(_ v: V) -> some View {
        if let menu {
            v.contextMenu { menu() }
        } else {
            v
        }
    }

    var body: some View {
        // Named so a render storm in the markdown/AttributedString layer is
        // identified next time -- the 2026-07-20 big-session freeze churned
        // here + in platform-view AX resolution but RenderWatch had no tick to
        // name it (the storm was invisible until a manual spindump).
        let _ = RenderWatch.tick("MarkdownText")
        return VStack(alignment: .leading, spacing: Space.sm) {
            ForEach(Array(Self.cachedBlocks(text).enumerated()), id: \.offset) { _, blk in
                switch blk {
                case .prose(let s):
                    withMenu(Text(inlineMarkdown(s))
                        .textSelection(.enabled))
                        .fixedSize(horizontal: false, vertical: true)

                case .heading(let level, let s):
                    withMenu(Text(inlineMarkdown(s))
                        .font(.system(size: headingSize(level),
                                      weight: .bold))
                        .textSelection(.enabled))
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(.top, level <= 2 ? 4 : 2)

                case .list(let items):
                    VStack(alignment: .leading, spacing: Space.xs) {
                        ForEach(Array(items.enumerated()), id: \.offset) { _, it in
                            // .top, NOT .firstTextBaseline. Baseline alignment
                            // over a `.fixedSize(horizontal: false)` wrapping
                            // Text is a SwiftUI layout cliff: resolving the
                            // baseline lays the text out at a proposed width,
                            // whose resulting height shifts the width, which
                            // re-proposes -- a StackLayout resize loop that
                            // pinned the main thread at ~100% CPU with the
                            // readers idle (a TRUE non-converging loop, sampled
                            // live). It renders in every markdown bullet list,
                            // so a chat full of lists reliably tripped it. .top
                            // needs no baseline metrics; the marker + body share
                            // a size so tops read the same. Do NOT restore
                            // .firstTextBaseline here.
                            HStack(alignment: .top, spacing: 6) {
                                Text(it.marker)
                                    .font(.callout.monospacedDigit())
                                    .foregroundStyle(.secondary)
                                withMenu(Text(inlineMarkdown(it.body))
                                    .textSelection(.enabled))
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                            .padding(.leading, CGFloat(it.indent) * 16)
                        }
                    }

                case .quote(let s):
                    HStack(alignment: .top, spacing: Space.sm) {
                        RoundedRectangle(cornerRadius: 1)
                            .fill(Color.secondary.opacity(0.5))
                            .frame(width: 3)
                        withMenu(Text(inlineMarkdown(s))
                            .foregroundStyle(.secondary)
                            .textSelection(.enabled))
                            .fixedSize(horizontal: false, vertical: true)
                    }

                case .rule:
                    Divider()

                case .code(let s, let lang):
                    CodeBlockView(code: s, language: lang)

                case .table(let tbl):
                    TableBlockView(table: tbl, inlineMarkdown: inlineMarkdown)

                case .image(let alt, let src):
                    MarkdownImageView(alt: alt, src: src, baseURL: baseURL)
                }
            }
        }
    }

    /// Renders a GFM table as a Grid (macOS 13+) with header styling,
    /// column alignment, and subtle row separators. A wide table FREEZES its
    /// first column (the label column) while the rest scroll horizontally, so
    /// you never lose context of what a row is when scanning far-right columns.
    struct TableBlockView: View {
        let table: ParsedTable
        let inlineMarkdown: (String) -> AttributedString

        // A comfortable minimum row height. This used to be LOAD-BEARING --
        // it was the only thing keeping two independent Grids in step -- and
        // that arrangement broke as soon as cells wrapped. With a single Grid
        // the alignment is structural, and this is just typography.
        private let rowMinHeight: CGFloat = 22

        // Column caps. WHY these exist, from a real report: a findings table
        // whose column 0 held 2-character ids ("C1") still rendered with an
        // enormous first column. The frozen-column layout gave grid(cols: [0])
        // no width cap, so SwiftUI sized it from proposals distorted by a
        // 400-character neighbour in the scrolling region. The file was fine;
        // the layout was not.
        private let labelColumnMaxWidth: CGFloat = 200
        private let proseColumnMaxWidth: CGFloat = 520

        var body: some View {
            // ONE Grid for the whole table.
            //
            // This used to render the frozen first column and the remaining
            // columns as two INDEPENDENT Grids side by side, aligned only
            // because every row hit a uniform rowMinHeight. Once cells wrap,
            // row heights VARY -- and two Grids compute their own heights
            // independently, so the rows desynced and cells drew on top of
            // one another (reported with a screenshot: column 3 overlapping
            // itself, illegible; Status rows not lining up with Milestone).
            //
            // A single Grid keeps every row one row by construction. The
            // frozen-label behaviour is not worth a class of alignment bugs
            // that only appears with variable-height content -- which is what
            // our tables are, since they hold prose.
            Grid(alignment: .topLeading, horizontalSpacing: 0, verticalSpacing: 0) {
                GridRow {
                    ForEach(Array(table.headers.indices), id: \.self) { col in
                        cell(table.headers[safe: col] ?? "", col: col, header: true)
                    }
                }
                Divider().gridCellUnsizedAxes(.horizontal)
                ForEach(Array(table.rows.enumerated()), id: \.offset) { rowIdx, row in
                    GridRow {
                        ForEach(Array(table.headers.indices), id: \.self) { col in
                            cell(row[safe: col] ?? "", col: col, header: false)
                        }
                    }
                    if rowIdx < table.rows.count - 1 {
                        Divider().opacity(0.35).gridCellUnsizedAxes(.horizontal)
                    }
                }
            }
            .padding(.vertical, 4)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Color.primary.opacity(0.04),
                        in: RoundedRectangle(cornerRadius: Radius.sm))
        }

        private func cell(_ text: String, col: Int, header: Bool) -> some View {
            Text(inlineMarkdown(text))
                .font(header ? .callout.bold() : .callout)
                .textSelection(.enabled)
                .padding(.horizontal, Space.sm)
                // ORDER IS LOAD-BEARING: constrain the WIDTH first, THEN let
                // the text take the height it needs at that width.
                //
                // With .fixedSize applied BEFORE the frame, the Text measures
                // itself at its unconstrained ideal width and reports a SHORT
                // height. The frame then clamps the width, the text wraps into
                // more lines than the row reserved, and it overflows into the
                // row below -- cells drawn on top of each other, illegible.
                // That is the reported table corruption, and moving to a
                // single Grid did not fix it because the wrong height was
                // computed per cell before the Grid ever saw it.
                .frame(maxWidth: col == 0 ? labelColumnMaxWidth : proseColumnMaxWidth,
                       alignment: swiftAlignment(table.alignments[safe: col] ?? .leading))
                .fixedSize(horizontal: false, vertical: true)
                .frame(minHeight: rowMinHeight,
                       alignment: swiftAlignment(table.alignments[safe: col] ?? .leading))
        }

        private func swiftAlignment(_ a: TableAlignment) -> Alignment {
            switch a {
            case .leading:  return .leading
            case .center:   return .center
            case .trailing: return .trailing
            }
        }
    }

    /// A code block with a language label, copy button, and syntax
    /// highlighting. Replaces the old inline ScrollView.
    struct CodeBlockView: View {
        let code: String
        let language: String?
        @State private var copied = false
        @State private var expanded = false

        private var lineCount: Int { code.split(separator: "\n", omittingEmptySubsequences: false).count }

        var body: some View {
            VStack(alignment: .leading, spacing: 0) {
                // Header bar: a tinted strip with the language as an UPPERCASED,
                // non-monospaced caption + expand/copy buttons -- visually
                // distinct from the code so it doesn't read as the first line.
                HStack(spacing: 10) {
                    Text((language ?? "code").uppercased())
                        .font(.caption2).fontWeight(.medium)
                        .foregroundStyle(.secondary)
                        .kerning(0.6)
                    Spacer()
                    Button { expanded = true } label: {
                        Image(systemName: "arrow.up.left.and.arrow.down.right").font(.caption2)
                            .foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain)
                    .help("Expand")
                    Button {
                        copyCode()
                    } label: {
                        Image(systemName: copied ? "checkmark" : "doc.on.doc")
                            .font(.caption2)
                            .foregroundStyle(copied ? StatusPalette.good : Color.secondary)
                    }
                    .buttonStyle(.plain)
                    .help("Copy code")
                }
                .padding(.horizontal, Space.sm)
                .padding(.vertical, Space.xs)
                .background(Color.white.opacity(0.05))
                Divider().opacity(0.4)
                Self.codeBody(code: code, language: language, showLineNumbers: lineCount > 1)
            }
            .background(Color.black.opacity(0.20),
                        in: RoundedRectangle(cornerRadius: Radius.sm))
            .overlay(
                RoundedRectangle(cornerRadius: Radius.sm)
                    .strokeBorder(.secondary.opacity(0.15))
            )
            .sheet(isPresented: $expanded) {
                VStack(spacing: 0) {
                    HStack {
                        Text((language ?? "code").uppercased())
                            .font(.caption).fontWeight(.medium).foregroundStyle(.secondary).kerning(0.6)
                        Spacer()
                        Button { copyCode() } label: {
                            Label(copied ? "Copied" : "Copy", systemImage: copied ? "checkmark" : "doc.on.doc")
                        }
                        Button("Done") { expanded = false }.keyboardShortcut(.cancelAction)
                    }
                    .padding(10)
                    Divider()
                    ScrollView([.horizontal, .vertical]) {
                        Self.codeBody(code: code, language: language, showLineNumbers: lineCount > 1)
                    }
                }
                .frame(minWidth: 640, idealWidth: 820, minHeight: 400, idealHeight: 640)
            }
        }

        private func copyCode() {
            NSPasteboard.general.clearContents()
            NSPasteboard.general.setString(code, forType: .string)
            copied = true
            DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { copied = false }
        }

        // codeBody renders the syntax-highlighted code with an optional pinned
        // line-number gutter (the gutter stays put while the code scrolls
        // horizontally). Shared by the inline block and the expanded sheet.
        @ViewBuilder
        static func codeBody(code: String, language: String?, showLineNumbers: Bool) -> some View {
            let mono = Font.system(.callout, design: .monospaced)
            HStack(alignment: .top, spacing: Space.sm) {
                if showLineNumbers {
                    let n = code.split(separator: "\n", omittingEmptySubsequences: false).count
                    Text((1...max(n, 1)).map(String.init).joined(separator: "\n"))
                        .font(mono).foregroundStyle(.tertiary)
                        .multilineTextAlignment(.trailing)
                        .padding(.leading, Space.sm).padding(.vertical, Space.sm)
                }
                ScrollView(.horizontal, showsIndicators: false) {
                    Text(SyntaxHighlight.highlight(code: code, language: language))
                        .font(mono)
                        .textSelection(.enabled)
                        .padding(.trailing, Space.sm).padding(.vertical, Space.sm)
                        .padding(.leading, showLineNumbers ? 0 : Space.sm)
                }
            }
        }
    }

    struct ListItem {
        let marker: String
        let body: String
        let indent: Int
    }

    /// Column alignment parsed from the GFM separator row (`---`,
    /// `:---`, `---:`, `:---:`).
    enum TableAlignment {
        case leading, center, trailing
    }

    /// A parsed GFM table: header row, column alignments, and data rows.
    struct ParsedTable {
        let headers: [String]
        let alignments: [TableAlignment]
        let rows: [[String]]
    }

    enum Block {
        case prose(String)
        case heading(Int, String)
        case list([ListItem])
        case quote(String)
        case rule
        case code(String, String?)  // (content, language hint)
        case table(ParsedTable)
        case image(alt: String, src: String)  // a standalone ![alt](src) line
    }

    private func headingSize(_ level: Int) -> CGFloat {
        let base: CGFloat
        switch level {
        case 1: base = 22
        case 2: base = 19
        case 3: base = 17
        default: base = 15
        }
        return base * scale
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

    static func cachedBlocks(_ text: String) -> [Block] {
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
    // rules, GFM tables, and bullet/ordered list runs are recognized;
    // everything else coalesces into prose paragraphs with newlines
    // preserved. Static so the cache wrapper can call it without a
    // view instance.
    // The cross-cutting LAYOUT budget (unbounded-render audit #13,
    // docs/unbounded-render-audit.md): every MarkdownText renders through a
    // plain non-lazy VStack, so its input size IS a one-pass layout cost --
    // the freeze class. One cap here bounds every consumer (roadmap doc,
    // changelog, sidecar answers, LLM reports, oversize markdown previews).
    // Sliced on a line boundary with an explicit trailer, never silently.
    static let displayCharCap = 48 * 1024

    static func parseBlocks(from text: String) -> [Block] {
        var text = text
        if text.count > displayCharCap {
            var head = String(text.prefix(displayCharCap))
            if let nl = head.lastIndex(of: "\n") { head = String(head[..<nl]) }
            text = head + "\n\n*… content truncated for display (\(text.count) chars total) — open the source for the rest.*"
        }
        return parseBlocksUncapped(from: text)
    }

    static func parseBlocksUncapped(from text: String) -> [Block] {
        let lines = text.components(separatedBy: "\n")
        var out: [Block] = []
        var prose: [String] = []
        var list: [ListItem] = []
        var code: [String] = []
        var codeLang: String? = nil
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

        var i = 0
        while i < lines.count {
            let line = lines[i]
            let trimmed = line.trimmingCharacters(in: .whitespaces)

            if trimmed.hasPrefix("```") {
                if inCode {
                    out.append(.code(code.joined(separator: "\n"), codeLang))
                    code = []
                    codeLang = nil
                    inCode = false
                } else {
                    flushProse(); flushList()
                    let tag = trimmed.dropFirst(3)
                        .trimmingCharacters(in: .whitespaces)
                        .lowercased()
                    codeLang = tag.isEmpty ? nil : tag
                    inCode = true
                }
                i += 1
                continue
            }
            if inCode { code.append(line); i += 1; continue }

            // GFM table: pipe-delimited header + separator row.
            // Look ahead before any other block recognizer can claim
            // the line (a header row also looks like prose with pipes).
            if trimmed.hasPrefix("|"),
               let (tbl, consumed) = tryParseTable(lines: lines, at: i) {
                flushProse(); flushList()
                out.append(.table(tbl))
                i += consumed
                continue
            }

            // Horizontal rule: a line of only ---, ***, or ___ (3+).
            if trimmed.count >= 3,
               trimmed.allSatisfy({ $0 == "-" }) ||
               trimmed.allSatisfy({ $0 == "*" }) ||
               trimmed.allSatisfy({ $0 == "_" }) {
                flushProse(); flushList()
                out.append(.rule)
                i += 1
                continue
            }
            // Standalone image line: ![alt](src) on its own line renders
            // as an image block (inline-in-prose images stay as link text).
            if let img = blockImage(trimmed) {
                flushProse(); flushList()
                out.append(.image(alt: img.alt, src: img.src))
                i += 1
                continue
            }
            // ATX heading: 1-6 leading # then a space.
            if let h = heading(trimmed) {
                flushProse(); flushList()
                out.append(.heading(h.0, h.1))
                i += 1
                continue
            }
            // Blockquote line.
            if trimmed.hasPrefix(">") {
                flushProse(); flushList()
                out.append(.quote(String(trimmed.dropFirst())
                    .trimmingCharacters(in: .whitespaces)))
                i += 1
                continue
            }
            // List item (bullet or ordered), indent from leading spaces.
            if let it = listItem(line) {
                flushProse()
                list.append(it)
                i += 1
                continue
            }
            // Blank line ends a list run; otherwise it's prose.
            if trimmed.isEmpty {
                flushList()
                if !prose.isEmpty { prose.append("") }
                i += 1
                continue
            }
            flushList()
            prose.append(line)
            i += 1
        }
        if inCode { out.append(.code(code.joined(separator: "\n"), codeLang)) }
        flushProse(); flushList()
        return out
    }

    // blockImage matches a line that is exactly an image: ![alt](src),
    // optionally with a title after the URL. Returns (alt, src) or nil.
    static func blockImage(_ s: String) -> (alt: String, src: String)? {
        guard s.hasPrefix("!["), let close = s.range(of: "](") else { return nil }
        guard s.hasSuffix(")") else { return nil }
        let alt = String(s[s.index(s.startIndex, offsetBy: 2)..<close.lowerBound])
        var src = String(s[close.upperBound..<s.index(before: s.endIndex)])
        // Drop an optional "title" after the URL: ![a](url "t").
        if let sp = src.firstIndex(of: " ") {
            src = String(src[..<sp])
        }
        src = src.trimmingCharacters(in: .whitespaces)
        return src.isEmpty ? nil : (alt, src)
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

    private static var inlineCache: [String: AttributedString] = [:]
    private static var inlineCacheOrder: [String] = []
    private static let inlineCacheLock = NSLock()
    private static let inlineCacheLimit = 2000

    private func inlineMarkdown(_ s: String) -> AttributedString {
        Self.inlineCacheLock.lock()
        if let cached = Self.inlineCache[s] {
            Self.inlineCacheLock.unlock()
            return cached
        }
        Self.inlineCacheLock.unlock()

        let opts = AttributedString.MarkdownParsingOptions(
            interpretedSyntax: .inlineOnlyPreservingWhitespace,
            failurePolicy: .returnPartiallyParsedIfPossible)
        let result = (try? AttributedString(markdown: s, options: opts))
            ?? AttributedString(s)

        Self.inlineCacheLock.lock()
        Self.inlineCache[s] = result
        Self.inlineCacheOrder.append(s)
        if Self.inlineCache.count > Self.inlineCacheLimit {
            let drop = Self.inlineCacheOrder.removeFirst()
            Self.inlineCache.removeValue(forKey: drop)
        }
        Self.inlineCacheLock.unlock()
        return result
    }

    // MARK: - GFM table helpers

    /// Split a pipe-delimited row into trimmed cells, stripping the
    /// leading/trailing `|`. Returns nil if the line doesn't look like
    /// a table row (no pipes, or empty after stripping).
    static func parseTableRow(_ line: String) -> [String]? {
        let trimmed = line.trimmingCharacters(in: .whitespaces)
        guard trimmed.hasPrefix("|") else { return nil }
        // Strip leading and trailing pipe, then split on `|`.
        var inner = trimmed
        if inner.hasPrefix("|") { inner = String(inner.dropFirst()) }
        if inner.hasSuffix("|") { inner = String(inner.dropLast()) }
        let cells = inner.components(separatedBy: "|")
            .map { $0.trimmingCharacters(in: .whitespaces) }
        guard !cells.isEmpty else { return nil }
        return cells
    }

    /// Check if a row is a GFM separator (e.g. `| --- | :---: | ---: |`).
    /// Returns column alignments if valid, nil otherwise.
    static func parseTableSeparator(_ line: String) -> [TableAlignment]? {
        guard let cells = parseTableRow(line) else { return nil }
        var aligns = [TableAlignment]()
        for cell in cells {
            let s = cell.trimmingCharacters(in: .whitespaces)
            // Must be at least 3 dashes (with optional colons).
            let stripped = s.replacingOccurrences(of: ":", with: "")
                            .replacingOccurrences(of: "-", with: "")
            guard stripped.isEmpty else { return nil }
            let dashes = s.filter { $0 == "-" }.count
            guard dashes >= 1 else { return nil }
            let left = s.hasPrefix(":")
            let right = s.hasSuffix(":")
            switch (left, right) {
            case (true, true):   aligns.append(.center)
            case (false, true):  aligns.append(.trailing)
            default:             aligns.append(.leading)
            }
        }
        return aligns.isEmpty ? nil : aligns
    }

    /// Try to parse a GFM table starting at `index` in `lines`.
    /// Returns (ParsedTable, linesConsumed) or nil if the lines at
    /// this position don't form a valid table.
    static func tryParseTable(lines: [String], at index: Int) -> (ParsedTable, Int)? {
        guard index + 1 < lines.count else { return nil }
        // Row 0: header.
        guard let headers = parseTableRow(lines[index]) else { return nil }
        guard headers.count >= 1 else { return nil }
        // Row 1: separator with alignment markers.
        guard let aligns = parseTableSeparator(lines[index + 1]) else { return nil }
        guard aligns.count == headers.count else { return nil }
        // Data rows: keep consuming pipe-delimited lines.
        var rows = [[String]]()
        var consumed = 2
        var i = index + 2
        while i < lines.count {
            guard let cells = parseTableRow(lines[i]) else { break }
            // Pad or truncate to header column count.
            var padded = cells
            while padded.count < headers.count { padded.append("") }
            if padded.count > headers.count { padded = Array(padded.prefix(headers.count)) }
            rows.append(padded)
            consumed += 1
            i += 1
        }
        let tbl = ParsedTable(headers: headers, alignments: aligns, rows: rows)
        return (tbl, consumed)
    }
}

// Safe subscript for bounds-checked array access in table rendering.
private extension Array {
    subscript(safe index: Int) -> Element? {
        indices.contains(index) ? self[index] : nil
    }
}

// MarkdownImageView renders a markdown image: remote http(s) URLs via
// AsyncImage, local/relative paths resolved against the doc's baseURL.
// Falls back to the alt text (or src) if it can't load.
struct MarkdownImageView: View {
    let alt: String
    let src: String
    let baseURL: URL?

    var body: some View {
        Group {
            if let url = remoteURL {
                AsyncImage(url: url) { phase in
                    switch phase {
                    case .success(let img): img.resizable().scaledToFit()
                    case .empty: ProgressView().controlSize(.small)
                    default: fallback
                    }
                }
            } else if let nsImage = localImage {
                Image(nsImage: nsImage).resizable().scaledToFit()
            } else {
                fallback
            }
        }
        .frame(maxWidth: 480, maxHeight: 360, alignment: .leading)
        .accessibilityLabel(alt.isEmpty ? "image" : alt)
    }

    private var remoteURL: URL? {
        guard src.hasPrefix("http://") || src.hasPrefix("https://") else { return nil }
        return URL(string: src)
    }

    private var localImage: NSImage? {
        let path: String
        if src.hasPrefix("/") {
            path = src
        } else if let base = baseURL {
            path = base.appendingPathComponent(src).path
        } else {
            return nil
        }
        return NSImage(contentsOfFile: path)
    }

    private var fallback: some View {
        HStack(spacing: 6) {
            Image(systemName: "photo").foregroundStyle(.secondary)
            Text(alt.isEmpty ? src : alt).font(.caption).foregroundStyle(.secondary)
        }
        .padding(6)
        .background(Color.secondary.opacity(0.08))
        .clipShape(RoundedRectangle(cornerRadius: Radius.sm))
    }
}
