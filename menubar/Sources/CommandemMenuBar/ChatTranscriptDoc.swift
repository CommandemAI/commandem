import AppKit
import SwiftUI

// The TextKit-backed SETTLED-transcript surface (phase 146's endgame lever).
//
// WHY THIS EXISTS: after the row flattening (merged markdown runs, overlay
// footer), the mono table fallback, and the pop-up deferrals, the app STILL
// wedged on the mount pass over a heavy resumed transcript -- 2026-08-13
// 04:23Z + 04:25Z on build 1118, an auto-restart LOOP, and the capture is
// pure stack machinery: explicitAlignment 1188 / StackLayout 782, views=none,
// zero pop-up frames. The residual is the ARCHITECTURE: a LazyVStack of
// deep per-row SwiftUI trees re-proposed under the pane's fan-out. Making
// rows cheaper bounded the class; it could not eliminate it.
//
// So settled history stops being SwiftUI rows at all. Everything painted
// EXCEPT the live tail renders through ONE NSTextView as a styled document
// (the FilesPane-editor precedent: TextKit's sizeThatFits is a cheap,
// cache-friendly answer, not a stack recursion). The live tail -- the last
// few messages, the streaming bubble, the composer -- keeps the full SwiftUI
// path and every interactive affordance.
//
// AFFORDANCE CHANGES, stated plainly (the settled region only):
//   - No per-message action bar / ellipsis / Edit&rewind / Reply targets.
//     Copy works BETTER (native selection across the whole history); the
//     History tab and the live tail keep the full affordances.
//   - Tool rows are one-line summaries; they do not expand in place.
//   - Over-fold content stays folded (no "Show full message" in the doc);
//     a dim note names the elision.
//   - Settled history reads as a document (role-labeled turns), not bubbles.
//   - Find-in-chat jumps to the settled block, not the exact old message.
//
// DISPLAY CONTRACTS HONORED: layoutBudget (12k) still bounds what is
// painted; contentFold bounds each message's text; the show-earlier banner
// and hidden-history math are untouched (the doc renders a SLICE of the same
// displayed window the rows rendered).
enum TranscriptDoc {

    // MARK: - Style

    /// Marks a range as sitting inside a chat bubble; the value is the fill
    /// NSColor. Drawn by BubbleLayoutManager -- an ATTRIBUTE costs no layout,
    /// which is the whole doctrine of this renderer.
    static let bubbleAttr = NSAttributedString.Key("commandemBubble")

    /// The pref palette, mirrored from ChatAppearancePrefs.color (SwiftUI
    /// side). Kept in the same order so the Settings picker maps 1:1.
    static func bubbleNSColor(_ name: String) -> NSColor {
        switch name {
        case "Green": return .systemGreen
        case "Indigo": return .systemIndigo
        case "Purple": return .systemPurple
        case "Pink": return .systemPink
        case "Teal": return .systemTeal
        case "Orange": return .systemOrange
        case "Gray": return .systemGray
        case "Accent": return .controlAccentColor
        default: return .systemBlue
        }
    }

    struct Style: Hashable {
        var bodySize: CGFloat
        var designName: String
        /// The user's bubble-color pref (ChatAppearancePrefs vocabulary).
        var bubbleName: String = "Blue"

        var body: NSFont { TranscriptDoc.nsFont(size: bodySize, designName: designName) }
        var mono: NSFont { NSFont.monospacedSystemFont(ofSize: max(bodySize - 1, 9), weight: .regular) }
        var chrome: NSFont { NSFont.systemFont(ofSize: 10, weight: .semibold) }
    }

    static func nsFont(size: CGFloat, designName: String,
                       weight: NSFont.Weight = .regular) -> NSFont {
        let base = NSFont.systemFont(ofSize: size, weight: weight)
        let design: NSFontDescriptor.SystemDesign?
        switch designName {
        case "Monospaced": design = .monospaced
        case "Rounded": design = .rounded
        case "Serif": design = .serif
        default: design = nil
        }
        guard let design,
              let desc = base.fontDescriptor.withDesign(design),
              let f = NSFont(descriptor: desc, size: size) else { return base }
        return f
    }

    private static func bolded(_ f: NSFont) -> NSFont {
        NSFontManager.shared.convert(f, toHaveTrait: .boldFontMask)
    }
    private static func italicized(_ f: NSFont) -> NSFont {
        NSFontManager.shared.convert(f, toHaveTrait: .italicFontMask)
    }

    private static func paragraph(spacing: CGFloat = 0, headIndent: CGFloat = 0) -> NSParagraphStyle {
        let p = NSMutableParagraphStyle()
        p.paragraphSpacing = spacing
        p.headIndent = headIndent
        return p
    }

    // MARK: - Inline resolution

    /// Resolve an AttributedString (Foundation inline intents from
    /// inlineMarkdown, or SwiftUI foregroundColor runs from SyntaxHighlight)
    /// into concrete NSFont/NSColor attributes an NSTextView renders.
    /// SwiftUI resolves these intents inside Text; TextKit does not, so the
    /// doc builder must.
    static func resolveInline(_ a: AttributedString, base: NSFont,
                              color: NSColor = .labelColor) -> NSAttributedString {
        let out = NSMutableAttributedString()
        for run in a.runs {
            let text = String(a.characters[run.range])
            var font = base
            var attrs: [NSAttributedString.Key: Any] = [:]
            if let intent = run.inlinePresentationIntent {
                if intent.contains(.stronglyEmphasized) { font = bolded(font) }
                if intent.contains(.emphasized) { font = italicized(font) }
                if intent.contains(.code) {
                    font = NSFont.monospacedSystemFont(ofSize: base.pointSize - 1,
                                                       weight: .regular)
                    attrs[.backgroundColor] = NSColor.secondaryLabelColor.withAlphaComponent(0.12)
                }
            }
            var fg = color
            if let c = run.foregroundColor { fg = NSColor(c) }
            if let link = run.link {
                attrs[.link] = link
                fg = NSColor.linkColor
            }
            attrs[.font] = font
            attrs[.foregroundColor] = fg
            out.append(NSAttributedString(string: text, attributes: attrs))
        }
        return out
    }

    // MARK: - Fragments (one message -> one attributed chunk, cached)

    private static var fragCache: [String: NSAttributedString] = [:]
    private static var fragOrder: [String] = []
    private static let fragLock = NSLock()
    private static let fragLimit = 2000

    static func fragmentKey(_ m: CommandemChat.ChatMessage, style: Style) -> String {
        "\(m.role):\(m.text.count):\(m.text.hashValue):\(m.toolName):\(m.toolResult?.count ?? -1):\(m.toolError):\(m.sidecarAnswer?.count ?? -1):\(m.queued):\(m.steering):\(m.timestamp.timeIntervalSince1970):\(style.bodySize):\(style.designName):\(style.bubbleName)"
    }

    static func fragment(_ m: CommandemChat.ChatMessage, style: Style) -> NSAttributedString {
        let key = fragmentKey(m, style: style)
        fragLock.lock()
        if let hit = fragCache[key] { fragLock.unlock(); return hit }
        fragLock.unlock()
        let built = buildFragment(m, style: style)
        fragLock.lock()
        fragCache[key] = built
        fragOrder.append(key)
        if fragCache.count > fragLimit {
            fragCache.removeValue(forKey: fragOrder.removeFirst())
        }
        fragLock.unlock()
        return built
    }

    /// Real paragraph spacing instead of tiny-font blank lines. `before` is
    /// the inter-message gap (on the header line), `spacing` the intra-block
    /// gap, `indent` a body inset so a turn reads as a block, not a wall.
    static func para(before: CGFloat = 0, spacing: CGFloat = 0,
                     indent: CGFloat = 0,
                     align: NSTextAlignment = .natural) -> NSParagraphStyle {
        let ps = NSMutableParagraphStyle()
        ps.paragraphSpacingBefore = before
        ps.paragraphSpacing = spacing
        ps.headIndent = indent
        ps.firstLineHeadIndent = indent
        ps.alignment = align
        return ps
    }

    private static func chrome(_ s: String, style: Style,
                               color: NSColor = .secondaryLabelColor) -> NSAttributedString {
        NSAttributedString(string: s, attributes: [
            .font: style.chrome, .foregroundColor: color,
        ])
    }

    private static func buildFragment(_ m: CommandemChat.ChatMessage,
                                      style: Style,
                                      expandedBody: Bool = false,
                                      expandedTool: Bool = false) -> NSAttributedString {
        let out = NSMutableAttributedString()
        let ts = ChatMessageRow.chatTimestamp(m.timestamp)

        switch m.role {
        case "tool":
            // One-line summary: name, input, outcome. No in-place expansion
            // in the settled region (the affordance simplification).
            let declined = m.toolName == "AskUserQuestion" && m.toolError
            let mark = m.toolResult == nil ? "…"
                : (declined ? "?" : (m.toolError ? "✕" : "✓"))
            let input = m.filePath.isEmpty ? m.toolInput : (m.filePath as NSString).lastPathComponent
            let line = "⚙ \(m.toolName)\(input.isEmpty ? "" : "  \(String(input.prefix(80)))")  \(mark)\n"
            out.append(NSAttributedString(string: line, attributes: [
                .font: NSFont.monospacedSystemFont(ofSize: 10, weight: .regular),
                .foregroundColor: declined || !m.toolError || m.toolResult == nil
                    ? NSColor.secondaryLabelColor : NSColor.systemRed,
                .paragraphStyle: para(before: 8, spacing: 2),
            ]))
            // EXPANDED tool result: the affordance the settled document used to
            // drop ("no in-place expansion in the settled region"). A link run
            // gives it back, and the output is capped like every other text
            // sink -- a 256KB tool dump is exactly the case a render cap exists
            // for.
            if expandedTool, let result = m.toolResult, !result.isEmpty {
                let slice = DisplaySlice.head(result, cap: DisplaySlice.rowCap)
                out.append(NSAttributedString(string: String(slice.shown) + "\n", attributes: [
                    .font: NSFont.monospacedSystemFont(ofSize: max(style.bodySize - 2, 9),
                                                       weight: .regular),
                    .foregroundColor: NSColor.secondaryLabelColor,
                ]))
                if slice.hidden > 0 {
                    out.append(chrome("… +\(slice.hidden) more chars (open the file or History for all)\n",
                                      style: style, color: .tertiaryLabelColor))
                }
            }

        case "system":
            out.append(NSAttributedString(string: String(m.text.prefix(2000)) + "\n", attributes: [
                .font: NSFont.systemFont(ofSize: 10),
                .foregroundColor: NSColor.secondaryLabelColor,
            ]))

        case "sidecar":
            out.append(chrome("Quick answer  \(ts)\n", style: style))
            let q = String(DisplaySlice.head(m.text, cap: DisplaySlice.rowCap).shown)
            out.append(NSAttributedString(string: q + "\n", attributes: [
                .font: italicized(style.body), .foregroundColor: NSColor.secondaryLabelColor,
            ]))
            if let a = m.sidecarAnswer {
                if m.sidecarError {
                    out.append(NSAttributedString(string: a + "\n", attributes: [
                        .font: style.body, .foregroundColor: NSColor.systemOrange,
                    ]))
                } else {
                    appendMarkdown(a, into: out, style: style)
                }
            }

        default: // user / assistant bubbles -> role-labeled document turns
            let isUser = m.role == "user"
            let name = isUser ? "You" : "Claude"
            let nameColor: NSColor = isUser ? .controlAccentColor : .labelColor
            // Parity with ChatMessageRow: user turns sit on the TRAILING edge
            // in a solid pref-colored bubble with white text; assistant turns
            // on the leading edge in a quiet neutral bubble. Alignment is a
            // paragraph attribute and the bubble is a drawing attribute --
            // neither costs layout.
            let align: NSTextAlignment = isUser ? .right : .natural
            let header = NSMutableAttributedString()
            header.append(NSAttributedString(string: name, attributes: [
                .font: NSFont.systemFont(ofSize: max(style.bodySize - 2, 10), weight: .semibold),
                .foregroundColor: nameColor,
                .paragraphStyle: para(before: 14, spacing: 3, align: align),
            ]))
            header.append(NSAttributedString(string: "  " + ts, attributes: [
                .font: NSFont.systemFont(ofSize: max(style.bodySize - 3, 9)),
                .foregroundColor: NSColor.tertiaryLabelColor,
                .paragraphStyle: para(before: 14, spacing: 3, align: align),
            ]))
            if m.steering { header.append(chrome("  ⌁ steering", style: style, color: .controlAccentColor)) }
            else if m.queued { header.append(chrome("  queued", style: style)) }
            header.append(NSAttributedString(string: "\n"))
            out.append(header)
            // contentFold contract: settled content past the fold renders the
            // folded preview plus a named elision (no expand affordance here).
            let folded = ChatMessageRow.shouldFold(m.text) && !expandedBody
            let shown = folded ? ChatMessageRow.foldedPreview(m.text) : m.text
            // Build the body separately so the bubble + alignment can be
            // applied to exactly the body range (the header and action line
            // stay outside the bubble, like the old row).
            let bodyBuf = NSMutableAttributedString()
            appendMarkdown(shown, into: bodyBuf, style: style)
            var bodyRange = NSRange(location: 0, length: bodyBuf.length)
            // Exclude the trailing newline so the bubble hugs the last line
            // instead of stretching a full-width empty fragment.
            if bodyBuf.string.hasSuffix("\n") { bodyRange.length -= 1 }
            if bodyRange.length > 0 {
                if isUser {
                    let fill = bubbleNSColor(style.bubbleName)
                    bodyBuf.addAttributes([bubbleAttr: fill,
                                           .foregroundColor: NSColor.white],
                                          range: bodyRange)
                } else {
                    bodyBuf.addAttribute(bubbleAttr,
                                         value: NSColor.secondaryLabelColor.withAlphaComponent(0.08),
                                         range: bodyRange)
                }
                // Re-align every paragraph in the body without discarding the
                // spacing each run already carries.
                bodyBuf.enumerateAttribute(.paragraphStyle, in: bodyRange) { v, r, _ in
                    let ps = ((v as? NSParagraphStyle) ?? NSParagraphStyle.default)
                        .mutableCopy() as! NSMutableParagraphStyle
                    ps.alignment = align
                    bodyBuf.addAttribute(.paragraphStyle, value: ps, range: r)
                }
            }
            out.append(bodyBuf)
            if folded {
                out.append(NSAttributedString(
                    string: "… folded (\(m.text.count) chars).\n",
                    attributes: [
                        .font: NSFont.systemFont(ofSize: 10),
                        .foregroundColor: NSColor.tertiaryLabelColor,
                        .paragraphStyle: para(align: align),
                    ]))
            }
        }
        return out
    }

    /// Markdown blocks -> attributed runs, reusing the SAME pure pieces the
    /// SwiftUI path uses (cachedBlocks, inlineMarkdown, SyntaxHighlight,
    /// monoGrid) so the two renderings cannot drift on content.
    static func appendMarkdown(_ text: String, into out: NSMutableAttributedString,
                               style: Style) {
        for blk in MarkdownText.cachedBlocks(text) {
            switch blk {
            case .prose(let s):
                out.append(resolveInline(MarkdownText.inlineMarkdown(s), base: style.body))
                out.append(NSAttributedString(string: "\n"))
            case .heading(let level, let s):
                let f = nsFont(size: MarkdownText.headingSize(level, scale: 1),
                               designName: style.designName, weight: .bold)
                out.append(resolveInline(MarkdownText.inlineMarkdown(s), base: f))
                out.append(NSAttributedString(string: "\n"))
            case .list(let items):
                for it in items {
                    let indent = String(repeating: "    ", count: it.indent)
                    out.append(NSAttributedString(string: indent + it.marker + " ", attributes: [
                        .font: style.body, .foregroundColor: NSColor.secondaryLabelColor,
                    ]))
                    out.append(resolveInline(MarkdownText.inlineMarkdown(it.body), base: style.body))
                    out.append(NSAttributedString(string: "\n"))
                }
            case .quote(let s):
                out.append(NSAttributedString(string: "\u{258D} ", attributes: [
                    .font: style.body, .foregroundColor: NSColor.secondaryLabelColor,
                ]))
                out.append(resolveInline(MarkdownText.inlineMarkdown(s), base: style.body,
                                         color: .secondaryLabelColor))
                out.append(NSAttributedString(string: "\n"))
            case .rule:
                out.append(chrome("\u{2500}\u{2500}\u{2500}\n", style: style,
                                  color: .tertiaryLabelColor))
            case .code(let s, let lang):
                if let lang { out.append(chrome(lang.uppercased() + "\n", style: style,
                                                color: .tertiaryLabelColor)) }
                // The isDark overload, guarded: xctest has no NSApplication
                // (the documented reason SyntaxHighlightTests use it too).
                let isDark = (NSApp as NSApplication?)?.effectiveAppearance
                    .bestMatch(from: [.darkAqua, .aqua]) != .aqua
                let code = NSMutableAttributedString(
                    attributedString: resolveInline(SyntaxHighlight.highlight(code: s, language: lang,
                                                                              isDark: isDark),
                                                    base: style.mono))
                code.addAttributes([
                    .backgroundColor: NSColor.secondaryLabelColor.withAlphaComponent(0.08),
                    .paragraphStyle: para(spacing: 1, indent: 8),
                ], range: NSRange(location: 0, length: code.length))
                out.append(code)
                out.append(NSAttributedString(string: "\n"))
            case .table(let tbl):
                let grid = MarkdownText.TableBlockView.monoGrid(tbl)
                out.append(NSAttributedString(string: grid.text + "\n", attributes: [
                    .font: NSFont.monospacedSystemFont(ofSize: max(style.bodySize - 2, 9), weight: .regular),
                    .foregroundColor: NSColor.labelColor,
                ]))
                if grid.hiddenRows > 0 {
                    out.append(chrome("+\(grid.hiddenRows) more rows\n", style: style,
                                      color: .tertiaryLabelColor))
                }
            case .image(let alt, let src):
                out.append(chrome("[image: \(alt.isEmpty ? src : alt)]\n", style: style))
            }
        }
    }

    // MARK: - Whole document

    // MARK: - Per-message actions as LINK RUNS
    //
    // How a DOCUMENT keeps per-item actions -- the DiffDoc precedent, where
    // Stage/Discard ride link runs per hunk. This is what closes the false
    // choice the campaign had been stuck in: the 229x document path could not
    // carry an action bar, so the fast renderer cost you every per-message
    // control. It does not have to. A link run is a range of text with a URL,
    // and NSTextView reports the click with the character index -- which is
    // per-message targeting inside a single laid-out document, at zero layout
    // cost (a link is an ATTRIBUTE, not a view).
    //
    // The affordances are DELIBERATELY the row's own vocabulary (Copy, Reply,
    // Edit, Resend, Retry, Regenerate, tool expand, open file), so switching
    // renderers is not a re-learn.

    static func linkURL(action: String, message id: UUID) -> URL {
        URL(string: "commandem-msg://\(action)/\(id.uuidString)")!
    }

    static func parseLink(_ url: URL) -> (action: String, id: UUID)? {
        guard url.scheme == "commandem-msg", let action = url.host else { return nil }
        let raw = url.path.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        guard let id = UUID(uuidString: raw) else { return nil }
        return (action, id)
    }

    /// What the document is allowed to offer. `nil` = no action runs at all,
    /// which is the SETTLED-region contract the split path relies on (those
    /// messages have live SwiftUI rows elsewhere, and two action bars for one
    /// message would be worse than none).
    struct ActionPolicy {
        var canRetry: Bool
        var canRegenerate: Bool
        /// Messages whose folded body is currently expanded.
        var expanded: Set<UUID>
        /// Tool rows currently expanded.
        var expandedTools: Set<UUID>
    }

    private static func actionRun(_ title: String, _ action: String, _ id: UUID,
                                  style: Style, align: NSTextAlignment) -> NSAttributedString {
        NSAttributedString(string: title, attributes: [
            .font: NSFont.systemFont(ofSize: max(style.bodySize - 4, 9)),
            .link: linkURL(action: action, message: id),
            .paragraphStyle: para(before: 2, spacing: 4, align: align),
        ])
    }

    private static func actionSeparator(_ style: Style) -> NSAttributedString {
        chrome("  \u{00B7}  ", style: style, color: .tertiaryLabelColor)
    }

    /// The action line under one message. Kept to ONE line so the document's
    /// height cost per message is a single line fragment.
    static func actionLine(_ m: CommandemChat.ChatMessage, style: Style,
                           policy: ActionPolicy) -> NSAttributedString {
        let out = NSMutableAttributedString()
        let align: NSTextAlignment = m.role == "user" ? .right : .natural
        var first = true
        func add(_ title: String, _ action: String) {
            if !first { out.append(actionSeparator(style)) }
            first = false
            out.append(actionRun(title, action, m.id, style: style, align: align))
        }
        add("Copy", "copy")
        add("Reply", "reply")
        if m.role == "user" {
            add("Edit", "edit")
            add("Resend", "resend")
        } else {
            if policy.canRetry { add("Retry", "retry") }
            if policy.canRegenerate { add("Regenerate", "regenerate") }
        }
        if ChatMessageRow.shouldFold(m.text) {
            add(policy.expanded.contains(m.id) ? "Fold" : "Show full message", "fold")
        }
        out.append(NSAttributedString(string: "\n"))
        return out
    }

    /// Tool rows get their own, smaller set: expansion (the affordance the
    /// settled document dropped) and open-the-file, which is the one the owner
    /// values most ("view files mentioned in chat" -- the thing VS Code's
    /// Claude chat does poorly).
    static func toolActionLine(_ m: CommandemChat.ChatMessage, style: Style,
                               policy: ActionPolicy) -> NSAttributedString? {
        let hasResult = !(m.toolResult ?? "").isEmpty
        let hasFile = !m.filePath.isEmpty
        guard hasResult || hasFile else { return nil }
        let out = NSMutableAttributedString()
        var first = true
        func add2(_ title: String, _ action: String) {
            if !first { out.append(actionSeparator(style)) }
            first = false
            out.append(actionRun(title, action, m.id, style: style, align: .natural))
        }
        if hasResult { add2(policy.expandedTools.contains(m.id) ? "Collapse" : "Expand", "tool") }
        if hasFile { add2("Open file", "open") }
        out.append(NSAttributedString(string: "\n"))
        return out
    }

    /// Divider runs for the "New" marker and the resumed-session boundary,
    /// placed by the SAME timestamp/flag logic the row path uses.
    static func build(_ messages: [CommandemChat.ChatMessage], style: Style,
                      newMarker: Date?, policy: ActionPolicy? = nil) -> NSAttributedString {
        buildWithRanges(messages, style: style, newMarker: newMarker, policy: policy).text
    }

    /// The same document, plus WHERE each message landed in it. A document has
    /// no per-message view to scroll to, so find/jump needs the character
    /// range -- which the assembly already knows and would otherwise throw
    /// away. Returning it here is what lets the fast renderer keep
    /// find-in-chat instead of listing it as a casualty.
    static func buildWithRanges(_ messages: [CommandemChat.ChatMessage], style: Style,
                                newMarker: Date?, policy: ActionPolicy? = nil)
        -> (text: NSAttributedString, ranges: [UUID: NSRange]) {
        var ranges: [UUID: NSRange] = [:]
        let out = NSMutableAttributedString()
        let boundary = ChatTranscriptView.firstNewBoundary(messages, marker: newMarker)
        for (i, m) in messages.enumerated() {
            if i == boundary {
                out.append(NSAttributedString(string: "\u{2500}\u{2500} New \u{2500}\u{2500}\n", attributes: [
                    .font: NSFont.systemFont(ofSize: 10, weight: .semibold),
                    .foregroundColor: NSColor.controlAccentColor,
                    .paragraphStyle: para(before: 10, spacing: 6),
                ]))
            }
            // An EXPANDED message bypasses the fragment cache on purpose: the
            // cache is keyed by content and style, expansion is neither, and
            // an expansion is a rare user-initiated act. Keeping it out of the
            // key keeps the common path's cache hit rate at 100%.
            let start = out.length
            let expandedBody = policy?.expanded.contains(m.id) ?? false
            let expandedTool = policy?.expandedTools.contains(m.id) ?? false
            if expandedBody || expandedTool {
                out.append(buildFragment(m, style: style,
                                         expandedBody: expandedBody,
                                         expandedTool: expandedTool))
            } else {
                out.append(fragment(m, style: style))
            }
            if let policy {
                switch m.role {
                case "tool":
                    if let line = toolActionLine(m, style: style, policy: policy) { out.append(line) }
                case "user", "assistant":
                    out.append(actionLine(m, style: style, policy: policy))
                default:
                    break
                }
            }
            ranges[m.id] = NSRange(location: start, length: out.length - start)
            if m.historical, i + 1 < messages.count, !messages[i + 1].historical {
                out.append(chrome("\u{21A9} resumed session - earlier messages above\n", style: style))
            }
        }
        return (out, ranges)
    }

    /// One stable key for the whole settled slice; the representable rebuilds
    /// the storage only when this changes (a new settled message, a tool
    /// result landing, a pref change) -- never per token.
    static func docKey(_ messages: [CommandemChat.ChatMessage], style: Style,
                       newMarker: Date?) -> Int {
        var h = Hasher()
        h.combine(messages.count)
        for m in messages {
            h.combine(m.id)
            h.combine(m.text.count)
            h.combine(m.toolResult?.count ?? -1)
            h.combine(m.queued); h.combine(m.steering)
            h.combine(m.sidecarAnswer?.count ?? -1)
        }
        h.combine(style)
        h.combine(newMarker)
        return h.finalize()
    }
}

/// Draws rounded chat bubbles behind ranges tagged with
/// `TranscriptDoc.bubbleAttr` -- TextKit's own extension point for exactly
/// this (`drawBackground` runs per damaged glyph range during drawing, not
/// during layout, so bubbles cost paint, never layout). This is the AppKit
/// capability SwiftUI never exposes: the old renderer needed a view per
/// bubble; this one needs an attribute.
final class BubbleLayoutManager: NSLayoutManager {
    override func drawBackground(forGlyphRange glyphsToShow: NSRange, at origin: NSPoint) {
        if let ts = textStorage, let tc = textContainers.first {
            let chars = characterRange(forGlyphRange: glyphsToShow, actualGlyphRange: nil)
            ts.enumerateAttribute(TranscriptDoc.bubbleAttr, in: chars) { value, range, _ in
                guard let fill = value as? NSColor else { return }
                let glyphs = glyphRange(forCharacterRange: range, actualCharacterRange: nil)
                guard glyphs.length > 0 else { return }
                var rect = boundingRect(forGlyphRange: glyphs, in: tc)
                rect = rect.offsetBy(dx: origin.x, dy: origin.y)
                    .insetBy(dx: -7, dy: -4)
                fill.setFill()
                NSBezierPath(roundedRect: rect, xRadius: 9, yRadius: 9).fill()
            }
        }
        super.drawBackground(forGlyphRange: glyphsToShow, at: origin)
    }
}

// MARK: - The representable

/// ONE NSTextView hosting the settled document. Selection + copy are native;
/// layout is TextKit's own (no SwiftUI stacks to re-propose). Height answers
/// come from a per-width cache over layoutManager.usedRect -- the cheap
/// sizeThatFits that made the FilesPane editor immune to the wedge class.
struct TranscriptDocView: NSViewRepresentable {
    let messages: [CommandemChat.ChatMessage]
    let fontSizeName: String
    let fontDesignName: String
    let newMarker: Date?
    var bubbleColorName: String = "Blue"

    private var style: TranscriptDoc.Style {
        .init(bodySize: ChatAppearancePrefs.size(fontSizeName),
              designName: fontDesignName,
              bubbleName: bubbleColorName)
    }

    final class Coordinator {
        var key: Int = 0
        var heights: [CGFloat: CGFloat] = [:]
    }
    func makeCoordinator() -> Coordinator { Coordinator() }

    #if DEBUG
    /// See the note in sizeThatFits: the in-content layout-pass counter the
    /// convergence probe reads. Never compiled into release.
    nonisolated(unsafe) static var proposalCountForTesting = 0
    #endif

    func makeNSView(context: Context) -> NSTextView {
        // Explicit TextKit-1 stack: deterministic measurement via
        // layoutManager.usedRect (accessing .layoutManager on a default
        // view would flip it out of TextKit 2 anyway; being explicit keeps
        // the intent readable).
        let storage = NSTextStorage()
        let layout = BubbleLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        container.widthTracksTextView = true
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        let tv = NSTextView(frame: .zero, textContainer: container)
        tv.isEditable = false
        tv.isSelectable = true
        tv.drawsBackground = false
        tv.textContainerInset = NSSize(width: 0, height: 0)
        tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = false
        tv.autoresizingMask = []
        return tv
    }

    func updateNSView(_ tv: NSTextView, context: Context) {
        let _ = RenderWatch.tick("TranscriptDoc")
        let key = TranscriptDoc.docKey(messages, style: style, newMarker: newMarker)
        guard context.coordinator.key != key else { return }
        context.coordinator.key = key
        context.coordinator.heights = [:]
        tv.textStorage?.setAttributedString(
            TranscriptDoc.build(messages, style: style, newMarker: newMarker))
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView tv: NSTextView,
                      context: Context) -> CGSize? {
        RenderWatch.LayoutPassBeacon.tick()
        RenderWatch.SubBeacons.tick(.doc) // wedge-41 sub-region attribution
        defer { RenderWatch.SubBeacons.done(.doc) } // entries>exits = inside a pass
        #if DEBUG
        // Convergence instrument (ConvergenceProbeTests): the doc sits INSIDE
        // the transcript's scroll content, so it is proposed on every content
        // layout pass -- body-eval counters structurally cannot see
        // pure-layout iterations (the field wedges are views=none), and an
        // outer .background probe is never re-proposed because the scroll
        // container's OUTER frame is constant. This counter is the in-content
        // layout-pass signal.
        Self.proposalCountForTesting += 1
        #endif
        guard let w = proposal.width, w > 0, w.isFinite else { return nil }
        if let h = context.coordinator.heights[w] { return CGSize(width: w, height: h) }
        guard let container = tv.textContainer, let lm = tv.layoutManager else { return nil }
        container.size = NSSize(width: w, height: .greatestFiniteMagnitude)
        lm.ensureLayout(for: container)
        let h = ceil(lm.usedRect(for: container).height)
        context.coordinator.heights[w] = h
        return CGSize(width: w, height: h)
    }
}
