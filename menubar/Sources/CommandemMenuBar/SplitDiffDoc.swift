import AppKit
import SwiftUI

/// The split diff's two columns as AppKit documents.
///
/// WHY THIS EXISTS, with the number that forced it. The split view already
/// stopped being a row grid -- each side is ONE string, not ~800 layout nodes.
/// But it stayed a SwiftUI `Text`, and a SwiftUI `Text` does not virtualize:
/// it typesets every line it holds to answer ANY size question. Measured
/// (SplitPanelWidthProbeTests, 400 rows = the shipped `maxRows`):
///
///     50 rows   5,061us
///     400 rows 207,676us     -- 41x, i.e. ~520us per line, every pass
///
/// Two panels is ~420ms per layout pass, which is wedge territory on its own.
/// Pinning the width does NOT help (measured: 1.0x) -- the cost is not
/// discovering the width, it is that the whole column must be typeset before
/// the view can report a height. There is no arrangement of frames that makes
/// a SwiftUI Text stop doing that.
///
/// So the columns become NSTextViews, which lay out lazily inside their own
/// scroll view and never participate in SwiftUI's size negotiation at all --
/// the same move that took the chat transcript from 229x to flat, and the
/// unified diff before it. THE RULE: a scrolled region renders as a document,
/// never as a stack of composed rows -- and a 400-line SwiftUI Text is a
/// composed row stack wearing a trench coat.
///
/// Split mode is NOT the default (unified is), which is exactly why this went
/// unnoticed: it is reachable in one Picker click and was never soaked. An
/// unreachable mode is an ungated one, the recurring lesson in this file.
///
/// ALIGNMENT is preserved by construction, as before: `columnText` emits
/// exactly one text line per row on both sides with one font throughout, and
/// neither view wraps -- so row N is line N in both columns, and syncing the
/// vertical scroll origin keeps them together.
struct SplitDiffDocView: NSViewRepresentable {
    @Environment(\.renderContext) private var renderContext
    let rows: [SplitDiffRow]

    /// One side's column as an AppKit attributed string.
    ///
    /// Built with NSColor directly, NOT by converting the SwiftUI
    /// `columnText` AttributedString: `NSAttributedString(AttributedString)`
    /// silently DROPS `foregroundColor`, because that attribute lives in
    /// SwiftUI's attribute scope and AppKit does not understand it. The first
    /// render of this view was uniformly grey for exactly that reason -- a
    /// silent-drop bug a type checker cannot catch, and the same reason
    /// DiffDoc builds its document with NSColor too. The palette mirrors
    /// DiffDoc.lineColor so both diff modes color identically, using dynamic
    /// system colors so they stay theme-safe at draw time.
    static func columnDoc(rows: [SplitDiffRow], side: SplitDiffView.Side) -> NSAttributedString {
        let body = NSFont.monospacedSystemFont(ofSize: NSFont.systemFontSize, weight: .regular)
        let out = NSMutableAttributedString()
        for (i, row) in rows.enumerated() {
            let cell = side == .left ? row.left : row.right
            let num = cell.lineNumber.map { String($0) } ?? ""
            out.append(NSAttributedString(
                string: num.padding(toLength: 5, withPad: " ", startingAt: 0) + " ",
                attributes: [.font: body, .foregroundColor: NSColor.tertiaryLabelColor]))
            var text = cell.text
            if text.count > DiffText.maxLineChars {
                text = String(text.prefix(DiffText.maxLineChars)) + "\u{2026}"
            }
            out.append(NSAttributedString(
                string: text.isEmpty ? " " : text,
                attributes: [.font: body, .foregroundColor: cellColor(cell.kind)]))
            if i < rows.count - 1 {
                out.append(NSAttributedString(string: "\n", attributes: [.font: body]))
            }
        }
        return out
    }

    static func cellColor(_ kind: SplitDiffCell.Kind) -> NSColor {
        switch kind {
        case .removed: return .systemRed
        case .added:   return .systemGreen
        case .header:  return .systemTeal
        case .context: return .labelColor
        case .blank:   return .tertiaryLabelColor
        }
    }

    final class Coordinator: NSObject {
        var key: Int = 0
        var syncing = false
        weak var leftScroll: NSScrollView?
        weak var rightScroll: NSScrollView?

        /// Mirror one side's vertical origin onto the other.
        ///
        /// The re-entrancy guard is load-bearing: each scroll view's own
        /// notification fires when we set its origin, so an unguarded pair
        /// ping-pongs until the stack gives out.
        @objc func boundsChanged(_ note: Notification) {
            guard !syncing,
                  let clip = note.object as? NSClipView,
                  let from = clip.enclosingScrollView,
                  let to = (from === leftScroll ? rightScroll : leftScroll)
            else { return }
            syncing = true
            defer { syncing = false }
            let y = clip.bounds.origin.y
            var target = to.contentView.bounds.origin
            guard abs(target.y - y) > 0.5 else { return }
            target.y = y
            to.contentView.setBoundsOrigin(target)
            to.reflectScrolledClipView(to.contentView)
        }
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    /// One column: a no-wrap, horizontally scrollable text document.
    private func makeColumn(_ coord: Coordinator) -> NSScrollView {
        let scroll = NSScrollView()
        scroll.hasVerticalScroller = true
        scroll.hasHorizontalScroller = true
        scroll.autohidesScrollers = true
        scroll.drawsBackground = false

        let storage = NSTextStorage()
        let layout = NSLayoutManager()
        // NO-WRAP: an unbounded container width is what keeps one row on one
        // line. A wrapped line would shift every row below it out of step with
        // the other column (caught once by a snapshot render).
        let container = NSTextContainer(size: NSSize(width: CGFloat.greatestFiniteMagnitude,
                                                    height: CGFloat.greatestFiniteMagnitude))
        container.widthTracksTextView = false
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)

        let tv = NSTextView(frame: .zero, textContainer: container)
        tv.isEditable = false
        tv.isSelectable = true
        tv.drawsBackground = false
        tv.textContainerInset = NSSize(width: 4, height: 2)
        tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = true
        tv.autoresizingMask = []
        tv.minSize = NSSize(width: 0, height: 0)
        tv.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude,
                            height: CGFloat.greatestFiniteMagnitude)
        scroll.documentView = tv

        scroll.contentView.postsBoundsChangedNotifications = true
        NotificationCenter.default.addObserver(
            coord, selector: #selector(Coordinator.boundsChanged(_:)),
            name: NSView.boundsDidChangeNotification, object: scroll.contentView)
        return scroll
    }

    /// The two columns and their divider, laid out by hand.
    ///
    /// NOT Auto Layout. SwiftUI drives a representable by SETTING ITS FRAME,
    /// and nothing in that path guarantees a constraint pass runs on the
    /// subviews -- which is exactly what happened: with constraints the
    /// columns resolved to zero and the 10b snapshot rendered correct headers
    /// above two empty panes with stranded scrollbars. Frame math in
    /// `layout()` is deterministic, runs wherever the view is hosted (live
    /// window or off-screen snapshot alike), and is trivial for three views in
    /// a row.
    final class SplitColumnsView: NSView {
        let left = NSView(), divider = NSBox(), right = NSView()
        var columns: (NSScrollView, NSScrollView)?

        override func layout() {
            super.layout()
            guard let (l, r) = columns else { return }
            let w = bounds.width, h = bounds.height
            let dividerWidth: CGFloat = 1
            let col = max(0, (w - dividerWidth) / 2)
            l.frame = NSRect(x: 0, y: 0, width: col, height: h)
            divider.frame = NSRect(x: col, y: 0, width: dividerWidth, height: h)
            r.frame = NSRect(x: col + dividerWidth, y: 0, width: w - col - dividerWidth, height: h)
        }
    }

    func makeNSView(context: Context) -> SplitColumnsView {
        let coord = context.coordinator
        let l = makeColumn(coord), r = makeColumn(coord)
        coord.leftScroll = l
        coord.rightScroll = r

        let container = SplitColumnsView()
        container.divider.boxType = .separator
        for v in [l, container.divider, r] {
            v.translatesAutoresizingMaskIntoConstraints = true
            container.addSubview(v)
        }
        container.columns = (l, r)
        return container
    }

    /// Take the width SwiftUI offers.
    ///
    /// Without this the representable falls back to its intrinsic size, and a
    /// container of scroll views has none -- so it collapsed to near-zero and
    /// clipped every line regardless of the `.frame(maxWidth: .infinity)` on
    /// the SwiftUI side. Accepting the proposal is the whole contract here:
    /// the columns scroll internally, so any offered size is workable and the
    /// view never needs to measure its content to answer.
    func sizeThatFits(_ proposal: ProposedViewSize, nsView: SplitColumnsView,
                      context: Context) -> CGSize? {
        CGSize(width: proposal.width ?? 600, height: proposal.height ?? 300)
    }

    func updateNSView(_ view: SplitColumnsView, context: Context) {
        let _ = RenderWatch.tick("SplitDiffDoc", context: renderContext)
        let coord = context.coordinator
        var h = Hasher()
        for r in rows { h.combine(r.left.text); h.combine(r.right.text) }
        h.combine(rows.count)
        let key = h.finalize()
        guard coord.key != key else { return }
        coord.key = key

        for (scroll, side) in [(coord.leftScroll, SplitDiffView.Side.left), (coord.rightScroll, SplitDiffView.Side.right)] {
            guard let tv = scroll?.documentView as? NSTextView else { continue }
            tv.textStorage?.setAttributedString(Self.columnDoc(rows: rows, side: side))
            // Size the document to its own content. sizeToFit is the call
            // AppKit provides for exactly this; hand-computing a frame from
            // usedRect produced a correctly-sized but INVISIBLE text view
            // (empty columns in the 10b snapshot), because the frame origin
            // and the resizable flags have to agree and sizeToFit is what
            // reconciles them.
            tv.sizeToFit()
        }
        // Mark, do not FORCE.
        //
        // `updateNSView` runs inside SwiftUI's update pass, and forcing
        // `layoutSubtreeIfNeeded()` there drives an AppKit layout that walks
        // `_informContainerThatSubviewsNeedUpdateConstraints` up to the
        // NSWindow. If the window is already inside its constraint-update
        // pass, that posts a needs-update-constraints request DURING one and
        // AppKit raises -- which `NSApplication _crashOnException:` turns into
        // a hard crash, not a logged complaint. Exactly the shape of the
        // 2026-08-21 04:04 report.
        //
        // Marking is sufficient in a real window: the next layout pass calls
        // our `layout()`, which is where the column frames are computed. The
        // one case that genuinely needs a synchronous pass is an OFF-SCREEN
        // host (the snapshot harness), which never runs a layout cycle of its
        // own -- and there is no window there to be mid-pass, so forcing is
        // safe precisely where it is needed.
        view.needsLayout = true
        if view.window == nil { view.layoutSubtreeIfNeeded() }
    }

    static func dismantleNSView(_ view: SplitColumnsView, coordinator: Coordinator) {
        NotificationCenter.default.removeObserver(coordinator)
    }
}
