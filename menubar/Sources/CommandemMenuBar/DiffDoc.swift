import AppKit
import SwiftUI

// The TextKit-backed hunk-staging surface (phase 146, the detail:Diff
// endgame). The 2026-08-13 06:58Z field wedge -- and its 3/5 soak
// reproduction over a many-small-hunks tree -- fired on HunkStagingView's
// MOUNT: up to 60 hunk cards, each a stack of chrome around a nested
// DiffText. Flattening the cards to shallow pairs still failed 2/5: sixty
// action rows plus sixty one-Text hunks is STILL a row architecture, and
// the campaign's doctrine line ("a row count is itself a cost... the fix
// is NO rows") applies literally. So the whole budgeted hunk list is now
// ONE NSTextView document -- colored diff lines with per-hunk header lines
// whose [Stage]/[Discard] affordances are LINK RUNS routed through the
// text view's delegate to the same applyHunk/discard flows. TextKit answers
// sizeThatFits from a per-width cache (the TranscriptDoc/FilesPane
// precedent), so the pane's proposal fan-out has nothing to recurse into.
//
// Affordances, stated plainly: Stage/Discard are now inline text links on
// each hunk's header line (was: bordered buttons per card); selection +
// copy span the whole diff natively. The discard confirmation dialog is
// unchanged (the link routes to the same @State the dialog watches).
enum DiffDoc {

    static let stageScheme = "commandem-hunk"

    static let hunkContextAttribute = NSAttributedString.Key("commandem.diff.hunkContextTarget")
    /// Rendered projection index plus captured direction; never raw patch data.
    @objc(CommandemMenuBarDiffHunkContextTarget)
    final class HunkContextTarget: NSObject, NSCopying, NSSecureCoding {
        static var supportsSecureCoding: Bool { true }
        let index: Int
        let staged: Bool
        init(index: Int, staged: Bool) { self.index = index; self.staged = staged; super.init() }
        required init?(coder: NSCoder) {
            guard coder.containsValue(forKey: "index"), coder.containsValue(forKey: "staged") else { return nil }
            let value = coder.decodeInteger(forKey: "index")
            guard value >= 0 else { return nil }
            index = value
            staged = coder.decodeBool(forKey: "staged")
            super.init()
        }
        func encode(with coder: NSCoder) {
            coder.encode(index, forKey: "index")
            coder.encode(staged, forKey: "staged")
        }
        func copy(with zone: NSZone? = nil) -> Any { self }
    }
    enum HunkContextAction: String, ContextMenuActionID {
        case stage, unstage, discard
        var menuIdentifier: String { "diff.hunk." + rawValue }
    }
    @MainActor
    static func hunkContextMenu(_ target: HunkContextTarget, available: Bool,
                                perform: @escaping (HunkContextAction) -> Void) -> NSMenu {
        let action: HunkContextAction = target.staged ? .unstage : .stage
        let reason = available ? nil : "This rendered hunk is no longer available."
        var entries: [ContextMenuEntry<HunkContextAction>] = [
            .action(ContextMenuAction(id: action, title: target.staged ? "Unstage hunk" : "Stage hunk",
                disabledReason: reason, action: { perform(action) }))
        ]
        if !target.staged {
            // This selects the owner's existing confirmation, never discards eagerly.
            entries.append(.action(ContextMenuAction(id: .discard, title: "Discard hunk…",
                disabledReason: reason, action: { perform(.discard) })))
        }
        return ContextMenuPresentation.nativeMenu(entries)
    }

    static func linkURL(action: String, index: Int) -> URL {
        URL(string: "\(stageScheme)://\(action)/\(index)")!
    }

    /// Parse a doc link back into (action, index); nil for foreign URLs.
    static func parseLink(_ url: URL) -> (action: String, index: Int)? {
        guard url.scheme == stageScheme,
              let action = url.host,
              let idx = Int(url.path.trimmingCharacters(in: CharacterSet(charactersIn: "/")))
        else { return nil }
        return (action, idx)
    }

    static let bodyFont = NSFont.monospacedSystemFont(ofSize: 12, weight: .regular)
    static let chromeFont = NSFont.systemFont(ofSize: 10, weight: .semibold)

    /// One diff line's color, mirroring diffLineColor's rules with dynamic
    /// system colors (theme-safe at draw time).
    static func lineColor(_ line: some StringProtocol) -> NSColor {
        if line.hasPrefix("diff --git") || line.hasPrefix("@@")
            || line.hasPrefix("====") || line.hasPrefix("index ") {
            return .systemTeal
        }
        if line.hasPrefix("---") || line.hasPrefix("+++") { return .secondaryLabelColor }
        if line.hasPrefix("+") { return .systemGreen }
        if line.hasPrefix("-") { return .systemRed }
        return .labelColor
    }

    /// Build the whole staging document: per hunk a header line (file,
    /// summary, the action links) then its colored diff lines. Bounded by
    /// the CALLER's budgets (shownHunks / lineBudget) exactly as the card
    /// list was; per-line chars capped at DiffText.maxLineChars.
    static let commentAnchorAttribute = NSAttributedString.Key("commandem.diff.commentAnchor")

    /// The new-side start line of a "@@ -a,b +c,d @@" header; nil if unparseable.
    static func newStartLine(_ header: String) -> Int? {
        guard let plus = header.range(of: " +") else { return nil }
        let digits = header[plus.upperBound...].prefix { $0.isNumber }
        return Int(digits)
    }

    static func build(hunks: [CommandemDiff.Hunk], staged: Bool,
                      linkable: Int, commentable: Bool = false,
                      comments: [DiffLineComment] = []) -> NSAttributedString {
        let out = NSMutableAttributedString()
        for (i, h) in hunks.enumerated() {
            let contextStart = out.length
            // Header: file path + summary + action links.
            let head = NSMutableAttributedString()
            head.append(NSAttributedString(
                string: "\(h.filePath)  \(h.summary)  \(h.header)\n",
                attributes: [.font: chromeFont, .foregroundColor: NSColor.secondaryLabelColor]))
            if i < linkable {
                let stage = NSMutableAttributedString(
                    string: staged ? "[Unstage hunk]" : "[Stage hunk]",
                    attributes: [.font: chromeFont,
                                 .link: linkURL(action: "stage", index: i),
                                 .foregroundColor: NSColor.linkColor])
                head.append(stage)
                if !staged {
                    head.append(NSAttributedString(string: "  ", attributes: [.font: chromeFont]))
                    head.append(NSAttributedString(
                        string: "[Discard]",
                        attributes: [.font: chromeFont,
                                     .link: linkURL(action: "discard", index: i),
                                     .foregroundColor: NSColor.systemRed]))
                }
                head.append(NSAttributedString(string: "\n"))
            }
            out.append(head)
            // Body lines, colored per prefix, char-capped per line.
            var newLine = commentable ? newStartLine(h.header) : nil
            for line in h.body.split(separator: "\n", omittingEmptySubsequences: false) {
                let text = line.count > DiffText.maxLineChars
                    ? String(line.prefix(DiffText.maxLineChars)) + "\u{2026}"
                    : String(line)
                var attrs: [NSAttributedString.Key: Any] = [.font: bodyFont, .foregroundColor: lineColor(line)]
                // Added and context lines stand on a new-side line number; a
                // removed line (or the "\ No newline" marker) cannot be
                // commented because the worktree no longer holds it.
                var here: Int?
                if let n = newLine, line.hasPrefix("+") || line.hasPrefix(" ") {
                    here = n
                    attrs[commentAnchorAttribute] = DiffCommentAnchor(
                        file: h.filePath, line: n, text: String(line.dropFirst()))
                    newLine = n + 1
                }
                out.append(NSAttributedString(string: text + "\n", attributes: attrs))
                if let n = here {
                    for c in comments where c.file == h.filePath && c.line == n {
                        out.append(NSAttributedString(
                            string: DiffLineCommentStore.inlineLine(c) + "\n",
                            attributes: [.font: chromeFont,
                                         .foregroundColor: c.isOutdated ? NSColor.systemOrange : NSColor.systemYellow]))
                    }
                }
            }
            if i < linkable {
                out.addAttribute(hunkContextAttribute, value: HunkContextTarget(index: i, staged: staged),
                                 range: NSRange(location: contextStart, length: out.length - contextStart))
            }
            out.append(NSAttributedString(string: "\n", attributes: [.font: NSFont.systemFont(ofSize: 4)]))
        }
        return out
    }

    /// Stable content key so the representable rebuilds storage only when
    /// the hunk set actually changes.
    static func docKey(hunks: [CommandemDiff.Hunk], staged: Bool) -> Int {
        var h = Hasher()
        h.combine(hunks.count)
        h.combine(staged)
        for hk in hunks {
            h.combine(hk.filePath)
            h.combine(hk.header)
            h.combine(hk.body.count)
        }
        return h.finalize()
    }
}

struct DiffDocView: NSViewRepresentable {
    @Environment(\.renderContext) private var renderContext
    let hunks: [CommandemDiff.Hunk]
    let staged: Bool
    /// How many leading hunks get action links (the raw-hunk count; a
    /// display hunk with no raw counterpart can't be staged).
    let linkable: Int
    let onStage: (Int) -> Void
    let onDiscard: (Int) -> Void

    final class Coordinator: NSObject, NSTextViewDelegate {
        var key: Int = 0
        var heights: [CGFloat: CGFloat] = [:]
        var onStage: (Int) -> Void = { _ in }
        var onDiscard: (Int) -> Void = { _ in }

        func textView(_ textView: NSTextView, clickedOnLink link: Any,
                      at charIndex: Int) -> Bool {
            // A String-typed link is converted, and one that is no URL at all is
            // taken (true) so AppKit never opens it.
            guard let url = LinkOpen.clickedURL(link) else { return true }
            // Anything that is not a Stage/Discard action goes through
            // LinkOpen's one decision, never AppKit's default open. A link it
            // does not open says why.
            guard let hit = DiffDoc.parseLink(url) else { return LinkOpen.routeClickOrExplain(url) }
            switch hit.action {
            case "stage": onStage(hit.index)
            case "discard": onDiscard(hit.index)
            default: return LinkOpen.routeClickOrExplain(url)
            }
            return true
        }
    }
    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> NSTextView {
        let storage = NSTextStorage()
        let layout = NSLayoutManager()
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
        tv.delegate = context.coordinator
        tv.linkTextAttributes = [
            .underlineStyle: NSUnderlineStyle.single.rawValue,
            .cursor: NSCursor.pointingHand,
        ]
        return tv
    }

    func updateNSView(_ tv: NSTextView, context: Context) {
        let _ = RenderWatch.tick("DiffDoc", context: renderContext)
        context.coordinator.onStage = onStage
        context.coordinator.onDiscard = onDiscard
        let key = DiffDoc.docKey(hunks: hunks, staged: staged)
        guard context.coordinator.key != key else { return }
        context.coordinator.key = key
        context.coordinator.heights = [:]
        tv.textStorage?.setAttributedString(
            DiffDoc.build(hunks: hunks, staged: staged, linkable: linkable))
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView tv: NSTextView,
                      context: Context) -> CGSize? {
        let layout = RenderWatch.beginLayout(renderContext)
        defer { RenderWatch.endLayout(layout) }
        RenderWatch.LayoutPassBeacon.tick()
        guard let w = proposal.width, w > 0, w.isFinite else { return nil }
        if let h = context.coordinator.heights[w] { return CGSize(width: w, height: h) }
        guard let container = tv.textContainer, let lm = tv.layoutManager else { return nil }
        container.size = NSSize(width: w, height: CGFloat.greatestFiniteMagnitude)
        lm.ensureLayout(for: container)
        let h = ceil(lm.usedRect(for: container).height)
        context.coordinator.heights[w] = h
        return CGSize(width: w, height: h)
    }
}
