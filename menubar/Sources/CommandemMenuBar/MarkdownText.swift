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
    @Environment(\.renderContext) private var renderContext
    /// U2: chat-pane supplied line spacing; the neutral default (0) leaves every
    /// other surface (Files viewer, roadmap docs) exactly as before.
    @Environment(\.transcriptLook) private var look
    let text: String
    // Base directory a relative image path is resolved against (the doc's own
    // folder in the Files viewer). nil in chat: relative to the media root.
    var baseURL: URL? = nil
    // Zoom factor for the heading ramp. Body text inherits the ambient font
    // (which the chat pane already scales with its zoom pref), but headings
    // are an absolute size ramp -- without this, a 150% chat zoom left h3s
    // SMALLER than body text. 1 everywhere outside chat.
    var scale: CGFloat = 1
    /// A heading is followed by its content with one line break, not a blank
    /// line (compact cards). Off everywhere else.
    var tightHeadings = false
    // Context-menu items attached DIRECTLY to each selectable Text. A
    // selectable Text is AppKit-hosted on macOS and CONSUMES right-clicks
    // (system selection menu when a selection exists, nothing otherwise), so
    // an ancestor .contextMenu never fires over the text itself -- the chat
    // bubble's menu existed but was reachable only on its padding. nil = no
    // menu (non-chat surfaces). Content is cheap Buttons; rows are Equatable-
    // gated, so the per-paragraph eager build stays negligible.
    var menu: (() -> AnyView)? = nil
    /// Choice actions for ```options / ```options-multi fences. nil (every
    /// non-chat surface) keeps the plain code card; the chat row passes the
    /// SAME pane closures the document renderer's links reach, so a short
    /// chat's choices behave exactly like the settled document's.
    var options: ChatOptionActions? = nil
    /// Run in Terminal for an `owner-run` fence (prefills a prompt, never executes). nil on every non-chat surface.
    var runInTerminal: ((String) -> Void)? = nil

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
        let _ = RenderWatch.tick("MarkdownText", context: renderContext)
        // SEGMENTS, not blocks (phase 146, the DiffText.colorize doctrine
        // applied to chat rows). Every run of consecutive TEXTUAL blocks --
        // prose, headings, lists, quotes -- renders as ONE Text over a merged
        // AttributedString: styling travels as attribute runs (heading fonts,
        // secondary-colored markers/quotes), so a bullet list is text lines
        // inside one CoreText layout instead of a VStack + one HStack + one
        // padding container PER ITEM. The freeze class this serves is pure
        // layout depth (views=none samples, nested StackLayout re-proposal),
        // so the fix is fewer layout nodes per row, not cheaper bodies. Only
        // the blocks that genuinely need structure (code, tables, images,
        // rules) remain their own views. Cosmetic deltas, accepted + eyeballed
        // in the snapshots: wrapped list lines lose the hanging indent, the
        // quote bar is a glyph prefix, heading top-padding becomes a blank
        // line. NB the old per-list .firstTextBaseline layout cliff (a
        // StackLayout resize loop) is structurally gone with the per-item
        // HStacks themselves.
        return VStack(alignment: .leading, spacing: Space.sm) {
            let segments = Self.cachedSegments(text, scale: scale, tightHeadings: tightHeadings)
            let overCap = TranscriptMedia.imageOverCap(in: segments)
            ForEach(Array(segments.enumerated()), id: \.offset) { index, seg in
                switch seg {
                case .text(let a):
                    withMenu(Text(a)
                        .lineSpacing(look.lineSpacingPoints)
                        .textSelection(.enabled))
                        .fixedSize(horizontal: false, vertical: true)

                case .rule:
                    Divider()

                case .code(let s, let lang):
                    if let options, let multi = Self.optionsFenceKind(lang) {
                        ChatOptionChoices(body: s, multi: multi, actions: options)
                    } else {
                        CodeBlockView(code: s, language: lang, runInTerminal: runInTerminal)
                    }

                case .table(let tbl):
                    TableBlockView(table: tbl, inlineMarkdown: Self.inlineMarkdown)

                case .image(let alt, let src):
                    MarkdownImageView(alt: alt, src: src, baseURL: baseURL, overCap: overCap.contains(index))
                }
            }
        }
    }

    /// nil = not an options fence; false = `options`; true = `options-multi`.
    /// Same case-insensitive match the document renderer uses.
    static func optionsFenceKind(_ lang: String?) -> Bool? {
        switch lang?.lowercased() {
        case "options": return false
        case "options-multi": return true
        default: return nil
        }
    }

    /// A display segment: one merged Text run, or a block that genuinely
    /// needs its own view. The merge is pure + cached (cachedSegments), so
    /// the per-eval cost is a dictionary hit, same as cachedBlocks.
    enum Segment {
        case text(AttributedString)
        case rule
        case code(String, String?)
        case table(ParsedTable)
        case image(alt: String, src: String)
    }

    /// mergeSegments folds consecutive textual blocks into single
    /// AttributedString runs. Pure; unit-pinned by MarkdownSegmentTests.
    static func mergeSegments(_ blocks: [Block], scale: CGFloat, tightHeadings: Bool = false) -> [Segment] {
        var out: [Segment] = []
        var run = AttributedString()
        var runEmpty = true
        var afterHeading = false

        func append(_ piece: AttributedString, heading: Bool = false) {
            if !runEmpty { run += AttributedString(tightHeadings && afterHeading && !heading ? "\n" : "\n\n") }
            afterHeading = false
            run += piece
            runEmpty = false
        }
        func flushRun() {
            if !runEmpty {
                out.append(.text(run))
                run = AttributedString()
                runEmpty = true
            }
        }

        for blk in blocks {
            switch blk {
            case .prose(let s):
                append(inlineMarkdown(s))
            case .heading(let level, let s):
                var a = inlineMarkdown(s)
                a.font = .system(size: headingSize(level, scale: scale), weight: .bold)
                append(a, heading: true)
                afterHeading = true
            case .list(let items):
                var a = AttributedString()
                for (i, it) in items.enumerated() {
                    if i > 0 { a += AttributedString("\n") }
                    var marker = AttributedString(
                        String(repeating: "    ", count: it.indent) + it.marker + " ")
                    marker.foregroundColor = .secondary
                    a += marker
                    a += inlineMarkdown(it.body)
                }
                append(a)
            case .quote(let s):
                var bar = AttributedString("\u{258D} ")
                bar.foregroundColor = .secondary
                var a = inlineMarkdown(s)
                a.foregroundColor = .secondary
                append(bar + a)
            case .rule:
                flushRun()
                out.append(.rule)
            case .code(let s, let lang):
                flushRun()
                out.append(.code(s, lang))
            case .table(let tbl):
                flushRun()
                out.append(.table(tbl))
            case .image(let alt, let src):
                flushRun()
                out.append(.image(alt: alt, src: src))
            }
        }
        flushRun()
        return out
    }

    // Segment cache: same shape as blockCache (fingerprint-keyed, FIFO
    // bounded), keyed additionally by scale since heading runs bake it in.
    private static var segmentCache: [String: [Segment]] = [:]
    private static var segmentCacheOrder: [String] = []
    private static let segmentCacheLock = NSLock()
    private static let segmentCacheLimit = 1000

    static func cachedSegments(_ text: String, scale: CGFloat, tightHeadings: Bool = false) -> [Segment] {
        let key = "\(scale):\(tightHeadings ? "t" : ""):\(fingerprint(text))"
        segmentCacheLock.lock()
        if let cached = segmentCache[key] {
            segmentCacheLock.unlock()
            return cached
        }
        segmentCacheLock.unlock()
        let result = mergeSegments(cachedBlocks(text), scale: scale, tightHeadings: tightHeadings)
        segmentCacheLock.lock()
        segmentCache[key] = result
        segmentCacheOrder.append(key)
        if segmentCache.count > segmentCacheLimit {
            let drop = segmentCacheOrder.removeFirst()
            segmentCache.removeValue(forKey: drop)
        }
        segmentCacheLock.unlock()
        return result
    }

    /// Renders a GFM table as a HAND-ROLLED grid: real column widths computed
    /// once at TABLE level from the actual available width, then each row is a
    /// plain HStack(alignment: .top) of FIXED-width wrapping Texts.
    ///
    /// THREE STRIKES against letting SwiftUI negotiate table widths, each a
    /// field screenshot of overlapping cells:
    ///  1. Two independent Grids (frozen label + scrolling rest) desynced row
    ///     heights the moment cells wrapped.
    ///  2. One Grid still corrupted when .fixedSize preceded the width frame
    ///     (ideal-width height probe; the modifier-order fix).
    ///  3. One Grid + correct modifier order STILL overlapped the LAST column
    ///     in a ~600pt pane: per-cell caps (200+520+520) exceed the real
    ///     width, and when the Grid compresses the last column below its cap,
    ///     the earlier fixed-width height probes are stale -- cells report
    ///     heights for a width the Grid did not grant (2026-08-09 screenshot:
    ///     column 3 drawn over itself).
    ///
    /// Grid + wrapping prose + width squeeze is genuinely fragile: the
    /// height of a wrapping cell is only correct if it was measured at the
    /// width the layout finally assigns, and Grid gives no hook to know that
    /// width. So we stop negotiating: a custom Layout (TableGridLayout)
    /// receives the REAL proposal width on every pass, derives every
    /// column's concrete width (proportional, label-column bias, caps as
    /// maxima), measures each cell AT that width, and places it at that
    /// width -- measure-width == place-width by construction, which is the
    /// invariant all three strikes violated. Cross-row alignment is
    /// structural (same widths every row).
    ///
    /// Why a Layout and not a GeometryReader: the first rewrite read the
    /// container via a background GeometryReader, and the off-screen
    /// verification caught it being CIRCULAR -- once the pre-measure frame
    /// renders rigid-wider than the container, the reader measures the
    /// CONTENT's width, not the container's, and the table never reflows
    /// (and a later pane SHRINK has the same blind spot). A Layout's
    /// sizeThatFits/placeSubviews get the true proposal every pass, both
    /// directions, no state.
    struct TableBlockView: View {
        let table: ParsedTable
        let inlineMarkdown: (String) -> AttributedString

        @State private var showAllRows = false

        private let rowMinHeight: CGFloat = 22

        // Column caps (maxima, not grants). From a real report: a findings
        // table whose column 0 held 2-character ids still rendered with an
        // enormous first column when the label column had no cap.
        static let labelColumnMaxWidth: CGFloat = 200
        static let proseColumnMaxWidth: CGFloat = 520

        /// Cell budget for the PRETTY grid (phase 146, field wedge 16:46Z).
        /// Every cell is a Text measured by the layout, and a width change
        /// re-measures all of them -- the per-shape probe put a window of
        /// 35-cell tables at 4-5x the cost of every other block type
        /// (~24us/cell/pass of CoreText, containers aside). Small tables
        /// keep the negotiated grid; past this budget the table renders as
        /// ONE monospaced Text (the DiffText.colorize move): a space-padded
        /// grid whose whole layout is a single CoreText pass.
        static let prettyCellCap = 30
        /// Rows the mono fallback paints before folding behind "show more".
        static let displayRowCap = 30
        /// Max characters a mono-grid column may claim (long cells truncate
        /// with an ellipsis; the full text stays selectable via show-more's
        /// source, and data is untouched -- display-only, as every cap).
        static let monoCellCap = 40

        /// The mono-grid builder, pure + unit-pinned (MarkdownTextTests):
        /// plain-text cells (inline markdown stripped via the parser),
        /// space-padded columns, a dash rule under the header, rows capped.
        static func monoGrid(_ table: ParsedTable, rowCap: Int = displayRowCap,
                             cellCap: Int = monoCellCap) -> (text: String, hiddenRows: Int) {
            let plain = { (s: String) -> String in
                let a = MarkdownText.inlineMarkdown(s)
                let t = String(a.characters)
                return t.count > cellCap ? String(t.prefix(cellCap - 1)) + "…" : t
            }
            let headers = table.headers.map(plain)
            let shownRows = table.rows.prefix(rowCap).map { $0.map(plain) }
            var width = headers.map(\.count)
            for r in shownRows {
                for (i, c) in r.enumerated() where i < width.count {
                    width[i] = max(width[i], c.count)
                }
            }
            func pad(_ cells: [String]) -> String {
                cells.enumerated().map { i, c in
                    c.padding(toLength: width[safe: i] ?? c.count, withPad: " ", startingAt: 0)
                }.joined(separator: "  ")
            }
            var lines = [pad(headers)]
            lines.append(width.map { String(repeating: "-", count: $0) }.joined(separator: "  "))
            lines.append(contentsOf: shownRows.map(pad))
            return (lines.joined(separator: "\n"),
                    max(0, table.rows.count - shownRows.count))
        }

        /// The width algorithm, pure and unit-pinned (TableLayoutTests):
        /// label column gets a compact bias (22% of available, 60...labelCap),
        /// the rest split the remainder evenly up to proseCap. Sums to at
        /// most `available` whenever available >= the floors, so the last
        /// column can never be squeezed below the width its height was
        /// measured at -- the exact failure mode of strike 3.
        static func columnWidths(available: CGFloat, columns: Int) -> [CGFloat] {
            guard columns > 0 else { return [] }
            guard available > 0 else {
                // Pre-measure frame: render at the caps; geometry replaces
                // this within a frame and the table reflows once.
                return (0..<columns).map { $0 == 0 ? labelColumnMaxWidth : proseColumnMaxWidth }
            }
            if columns == 1 { return [min(available, proseColumnMaxWidth)] }
            let label = min(labelColumnMaxWidth, max(60, available * 0.22))
            let rest = max(0, available - label)
            let per = min(proseColumnMaxWidth, max(40, rest / CGFloat(columns - 1)))
            return [label] + Array(repeating: per, count: columns - 1)
        }

        private var cellCount: Int {
            table.headers.count * (table.rows.count + 1)
        }

        var body: some View {
            if table.headers.isEmpty {
                EmptyView()
            } else if cellCount <= Self.prettyCellCap {
                TableGridLayout(columns: table.headers.count, rowMinHeight: rowMinHeight) {
                    cellsRow(table.headers, header: true)
                    dividerRule(opacity: 1)
                    ForEach(Array(table.rows.enumerated()), id: \.offset) { rowIdx, row in
                        cellsRow(row, header: false)
                        if rowIdx < table.rows.count - 1 {
                            dividerRule(opacity: 0.35)
                        }
                    }
                }
                .padding(.vertical, 4)
                .frame(maxWidth: .infinity, alignment: .leading)
                .themedSurface(.inset, fallback: Color.primary.opacity(0.04),
                               in: RoundedRectangle(cornerRadius: Radius.sm))
            } else {
                // The big-table path: ONE monospaced Text (see monoGrid's
                // doc). A wide grid scrolls horizontally rather than
                // wrapping -- one scroller with one Text child, the same
                // bounded shape CodeBlockView uses.
                let grid = Self.monoGrid(table, rowCap: showAllRows ? Int.max : Self.displayRowCap)
                VStack(alignment: .leading, spacing: 2) {
                    ScrollView(.horizontal, showsIndicators: false) {
                        Text(grid.text)
                            .font(.system(.caption, design: .monospaced))
                            .textSelection(.enabled)
                            .padding(Space.sm)
                    }
                    if grid.hiddenRows > 0 {
                        Button("Show \(grid.hiddenRows) more rows") { showAllRows = true }
                            .buttonStyle(.borderless)
                            .font(.caption2)
                            .padding(.horizontal, Space.sm)
                            .padding(.bottom, 4)
                    } else if showAllRows, table.rows.count > Self.displayRowCap {
                        Button("Show fewer rows") { showAllRows = false }
                            .buttonStyle(.borderless)
                            .font(.caption2)
                            .padding(.horizontal, Space.sm)
                            .padding(.bottom, 4)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .themedSurface(.inset, fallback: Color.primary.opacity(0.04),
                               in: RoundedRectangle(cornerRadius: Radius.sm))
            }
        }

        // Always emits EXACTLY columns cells (ragged rows padded with ""), so
        // TableGridLayout's row grouping never desyncs.
        @ViewBuilder private func cellsRow(_ cells: [String], header: Bool) -> some View {
            ForEach(Array(table.headers.indices), id: \.self) { col in
                Text(inlineMarkdown(cells[safe: col] ?? ""))
                    .font(header ? .callout.bold() : .callout)
                    .textSelection(.enabled)
                    .padding(.horizontal, Space.sm)
                    // The flex frame fills the CONCRETE column width the
                    // layout proposes and aligns the text inside it; since
                    // measure and placement use the same width, the wrap
                    // height is exact both times.
                    .frame(maxWidth: .infinity,
                           alignment: swiftAlignment(table.alignments[safe: col] ?? .leading))
                    .layoutValue(key: TableColumnMarker.self, value: col)
            }
        }

        private func dividerRule(opacity: Double) -> some View {
            Rectangle()
                .fill(Color(nsColor: .separatorColor))
                .opacity(opacity)
                .layoutValue(key: TableColumnMarker.self, value: TableGridLayout.dividerMarker)
        }

        private func swiftAlignment(_ a: TableAlignment) -> Alignment {
            switch a {
            case .leading:  return .leading
            case .center:   return .center
            case .trailing: return .trailing
            }
        }
    }

    /// Marks each TableGridLayout child: its column index, or dividerMarker
    /// for a full-width row rule. Layout grouping keys off this, never off
    /// positional guesswork.
    struct TableColumnMarker: LayoutValueKey {
        static let defaultValue: Int = TableGridLayout.dividerMarker
    }

    /// The hand-rolled table layout. Fixed column widths derived from the
    /// live proposal (TableBlockView.columnWidths); each row's height is the
    /// max of its cells measured AT their column width; dividers span the
    /// table. No negotiation, no per-cell ideal-width probing, nothing for a
    /// width squeeze to desync.
    struct TableGridLayout: Layout {
        static let dividerMarker = -1
        let columns: Int
        let rowMinHeight: CGFloat

        /// Per-proposal-width measurement memo (phase 146). Every layout pass
        /// used to measure EVERY cell twice -- once in sizeThatFits, once
        /// again in placeSubviews' flushRow -- and the ancestor chain's
        /// re-proposal fan-out multiplies passes, so a 3-column table burned
        /// 2 x cells x passes Text measurements per frame. Heights are
        /// deterministic for a given (subviews, width), so they are computed
        /// once per width and reused; SwiftUI recreates the cache whenever
        /// the subviews change (updateCache -> makeCache), which is what
        /// keeps a content edit from serving stale heights. Bounded to a
        /// handful of widths (the fan-out probes only a few candidates).
        struct MeasureCache {
            var rowHeights: [CGFloat: [CGFloat]] = [:]
            var order: [CGFloat] = []
        }

        func makeCache(subviews: Subviews) -> MeasureCache { MeasureCache() }
        func updateCache(_ cache: inout MeasureCache, subviews: Subviews) {
            cache = MeasureCache()
        }

        private func widths(for proposal: ProposedViewSize) -> [CGFloat] {
            TableBlockView.columnWidths(available: proposal.width ?? 0,
                                        columns: columns)
        }

        /// The per-row heights (dividers excluded) for this width, measured
        /// once and memoized. Pure per (subviews, widths).
        private func heights(_ subviews: Subviews, widths w: [CGFloat],
                             cache: inout MeasureCache) -> [CGFloat] {
            let key = w.reduce(0, +)
            if let hit = cache.rowHeights[key] { return hit }
            var out: [CGFloat] = []
            var rowH: CGFloat = 0
            var col = 0
            for s in subviews {
                if s[TableColumnMarker.self] == Self.dividerMarker {
                    if col > 0 { out.append(rowH); rowH = 0; col = 0 }
                    continue
                }
                let cw = w[safe: col] ?? 100
                let h = s.sizeThatFits(ProposedViewSize(width: cw, height: nil)).height
                rowH = max(rowH, max(h, rowMinHeight))
                col += 1
                if col == columns { out.append(rowH); rowH = 0; col = 0 }
            }
            if col > 0 { out.append(rowH) }
            cache.rowHeights[key] = out
            cache.order.append(key)
            if cache.order.count > 8 {
                cache.rowHeights.removeValue(forKey: cache.order.removeFirst())
            }
            return out
        }

        func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews,
                          cache: inout MeasureCache) -> CGSize {
            let w = widths(for: proposal)
            let totalW = w.reduce(0, +)
            let rows = heights(subviews, widths: w, cache: &cache)
            let dividers = subviews.reduce(0) {
                $0 + ($1[TableColumnMarker.self] == Self.dividerMarker ? 1 : 0)
            }
            return CGSize(width: totalW,
                          height: rows.reduce(0, +) + CGFloat(dividers))
        }

        func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize,
                           subviews: Subviews, cache: inout MeasureCache) {
            let w = widths(for: proposal)
            let totalW = w.reduce(0, +)
            let rows = heights(subviews, widths: w, cache: &cache)
            var y = bounds.minY
            var rowIdx = 0
            var row: [LayoutSubviews.Element] = []

            func flushRow() {
                guard !row.isEmpty else { return }
                // The memoized height for this row; measure-width ==
                // place-width still holds (same widths derived the memo).
                let rowH = rows[safe: rowIdx] ?? rowMinHeight
                rowIdx += 1
                var x = bounds.minX
                for (i, s) in row.enumerated() {
                    let cw = w[safe: i] ?? 100
                    s.place(at: CGPoint(x: x, y: y), anchor: .topLeading,
                            proposal: ProposedViewSize(width: cw, height: rowH))
                    x += cw
                }
                y += rowH
                row = []
            }

            for s in subviews {
                if s[TableColumnMarker.self] == Self.dividerMarker {
                    flushRow()
                    s.place(at: CGPoint(x: bounds.minX, y: y), anchor: .topLeading,
                            proposal: ProposedViewSize(width: totalW, height: 1))
                    y += 1
                } else {
                    row.append(s)
                    if row.count == columns { flushRow() }
                }
            }
            flushRow()
        }
    }

    /// A code block with a language label, copy button, and syntax
    /// highlighting. Replaces the old inline ScrollView.
    struct CodeBlockView: View {
        @Environment(\.transcriptLook) private var look
        let code: String
        let language: String?
        @State private var copied = false
        @State private var copyFailed = false
        @State private var expanded = false
        @State private var codeMenuLifetime = CodeContextMenu.Lifetime()
        #if DEBUG
        private var codeMenuTestContext: CodeContextMenu.TestContext?
        #endif

        /// Set only by chat rows; consulted only when the fence is tagged `owner-run`.
        let runInTerminal: ((String) -> Void)?

        init(code: String, language: String?, runInTerminal: ((String) -> Void)? = nil) {
            self.code = code
            self.language = language
            self.runInTerminal = runInTerminal
        }

        #if DEBUG
        static func testing(code: String, language: String?,
                            context: CodeContextMenu.TestContext) -> Self {
            var view = Self(code: code, language: language)
            view.codeMenuTestContext = context
            return view
        }
        #endif

        private func codeMenuMount(_ registration: CodeContextMenu.Registration) -> CodeContextMenu.Mount {
            var mount = CodeContextMenu.Mount(lifetime: codeMenuLifetime, registration: registration)
            #if DEBUG
            mount.probe = codeMenuTestContext?.probe
            mount.builderProbe = codeMenuTestContext?.builderProbe
            mount.observation = .init(copied: copied, copyFailed: copyFailed, expanded: expanded)
            #endif
            return mount
        }

        private func codeMenu(_ origin: String, registration: CodeContextMenu.Registration) -> AnyView {
            let entries = codeMenuLifetime.entries(for: registration)
            #if DEBUG
            codeMenuTestContext?.builderProbe?.recordBuilder(origin: origin, entries: entries,
                                                             lifetime: codeMenuLifetime,
                                                             intendedRegistration: registration)
            #endif
            return AnyView(ContextMenuItems(entries: entries))
        }

        private func expandCode() { expanded = true }

        private var lineCount: Int { code.split(separator: "\n", omittingEmptySubsequences: false).count }

        /// Fixed header-strip height: a fixed answer never needs the child
        /// measured, and it lets the header live in an OVERLAY (below).
        static let headerHeight: CGFloat = 24

        // Header bar: a tinted strip with the language as an UPPERCASED,
        // non-monospaced caption + expand/copy buttons -- visually distinct
        // from the code so it doesn't read as the first line. An OVERLAY,
        // not a VStack sibling (phase 146, the footer-overlay move): as a
        // sibling its HStack + spacer + two buttons re-measured on every
        // candidate width of the ancestor fan-out; overlaid over a reserved
        // strip it is measured once against the block's chosen size.
        private func headerBar(_ registration: CodeContextMenu.Registration) -> some View {
            VStack(spacing: 0) {
                HStack(spacing: 10) {
                    Text((language ?? "code").uppercased())
                        .font(.caption2).fontWeight(.medium)
                        .foregroundStyle(.secondary)
                        .kerning(0.6)
                        .lineLimit(1)
                    Spacer(minLength: 4)
                    if OwnerRunCommand.isOwnerRun(lang: language), let runInTerminal {
                        let verdict = OwnerRunCommand.sanitize(code)
                        Button { runInTerminal(code) } label: {
                            Label("Run in Terminal", systemImage: "play.fill")
                                .labelStyle(.titleAndIcon).font(.caption2.weight(.semibold))
                        }
                        .buttonStyle(.plain)
                        .foregroundStyle(verdict.command == nil ? Color.secondary : Color.accentColor)
                        .disabled(verdict.command == nil)
                        .help(verdict.reason ?? "Type this at a Commandem terminal prompt without running it. You press Return.")
                    }
                    Button { expandCode() } label: {
                        Image(systemName: "arrow.up.left.and.arrow.down.right").font(.caption2)
                            .foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain)
                    .help("Expand")
                    Button {
                        copyCode()
                    } label: {
                        Image(systemName: copyFailed ? "xmark" : (copied ? "checkmark" : "doc.on.doc"))
                            .font(.caption2)
                            .foregroundStyle(copyFailed ? StatusPalette.warn
                                             : (copied ? StatusPalette.good : Color.secondary))
                    }
                    .buttonStyle(.plain)
                    .help(copyFailed ? "Copy failed" : "Copy code")
                }
                .padding(.horizontal, Space.sm)
                .frame(height: Self.headerHeight - 1)
                .background(Color.white.opacity(0.05))
                Divider().opacity(0.4)
            }
            .contextMenu { codeMenu("header", registration: registration) }
        }

        var body: some View {
            let registration = CodeContextMenu.Registration(copy: copyCode, expand: expandCode)
            #if DEBUG
            if let context = codeMenuTestContext, context.probe.collectBodyInputDiagnostics {
                registration.bodyInputFingerprint = CodeContextMenu.BodyInputFingerprint.boundedSynthetic(code)
            }
            #endif
            return Self.codeBody(code: code, language: language, showLineNumbers: lineCount > 1,
                                 wrap: look.wrapCode, lineSpacing: look.lineSpacingPoints)
                // Room for the header's chrome even when the code is a short
                // one-liner (the overlay cannot widen the block).
                .frame(minWidth: 170, alignment: .leading)
                .padding(.top, Self.headerHeight)
                .themedSurface(.inset, fallback: Color.black.opacity(0.20),
                               in: RoundedRectangle(cornerRadius: Radius.sm))
                .overlay(alignment: .top) { headerBar(registration) }
            .overlay(
                RoundedRectangle(cornerRadius: Radius.sm)
                    .strokeBorder(.secondary.opacity(0.15))
            )
            .background(codeMenuMount(registration).frame(width: 0, height: 0).allowsHitTesting(false).accessibilityHidden(true))
            .sheet(isPresented: $expanded) {
                VStack(spacing: 0) {
                    HStack {
                        Text((language ?? "code").uppercased())
                            .font(.caption).fontWeight(.medium).foregroundStyle(.secondary).kerning(0.6)
                        Spacer()
                        Button { copyCode() } label: {
                            Label(copyFailed ? "Copy failed" : (copied ? "Copied" : "Copy"),
                                  systemImage: copyFailed ? "xmark" : (copied ? "checkmark" : "doc.on.doc"))
                        }
                        Button("Done") { expanded = false }.keyboardShortcut(.cancelAction)
                    }
                    .padding(10)
                    .contextMenu { codeMenu("sheetToolbar", registration: registration) }
                    Divider()
                    ScrollView([.horizontal, .vertical]) {
                        Self.codeBody(code: code, language: language, showLineNumbers: lineCount > 1)
                    }
                }
                .frame(minWidth: 640, idealWidth: 820, minHeight: 400, idealHeight: 640)
            }
        }

        private func copyCode() {
            let board: NSPasteboard
            #if DEBUG
            board = codeMenuTestContext?.pasteboard ?? .general
            #else
            board = .general
            #endif
            board.clearContents()
            // setString returns false when the write fails -- honor it so the
            // control shows an error mark instead of a checkmark it didn't earn.
            let ok = board.setString(code, forType: .string)
            copied = ok
            copyFailed = !ok
            DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) {
                copied = false; copyFailed = false
            }
        }

        // codeBody renders the syntax-highlighted code with an optional pinned
        // line-number gutter (the gutter stays put while the code scrolls
        // horizontally). Shared by the inline block and the expanded sheet.
        @ViewBuilder
        static func codeBody(code: String, language: String?, showLineNumbers: Bool,
                             wrap: Bool = false, lineSpacing: CGFloat = 0) -> some View {
            let mono = Font.system(.callout, design: .monospaced)
            HStack(alignment: .top, spacing: Space.sm) {
                // The gutter assumes one visual row per source line, so it is
                // not drawn while code wraps. Wrapping is display-only: the
                // Text is built from the same raw `code`, so Copy/Export bytes
                // are identical and the expanded sheet still scrolls.
                if showLineNumbers && !wrap {
                    let n = code.split(separator: "\n", omittingEmptySubsequences: false).count
                    Text((1...max(n, 1)).map(String.init).joined(separator: "\n"))
                        .lineSpacing(lineSpacing)
                        .font(mono).foregroundStyle(.tertiary)
                        .multilineTextAlignment(.trailing)
                        .padding(.leading, Space.sm).padding(.vertical, Space.sm)
                }
                if wrap {
                    Text(SyntaxHighlight.highlight(code: code, language: language))
                        .lineSpacing(lineSpacing)
                        .font(mono)
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.trailing, Space.sm).padding(.vertical, Space.sm)
                        .padding(.leading, Space.sm)
                } else {
                    ScrollView(.horizontal, showsIndicators: false) {
                        Text(SyntaxHighlight.highlight(code: code, language: language))
                            .lineSpacing(lineSpacing)
                            .font(mono)
                            .textSelection(.enabled)
                            .padding(.trailing, Space.sm).padding(.vertical, Space.sm)
                            .padding(.leading, showLineNumbers ? 0 : Space.sm)
                    }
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

    static func headingSize(_ level: Int, scale: CGFloat) -> CGFloat {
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

    // Key by a compact FINGERPRINT, not the raw text (memory audit,
    // 2026-08-09): the dictionary key retained the whole UNTRUNCATED message
    // -- a 500KB live tool dump cost 500KB in the key forever even though
    // parseBlocks truncates the VALUE at displayCharCap. length+hashValue is
    // per-launch seeded; a collision (astronomically unlikely within one
    // process) would mis-render one message, never corrupt state.
    private static func fingerprint(_ text: String) -> String {
        "\(text.count):\(text.hashValue)"
    }

    static func cachedBlocks(_ text: String) -> [Block] {
        let key = fingerprint(text)
        blockCacheLock.lock()
        defer { blockCacheLock.unlock() }
        if let cached = blockCache[key] { return cached }
        let result = parseBlocks(from: text)
        blockCache[key] = result
        blockCacheOrder.append(key)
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
            text = head + "\n\n*… content truncated for display (\(text.count) chars total). Open the source for the rest.*"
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
            // A blank line that only CLOSES a paragraph is not content. It used to stay on the prose block
            // whenever the next block was a list, a fence, a table, a heading or a quote ("What is left:",
            // blank, "- item" gave the prose "What is left:\n"), and both renderers drew that trailing
            // newline as an empty line: the doubled gap before a list (re-audit 2026-11-13).
            while let last = prose.last, last.trimmingCharacters(in: .whitespaces).isEmpty { prose.removeLast() }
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
        // Codex writes "\u{2022} " bullets (and "\u{25E6}" / "\u{2023}" for nested ones). A line
        // holding a second bullet glyph ("\u{2022} a \u{2022} b") is prose, not two items.
        let glyphBullets: Set<Character> = ["\u{2022}", "\u{25E6}", "\u{2023}"]
        if let f = s.first, "-*+".contains(f) || glyphBullets.contains(f),
           s.dropFirst().first == " ",
           !(glyphBullets.contains(f) && s.dropFirst(2).contains(where: { glyphBullets.contains($0) })) {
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

    // Entries over this many chars are rendered UNCACHED: a monster inline
    // string would pin its own size in the value (and, before fingerprint
    // keys, in the key too); such lines are rare enough that re-parsing
    // beats retaining them (memory audit, 2026-08-09).
    private static let inlineCacheEntryCap = 8_192

    // Static: it only touches the static caches, and the segment merge (a
    // static, cache-backed path) needs it without a view instance.
    static func inlineMarkdown(_ s: String) -> AttributedString {
        let key = Self.fingerprint(s)
        let cacheable = s.count <= Self.inlineCacheEntryCap
        if cacheable {
            Self.inlineCacheLock.lock()
            if let cached = Self.inlineCache[key] {
                Self.inlineCacheLock.unlock()
                return cached
            }
            Self.inlineCacheLock.unlock()
        }

        let opts = AttributedString.MarkdownParsingOptions(
            interpretedSyntax: .inlineOnlyPreservingWhitespace,
            failurePolicy: .returnPartiallyParsedIfPossible)
        let result = (try? AttributedString(markdown: s, options: opts))
            ?? AttributedString(s)

        if cacheable {
            Self.inlineCacheLock.lock()
            Self.inlineCache[key] = result
            Self.inlineCacheOrder.append(key)
            if Self.inlineCache.count > Self.inlineCacheLimit {
                let drop = Self.inlineCacheOrder.removeFirst()
                Self.inlineCache.removeValue(forKey: drop)
            }
            Self.inlineCacheLock.unlock()
        }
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

// MarkdownImageView renders a Markdown image in a SwiftUI row (the chat's
// live tail, a document preview). The owner rule is the settled transcript's
// (TranscriptMedia): a remote URL is a link labelled with the alt text and is
// NEVER fetched; a local file is shown only from inside the surface's media
// root, as the shared bounded thumbnail; everything else keeps the text.
// `body` touches no file: the path checks and the decode run in `.task`, off
// the main thread. (Before 2026-11-13 this view fetched any http(s) URL with
// AsyncImage as soon as the line appeared, and read any absolute path with
// NSImage(contentsOfFile:) from `body`.)
struct MarkdownImageView: View {
    let alt: String
    let src: String
    let baseURL: URL?
    /// Past the per-document picture cap: the label only, no decode.
    var overCap = false
    @Environment(\.transcriptMediaRoot) private var mediaRoot
    @State private var picture: NSImage?
    @State private var loading = true

    var body: some View {
        if overCap { fallback } else { presented }
    }

    @ViewBuilder private var presented: some View {
        switch TranscriptMedia.rowPresentation(alt: alt, src: src, root: mediaRoot) {
        case .link(let label, let url):
            LinkOpenWebLink(url: url) { Text(label) }
                .buttonStyle(.link)
                .help(LinkOpen.shown(url))
        case .text:
            fallback
        case .local:
            Group {
                if let box = TranscriptMedia.rowBox(loading: loading, picture: picture) {
                    Group {
                        if let picture {
                            Image(nsImage: picture).resizable().scaledToFit()
                                .accessibilityLabel(alt.isEmpty ? "image" : alt)
                        } else {
                            // The picture's box is held while it loads, so the text below does not jump.
                            Color.secondary.opacity(0.08)
                        }
                    }
                    .frame(width: box.width, height: box.height, alignment: .leading)
                    .clipShape(RoundedRectangle(cornerRadius: Radius.sm))
                } else {
                    fallback
                }
            }
            .task(id: src + "\u{1}" + (mediaRoot ?? "")) {
                loading = true
                picture = await TranscriptMedia.rowPicture(src: src, base: baseURL, root: mediaRoot)
                loading = false
            }
        }
    }

    private var fallback: some View {
        HStack(spacing: 6) {
            Image(systemName: "photo").foregroundStyle(.secondary)
            Text(alt.isEmpty ? src : alt).font(.caption).foregroundStyle(.secondary)
        }
        .padding(6)
        .themedSurface(.inset, fallback: Color.secondary.opacity(0.08))
        .clipShape(RoundedRectangle(cornerRadius: Radius.sm))
    }
}
