import AppKit
import SwiftUI

// A REUSABLE decorated document: any AttributedString rendered by one
// NSTextView, with rounded pills and progress bars painted behind tagged
// ranges, and link runs for per-item actions.
//
// WHY THIS EXISTS AS ITS OWN TYPE (2026-08-19). The chat transcript proved the
// pattern twice over: a scrolled region renders as ONE document (229x cheaper
// than composed rows), and decoration is an ATTRIBUTE drawn at paint time, so
// richness costs nothing the layout engine can turn into a wedge. The roadmap
// is the next surface that needs exactly that -- it is the pane whose MOUNT was
// the confirmed cause of the launch freeze, so it cannot go back to composed
// rows, and it is also the pane the owner most wants to look good. This type is
// the seam that lets any surface have both.

/// A rounded status pill drawn behind a range.
final class PillDecoration: NSObject {
    let fill: NSColor
    init(fill: NSColor) { self.fill = fill }
}

/// A horizontal progress bar drawn behind a (usually blank) range.
final class BarDecoration: NSObject {
    let fraction: CGFloat
    let tint: NSColor
    init(fraction: CGFloat, tint: NSColor) {
        self.fraction = max(0, min(1, fraction)); self.tint = tint
    }
}

extension NSColor {
    /// `base` at `alpha`, resolved when it is DRAWN, against the drawing view's appearance.
    ///
    /// `NSColor.textBackgroundColor.withAlphaComponent(_:)` resolves the dynamic system color
    /// against the appearance current at the moment of the call and freezes the result. Documents
    /// are assembled outside any drawing pass, under the process (system) appearance, so on a Light
    /// system the card fills of a dark-themed window froze to white (Mission m-10ee9e67: the Plan
    /// mission list drew grey). This keeps the color dynamic: the provider runs at draw time with
    /// the appearance AppKit is drawing under, and only then applies the alpha. Nothing blocks.
    static func adaptive(_ base: NSColor, alpha: CGFloat) -> NSColor {
        NSColor(name: nil) { appearance in
            var resolved = base
            appearance.performAsCurrentDrawingAppearance { resolved = base.usingColorSpace(.deviceRGB) ?? base }
            return resolved.withAlphaComponent(alpha)
        }
    }
}

/// A CARD: a rounded, filled panel drawn behind a whole mission or campaign.
///
/// This is what makes a document look like a designed list rather than a text
/// dump, and it costs nothing to lay out -- exactly the chat transcript's
/// message bubbles, which are also just rounded rects painted behind a range.
/// The owner's read of the stripped glance ("amateurish") was about missing
/// CARDS and hierarchy, not about missing views, and cards are drawable.
final class CardDecoration: NSObject {
    let fill: NSColor
    let stroke: NSColor?
    /// A colour stripe down the leading edge, for status at a glance.
    let edge: NSColor?
    init(fill: NSColor, stroke: NSColor? = nil, edge: NSColor? = nil) {
        self.fill = fill; self.stroke = stroke; self.edge = edge
    }
}

enum DocDecor {
    static let pillAttr = NSAttributedString.Key("commandemPill")
    static let barAttr = NSAttributedString.Key("commandemBar")
    static let cardAttr = NSAttributedString.Key("commandemCard")
    /// Tags a card's full range with the caller's own item index (an Int --
    /// a Mission or Campaign array offset, whichever this document holds),
    /// so a right-click anywhere in that card can look up which item it
    /// landed on (DecoratedDocInlineView's contextMenuAttr/contextMenuItems).
    /// One shared key is safe across document TYPES because each document
    /// instance (editorDoc vs campaignsDoc) only ever holds one kind of item.
    /// Marks a run the viewer scrolls into view once (the Mission window's task).
    static let revealAttr = NSAttributedString.Key("commandemReveal")
    static let itemIndexAttr = NSAttributedString.Key("commandemItemIndex")

    /// Tag `text` as a pill and return it -- the builders' convenience.
    static func pill(_ text: String, fill: NSColor, textColor: NSColor,
                     size: CGFloat = 9) -> NSAttributedString {
        NSAttributedString(string: text, attributes: [
            .font: NSFont.systemFont(ofSize: size, weight: .semibold),
            .foregroundColor: textColor,
            pillAttr: PillDecoration(fill: fill),
        ])
    }

    // An inline SF Symbol (NSTextAttachment) was tried here for the pin mark
    // (docs/design-roadmap-pin-sort.md, coordinator review round 1:
    // `pin.fill`, never an emoji) and REMOVED after convicting a real AppKit
    // layout bug, not merely a style preference (coordinator review round
    // 2, 2026-10-22). Evidence: COMMANDEM_DEBUG_DOCHEIGHT=1 against a real
    // `make snapshots` run logged the editor.head document (containing this
    // attachment) measured TWICE on the SAME (NSLayoutManager,
    // NSTextContainer) pair during one SwiftUI width-negotiation pass --
    // correctly at w=532 (h=162) and then, after an UNRELATED sibling
    // DecoratedDocInlineView (the campaigns document, which ALSO carried a
    // pin.fill attachment) ran its own layout pass in between, incorrectly
    // at w=515 (h=12 -- `usedRect` reporting ZERO laid-out glyphs for a
    // non-empty document). DecoratedDocInlineView's per-width `heights`
    // cache then PERSISTED that wrong zero answer, so SwiftUI allocated
    // almost no vertical space for the Missions document and the following
    // "Done" section was drawn on top of it (v2-21q). The formula itself is
    // innocent (DocHeightTests' own suite, plus an isolated single-shot
    // measurement of this exact pinned-mission content, both proved
    // correct); a SYNTHETIC two-document interleave in a unit test did not
    // reproduce it either, which is consistent with a live-NSTextView /
    // real-window-hierarchy TextKit quirk specific to attachments, not a
    // bug in this file's own code the unit layer can see. This is exactly
    // the risk TrustGlyph.character's own doc comment already named
    // ("SF Symbols cannot appear inside an AttributedString") -- the
    // pin mark now follows that same established, measured-safe pattern
    // instead (see RoadmapView's pinGlyph character below). Removed rather
    // than kept-with-a-warning: it had no other caller, and a known-unsafe
    // helper left in place is a future footgun, not a convenience.

    /// A blank run that paints as a progress bar. Uses figure-space glyphs so
    /// the bar has width without carrying visible text.
    static func bar(_ fraction: CGFloat, tint: NSColor, width: Int = 22) -> NSAttributedString {
        NSAttributedString(string: String(repeating: "\u{2007}", count: width), attributes: [
            .font: NSFont.systemFont(ofSize: 9),
            .foregroundColor: NSColor.clear,
            barAttr: BarDecoration(fraction: fraction, tint: tint),
        ])
    }

    /// How far card CONTENT sits in from the container edge.
    ///
    /// The draw pass paints a card from the full-width line fragments and
    /// strokes its border 2pt in; a line-start pill's capsule reaches 5pt
    /// LEFT of its text, and with lineFragmentPadding at 0 the content datum
    /// is the container edge itself -- so a flush title's capsule landed at
    /// -5, seven points OUTSIDE the border, through the rounded corner
    /// (owner screenshot, 2026-09-05). 8 gives the capsule room inside the
    /// panel: 8 - 5 = 3 > the border's 2.
    static let cardContentIndent: CGFloat = 8

    /// The card's drawn box from its two unions: WIDTH from the line
    /// fragments, HEIGHT from the used rects. Pure + shared with the geometry
    /// test (CardOverlapTests) so the no-overlap contract is asserted against
    /// the REAL formula rather than a copy that can silently drift.
    static func cardBox(frags: NSRect, used: NSRect) -> NSRect? {
        guard frags.width > 1, used.height > 1 else { return nil }
        return NSRect(x: frags.minX, y: used.minY,
                      width: frags.width, height: used.height)
    }

    /// The stroked path for a card, kept inside TextKit's drawable top edge.
    ///
    /// `drawBackground` is clipped to the glyph damage rectangle. The old
    /// `box.insetBy(dx: 2, dy: -1)` put the top of a 1pt stroke 1.5pt ABOVE
    /// that rectangle, so AppKit clipped the horizontal top border while the
    /// side and bottom survived. Every Roadmap card consequently looked like
    /// an open-top table cell. Keep the stroke's top half exactly on the
    /// damage boundary; retaining the small bottom outset preserves the
    /// breathing room the cards already had.
    static func cardDrawBox(_ box: NSRect) -> NSRect {
        NSRect(x: box.minX + 2, y: box.minY + 0.5,
               width: max(0, box.width - 4), height: max(0, box.height + 0.5))
    }

    /// Apply a card over `range` AND indent its content inside the panel.
    ///
    /// Indenting is the fix, not clamping the draw: a clamped capsule would
    /// clip against its own first glyph. Applied PER PARAGRAPH, reading the
    /// style at each paragraph's first character -- a paragraph takes its
    /// style from its first character (the TextKit fact the glance's wrapped
    /// titles taught), so a per-RUN bump would let an unstyled pill run
    /// reset its whole line to defaults.
    static func applyCard(_ out: NSMutableAttributedString, _ deco: CardDecoration,
                          range: NSRange) {
        out.addAttribute(cardAttr, value: deco, range: range)
        let str = out.string as NSString
        var loc = range.location
        let end = NSMaxRange(range)
        while loc < end && loc < str.length {
            let para = str.paragraphRange(for: NSRange(location: loc, length: 0))
            let base = (out.attribute(.paragraphStyle, at: para.location, effectiveRange: nil)
                        as? NSParagraphStyle) ?? .default
            let ps = base.mutableCopy() as! NSMutableParagraphStyle
            ps.firstLineHeadIndent += cardContentIndent
            ps.headIndent += cardContentIndent
            ps.tailIndent = -cardContentIndent
            out.addAttribute(.paragraphStyle, value: ps,
                             range: NSIntersectionRange(para, range))
            if NSMaxRange(para) <= loc { break }
            loc = NSMaxRange(para)
        }
    }
}

/// The layout manager that paints pills and bars. Same contract as the chat's:
/// drawBackground runs during DRAWING over the damaged range, never during
/// layout, so none of this can cost a re-measure.
/// Expand an attribute run to its FULL extent in the storage.
///
/// THE ARTIFACT THIS FIXES (owner screenshots, 2026-08-21: a roadmap phase
/// card whose border stopped partway down while its note kept going, and a
/// stray rounded block beside a chat bubble).
///
/// `drawBackground(forGlyphRange:)` is called PER DRAW BATCH -- TextKit splits
/// a document into chunks and asks for each -- and `enumerateAttribute(in:)`
/// returns ranges CLIPPED TO THE RANGE YOU PASS. So a decoration spanning a
/// batch boundary was drawn twice, each time over a partial rect: one card
/// ending mid-phase, one orphan block. It only shows on decorations tall
/// enough to straddle a batch, which is why long notes and long messages
/// produced it and short ones never did.
///
/// Expanding to the attribute's own longest effective range makes the drawn
/// rect the WHOLE decoration regardless of which slice we were asked to
/// paint. Drawing the same card twice is harmless (identical rect, opaque
/// fill); drawing half of it is not.
func fullAttributeRange(_ ts: NSTextStorage, _ key: NSAttributedString.Key,
                        _ clipped: NSRange) -> NSRange {
    guard clipped.location < ts.length else { return clipped }
    var full = NSRange(location: 0, length: 0)
    _ = ts.attribute(key, at: clipped.location,
                     longestEffectiveRange: &full,
                     in: NSRange(location: 0, length: ts.length))
    return full.length > 0 ? full : clipped
}

final class DecoratedLayoutManager: NSLayoutManager {
    override func drawBackground(forGlyphRange glyphsToShow: NSRange, at origin: NSPoint) {
        if let ts = textStorage, let tc = textContainers.first {
            let chars = characterRange(forGlyphRange: glyphsToShow, actualGlyphRange: nil)

            // Cards paint FIRST -- pills, bars and text sit on top of them.
            ts.enumerateAttribute(DocDecor.cardAttr, in: chars) { value, clipped, _ in
                guard let deco = value as? CardDecoration else { return }
                let range = fullAttributeRange(ts, DocDecor.cardAttr, clipped)
                // A card spans MULTIPLE lines (title + its tasks), so the tight
                // per-line rects are unioned into one panel rather than drawn
                // per line, which would look like stacked stripes.
                guard let box = self.unionRect(range, tc, origin) else { return }
                let r = DocDecor.cardDrawBox(box)
                let path = NSBezierPath(roundedRect: r, xRadius: 6, yRadius: 6)
                deco.fill.setFill(); path.fill()
                if let stroke = deco.stroke {
                    stroke.setStroke(); path.lineWidth = 1; path.stroke()
                }
                if let edge = deco.edge {
                    let stripe = NSRect(x: r.minX, y: r.minY + 2, width: 2.5, height: r.height - 4)
                    edge.setFill()
                    NSBezierPath(roundedRect: stripe, xRadius: 1.25, yRadius: 1.25).fill()
                }
            }

            ts.enumerateAttribute(DocDecor.pillAttr, in: chars) { value, range, _ in
                guard let deco = value as? PillDecoration,
                      let box = self.rect(range, tc, origin, dx: -5, dy: 0) else { return }
                // HUG THE TEXT, not the line.
                //
                // The enclosing rect is a LINE rect, and its height includes
                // whatever paragraph spacing the line carries. Once cards added
                // spacing to these lines, drawing the pill at line height (and
                // then expanding it) turned every capsule into a tall filled
                // box -- the owner's "rectangular boxes that were circular
                // before". A pill's height is a property of its TYPE, so take
                // it from the font and centre it in the line.
                let font = (ts.attribute(.font, at: range.location, effectiveRange: nil)
                            as? NSFont) ?? NSFont.systemFont(ofSize: 9)
                let textHeight = ceil(font.ascender - font.descender)
                let h = min(box.height, textHeight + 3)
                let r = NSRect(x: box.minX, y: box.midY - h / 2, width: box.width, height: h)
                deco.fill.setFill()
                NSBezierPath(roundedRect: r, xRadius: h / 2, yRadius: h / 2).fill()
            }

            ts.enumerateAttribute(DocDecor.barAttr, in: chars) { value, range, _ in
                guard let deco = value as? BarDecoration,
                      let r = self.rect(range, tc, origin, dx: 0, dy: -1) else { return }
                let track = NSRect(x: r.minX, y: r.midY - 2.5, width: r.width, height: 5)
                NSColor.secondaryLabelColor.withAlphaComponent(0.22).setFill()
                NSBezierPath(roundedRect: track, xRadius: 2.5, yRadius: 2.5).fill()
                guard deco.fraction > 0 else { return }
                let filled = NSRect(x: track.minX, y: track.minY,
                                    width: max(5, track.width * deco.fraction), height: track.height)
                deco.tint.setFill()
                NSBezierPath(roundedRect: filled, xRadius: 2.5, yRadius: 2.5).fill()
            }
        }
        super.drawBackground(forGlyphRange: glyphsToShow, at: origin)
    }

    /// Tight extent, per line.
    ///
    /// NOT boundingRect (returns full-width LINE FRAGMENTS for a multi-line
    /// range) and NOT the union of usedRects either (a fragment's used rect
    /// covers the WHOLE line, so a pill behind three words painted behind the
    /// entire row -- caught in the render). enumerateEnclosingRects is the API
    /// that answers exactly this: tight rects, per line, for a glyph range.
    private func rect(_ charRange: NSRange, _ tc: NSTextContainer, _ origin: NSPoint,
                      dx: CGFloat, dy: CGFloat) -> NSRect? {
        let glyphs = glyphRange(forCharacterRange: charRange, actualCharacterRange: nil)
        guard glyphs.length > 0 else { return nil }
        var union = NSRect.zero
        enumerateEnclosingRects(forGlyphRange: glyphs,
                                withinSelectedGlyphRange: NSRange(location: NSNotFound, length: 0),
                                in: tc) { r, _ in
            union = union.isEmpty ? r : union.union(r)
        }
        guard union.width > 1, union.height > 1 else { return nil }
        return union.offsetBy(dx: origin.x, dy: origin.y).insetBy(dx: dx, dy: dy)
    }

    /// A card's panel: the FULL-WIDTH union across every line of the range.
    ///
    /// Deliberately not the tight per-line rects `rect` returns. A card spans a
    /// title plus its tasks, and tight rects would paint a ragged stripe per
    /// line instead of one panel -- the same rect-choice mistake this codebase
    /// has now made three times in the other direction (boundingRect's
    /// full-width fragments where tight was wanted). Here full width IS wanted,
    /// so the line fragments are the right source.
    fileprivate func unionRect(_ charRange: NSRange, _ tc: NSTextContainer,
                               _ origin: NSPoint) -> NSRect? {
        let glyphs = glyphRange(forCharacterRange: charRange, actualCharacterRange: nil)
        guard glyphs.length > 0 else { return nil }
        // WIDTH from the LINE FRAGMENT rects, HEIGHT from the USED rects.
        //
        // Fragments span the container, so taking width from them keeps every
        // card the same width and stacked as a column (used rects hug the text,
        // which drew campaign cards narrow and mission cards ragged -- visibly
        // wrong the moment it rendered).
        //
        // But a fragment rect INCLUDES the paragraph's spacing (both
        // paragraphSpacing and paragraphSpacingBefore land inside the fragment),
        // so a fragment-derived HEIGHT painted each card down into the gap that
        // separates it from the next one -- and the draw pass then outset it a
        // further 1pt top and bottom. Consecutive cards ate the 7pt separator
        // line and visibly COLLIDED (owner: "there's still overlapping in the
        // roadmap"). Used rects hug the glyphs and carry no paragraph spacing,
        // so a used-derived height cannot reach into the gap by construction --
        // the overlap class is closed rather than tuned away with a constant.
        var frags = NSRect.zero
        var used = NSRect.zero
        enumerateLineFragments(forGlyphRange: glyphs) { frag, usedRect, _, _, _ in
            frags = frags.isEmpty ? frag : frags.union(frag)
            used = used.isEmpty ? usedRect : used.union(usedRect)
        }
        guard let box = DocDecor.cardBox(frags: frags, used: used) else { return nil }
        return box.offsetBy(dx: origin.x, dy: origin.y)
    }
}

/// One scrolling decorated document. Read-only, selectable, link-driven.
struct DecoratedDocView: NSViewRepresentable {
    let text: NSAttributedString
    /// Called with a clicked link URL; return true if handled.
    var onLink: ((URL) -> Bool)?

    final class Coordinator: NSObject, NSTextViewDelegate {
        var key: Int = 0
        var onLink: ((URL) -> Bool)?
        func textView(_ textView: NSTextView, clickedOnLink link: Any, at charIndex: Int) -> Bool {
            // A String-typed link is converted, and one that is no URL at all is
            // taken (true) so AppKit never opens it.
            guard let url = LinkOpen.clickedURL(link) else { return true }
            if onLink?(url) == true { return true }
            // Not one of this document's own actions: LinkOpen's one decision,
            // never AppKit's default open. A link it does not open says why.
            return LinkOpen.routeClickOrExplain(url)
        }
    }
    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> NSScrollView {
        let storage = NSTextStorage()
        let layout = DecoratedLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        container.widthTracksTextView = true
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)

        let tv = NSTextView(frame: .zero, textContainer: container)
        tv.isEditable = false
        tv.isSelectable = true
        tv.drawsBackground = false
        tv.textContainerInset = NSSize(width: 12, height: 8)
        tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = false
        // maxSize defaults to the INITIAL frame (.zero here), which silently
        // caps growth and kills scrolling -- the chat renderer's own bug.
        tv.minSize = NSSize(width: 0, height: 0)
        tv.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude,
                            height: CGFloat.greatestFiniteMagnitude)
        tv.autoresizingMask = NSView.AutoresizingMask.width
        tv.delegate = context.coordinator
        tv.linkTextAttributes = [
            .foregroundColor: NSColor.secondaryLabelColor,
            .cursor: NSCursor.pointingHand,
        ]
        tv.selectedTextAttributes = [
            .backgroundColor: NSColor.controlAccentColor.withAlphaComponent(0.30),
        ]

        let scroll = NSScrollView()
        scroll.documentView = tv
        scroll.hasVerticalScroller = true
        scroll.drawsBackground = false
        scroll.autohidesScrollers = true
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        guard let tv = scroll.documentView as? NSTextView else { return }
        context.coordinator.onLink = onLink
        // IDENTITY, not a content hash.
        //
        // This was `text.string.hashValue ^ text.length`, which materialises
        // a String copy of the WHOLE document and hashes it with Unicode
        // normalisation -- on every representable update. The 2026-08-21
        // 14:35Z wedge sample put 115 samples in Character.hashValue /
        // _StringGutsSlice._normalizedHash under this exact line, i.e. the
        // staleness check cost more than the work it was avoiding.
        //
        // Every caller gets its document from DocMemo, which returns the SAME
        // instance while the content is unchanged, so pointer identity answers
        // the same question in O(1). A caller that builds a fresh string each
        // time simply rebuilds -- correct, just uncached, which is what it
        // would have got anyway.
        let key = ObjectIdentifier(text).hashValue ^ text.length
        guard context.coordinator.key != key else { return }
        context.coordinator.key = key
        tv.textStorage?.setAttributedString(text)
        // A builder can mark one run to bring into view (DocDecor.revealAttr).
        var reveal: NSRange?
        text.enumerateAttribute(DocDecor.revealAttr, in: NSRange(location: 0, length: text.length)) { v, r, stop in
            if v != nil { reveal = r; stop.pointee = true }
        }
        if let reveal { DispatchQueue.main.async { tv.scrollRangeToVisible(reveal) } }
    }
}

/// The INLINE decorated document: the same decorations and link runs, but no
/// scroll view -- it reports its content height so it flows inside an existing
/// ScrollView.
///
/// WHY BOTH EXIST. DecoratedDocView owns its scrolling and is right when the
/// document IS the pane (the glance). An editor is a form -- health card,
/// campaigns, missions, add fields -- with ONE outer scroller, and nesting a
/// second one inside it gives a clipped box with its own scrollbar (caught in
/// the render). This variant answers a height instead, from a per-width cache
/// over usedRect: the cheap sizeThatFits that made the settled transcript
/// immune to the wedge class.
struct DecoratedDocInlineView: NSViewRepresentable {
    let text: NSAttributedString
    var onLink: ((URL) -> Bool)?
    /// Per-item right-click menu (docs/design-roadmap-pin-sort.md, coordinator
    /// review): the custom attribute a builder tagged each card's range with
    /// (DocDecor.itemIndexAttr) and a provider that turns the tagged value
    /// (an Int item index) into (title, action) entries, prepended to
    /// AppKit's own default menu at the clicked location. nil when a
    /// document has no per-item menu to offer (every existing call site
    /// before this feature).
    var contextMenuAttr: NSAttributedString.Key? = nil
    /// Bounded presentation ownership; nil preserves ordinary document callers.
    var contextMenuScope: AnyHashable? = nil
    var contextMenuItems: ((Any) -> [(title: String, action: () -> Void)])? = nil

    final class Coordinator: NSObject, NSTextViewDelegate {
        var key: Int = 0
        var heights: [CGFloat: CGFloat] = [:]
        var onLink: ((URL) -> Bool)?
        var contextMenuAttr: NSAttributedString.Key?
        var contextMenuItems: ((Any) -> [(title: String, action: () -> Void)])?
        private var handlers: [DeferredMenu.MenuHandler] = []
        private var menuRevision = UUID()
        private var menuScope: AnyHashable?
        private var menuDocument: NSAttributedString?
        private var menuRetired = false

        func configureContextMenu(document: NSAttributedString, scope: AnyHashable?,
                                  attribute: NSAttributedString.Key?,
                                  items: ((Any) -> [(title: String, action: () -> Void)])?) {
            guard !menuRetired else { return }
            // Keep one reference to the existing immutable document, never a
            // content copy/hash. Ownership refresh precedes the layout early return.
            if menuDocument !== document || menuScope != scope || contextMenuAttr != attribute {
                menuRevision = UUID()
            }
            menuDocument = document
            menuScope = scope
            contextMenuAttr = attribute
            contextMenuItems = items
        }

        func retireContextMenu() {
            menuRetired = true
            menuRevision = UUID()
            menuScope = nil
            menuDocument = nil
            contextMenuAttr = nil
            contextMenuItems = nil
            handlers.removeAll()
        }

        func textView(_ textView: NSTextView, clickedOnLink link: Any, at charIndex: Int) -> Bool {
            // A String-typed link is converted, and one that is no URL at all is
            // taken (true) so AppKit never opens it.
            guard let url = LinkOpen.clickedURL(link) else { return true }
            if onLink?(url) == true { return true }
            // Not one of this document's own actions: LinkOpen's one decision,
            // never AppKit's default open. A link it does not open says why.
            return LinkOpen.routeClickOrExplain(url)
        }

        func textView(_ view: NSTextView, menu: NSMenu, for event: NSEvent, at charIndex: Int) -> NSMenu? {
            guard !menuRetired, let key = contextMenuAttr, let provider = contextMenuItems,
                  charIndex >= 0, charIndex < (view.textStorage?.length ?? 0),
                  let value = view.textStorage?.attribute(key, at: charIndex, effectiveRange: nil)
            else { return menu }
            let entries = provider(value)
            guard !entries.isEmpty else { return menu }
            let revision = menuRevision
            let scope = menuScope
            handlers.removeAll()
            if !menu.items.isEmpty { menu.insertItem(.separator(), at: 0) }
            for entry in entries.reversed() {
                let h = DeferredMenu.MenuHandler { [weak self, weak view] in
                    guard let self, let view, !self.menuRetired,
                          self.menuRevision == revision, self.menuScope == scope,
                          view.window != nil else { return }
                    entry.action()
                }
                handlers.append(h)
                let mi = NSMenuItem(title: entry.title, action: #selector(DeferredMenu.MenuHandler.fire),
                                    keyEquivalent: "")
                // Preserve a real retained target after later requests or
                // teardown. Its action-time guard, not weak-target loss, refuses.
                mi.representedObject = h
                mi.target = h
                menu.insertItem(mi, at: 0)
            }
            return menu
        }
    }
    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> NSTextView {
        let storage = NSTextStorage()
        let layout = DecoratedLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        container.widthTracksTextView = true
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        let tv = NSTextView(frame: .zero, textContainer: container)
        tv.isEditable = false
        tv.isSelectable = true
        tv.drawsBackground = false
        // Room for CARD decorations. A card is drawn from the line-fragment
        // rect and insets outward for its leading status stripe, so a
        // zero-inset container clipped the stripe and jammed the text against
        // it -- visible the moment campaigns became a document.
        //
        // THE TOP INSET IS NOT COSMETIC (owner, 2026-08-21: "the top row of
        // the first campaign is clipped... same for the first mission in list
        // view"). A card insets OUTWARD by 1pt and strokes 1pt centred on that
        // path, so it paints ~1.5pt above the first line fragment -- and the
        // first fragment starts at y=0, so with a 2pt inset the card's top
        // edge and stroke landed in the clip region. Only the FIRST card could
        // show it: every later one has the preceding paragraph's spacing to
        // bleed into. 6pt clears the inflation with room for the stroke.
        tv.textContainerInset = NSSize(width: 8, height: 6)
        tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = false
        tv.autoresizingMask = []
        tv.delegate = context.coordinator
        tv.linkTextAttributes = [
            .foregroundColor: NSColor.secondaryLabelColor,
            .cursor: NSCursor.pointingHand,
        ]
        tv.selectedTextAttributes = [
            .backgroundColor: NSColor.controlAccentColor.withAlphaComponent(0.30),
        ]
        #if DEBUG
        Self.makeCountForTesting += 1
        #endif
        return tv
    }

    #if DEBUG
    /// Probe knob: how many times a doc view was CONSTRUCTED (not updated).
    ///
    /// A representable that keeps its identity makes its NSView once and
    /// reuses the coordinator's height cache; one that loses identity rebuilds
    /// both every pass. A harness that reassigns rootView through AnyView can
    /// destroy identity and thereby measure a cost no user pays, so any arm
    /// quoting doc cost has to check this first.
    nonisolated(unsafe) static var makeCountForTesting = 0
    /// Height-cache hits and MISSES. A miss is a full TextKit layout of the
    /// whole document; a hit is a dictionary lookup. Which one dominates
    /// decides whether the fix is caching or something structural.
    nonisolated(unsafe) static var sizeHitsForTesting = 0
    nonisolated(unsafe) static var sizeMissesForTesting = 0
    #endif

    func updateNSView(_ tv: NSTextView, context: Context) {
        context.coordinator.onLink = onLink
        context.coordinator.configureContextMenu(document: text, scope: contextMenuScope,
                                                 attribute: contextMenuAttr, items: contextMenuItems)
        // IDENTITY, not a content hash.
        //
        // This was `text.string.hashValue ^ text.length`, which materialises
        // a String copy of the WHOLE document and hashes it with Unicode
        // normalisation -- on every representable update. The 2026-08-21
        // 14:35Z wedge sample put 115 samples in Character.hashValue /
        // _StringGutsSlice._normalizedHash under this exact line, i.e. the
        // staleness check cost more than the work it was avoiding.
        //
        // Every caller gets its document from DocMemo, which returns the SAME
        // instance while the content is unchanged, so pointer identity answers
        // the same question in O(1). A caller that builds a fresh string each
        // time simply rebuilds -- correct, just uncached, which is what it
        // would have got anyway.
        let key = ObjectIdentifier(text).hashValue ^ text.length
        guard context.coordinator.key != key else { return }
        context.coordinator.key = key
        context.coordinator.heights = [:]
        tv.textStorage?.setAttributedString(text)
    }

    static func dismantleNSView(_ tv: NSTextView, coordinator: Coordinator) {
        coordinator.retireContextMenu()
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView tv: NSTextView,
                      context: Context) -> CGSize? {
        guard let w = proposal.width, w > 0, w.isFinite else { return nil }
        if let h = context.coordinator.heights[w] {
            #if DEBUG
            Self.sizeHitsForTesting += 1
            #endif
            return CGSize(width: w, height: h)
        }
        #if DEBUG
        Self.sizeMissesForTesting += 1
        #endif
        guard let container = tv.textContainer, let lm = tv.layoutManager else { return nil }
        let h = Self.fittedHeight(lm, container, width: w, inset: tv.textContainerInset)
        context.coordinator.heights[w] = h
        return CGSize(width: w, height: h)
    }

    /// The height this document needs at `width`, INCLUDING the text view's
    /// container inset. Pure + static so the contract is testable
    /// (DocHeightTests) rather than only observable as a layout artifact.
    ///
    /// THE BUG THIS FIXES (owner, three reports; finally localized 2026-09-07
    /// from a screenshot showing open missions drawn ON TOP of the "Done (287)"
    /// header and its rows). makeNSView sets textContainerInset = (8, 6), and
    /// the old measurement ignored it in BOTH dimensions, each error
    /// UNDER-reporting the height:
    ///
    ///   1. It never added the vertical inset -- 6pt top + 6pt bottom = 12pt
    ///      the view occupies but did not report.
    ///   2. It laid out at the FULL proposed width while the view actually
    ///      renders at width - 2*inset.width (16pt narrower, since
    ///      widthTracksTextView subtracts the inset). Measuring wider means
    ///      measuring FEWER wrapped lines than really appear, so every card
    ///      whose text wraps one extra line adds unreported height.
    ///
    /// SwiftUI then laid the next sibling out at the under-reported height and
    /// the sections collided. Error 2 is the one that scales -- it grows with
    /// the number of wrapping paragraphs, which is why a long roadmap
    /// overlapped by many lines rather than by a fixed 12pt.
    static func fittedHeight(_ lm: NSLayoutManager, _ container: NSTextContainer,
                             width: CGFloat, inset: NSSize) -> CGFloat {
        container.size = NSSize(width: max(1, width - inset.width * 2),
                                height: .greatestFiniteMagnitude)
        lm.ensureLayout(for: container)
        return ceil(lm.usedRect(for: container).height) + inset.height * 2
    }
}

/// A one-entry-per-site memo for built documents.
///
/// The roadmap rebuilt its ENTIRE attributed string on every body evaluation:
/// editorDoc, campaignsDoc and glanceDoc were all called inline in the view.
/// Measured cost of that (2026-08-20 bisection): ~71us per mission per tick, so
/// ~13.5ms on a 190-mission roadmap, EVERY re-render -- scrolling included.
///
/// A roadmap is not chat. It changes when you edit it, a couple of times an
/// hour, and is otherwise fixed; paying to rebuild it continuously is pure
/// waste, and worse, it scales without bound as the roadmap grows. The chat
/// transcript solved exactly this with TranscriptDoc.docKey, which rebuilds
/// only when content changes; this is that pattern, generalised so any
/// document surface can use it.
///
/// Keys must cover everything that affects OUTPUT (content, ordering,
/// selection, style). A missed input shows up as a stale document, so build
/// keys from the same values the builder reads.
enum DocMemo {
    private static let lock = NSLock()
    private static var cache: [String: (key: Int, doc: NSAttributedString)] = [:]

    static func doc(_ site: String, key: Int,
                    build: () -> NSAttributedString) -> NSAttributedString {
        lock.lock()
        if let hit = cache[site], hit.key == key {
            lock.unlock()
            return hit.doc
        }
        lock.unlock()
        // Build OUTSIDE the lock: building is the expensive part, and holding
        // a lock across it would serialise unrelated surfaces.
        let doc = build()
        lock.lock()
        cache[site] = (key, doc)
        lock.unlock()
        return doc
    }

    /// The two-value variant, for builders that return a document plus a
    /// derived count (the done tail returns both).
    private static var pairCache: [String: (key: Int, value: (text: AttributedString, hidden: Int))] = [:]

    static func pair(_ site: String, key: Int,
                     build: () -> (text: AttributedString, hidden: Int))
        -> (text: AttributedString, hidden: Int) {
        lock.lock()
        if let hit = pairCache[site], hit.key == key {
            lock.unlock()
            return hit.value
        }
        lock.unlock()
        let v = build()
        lock.lock()
        pairCache[site] = (key, v)
        lock.unlock()
        return v
    }

    #if DEBUG
    static func resetForTesting() {
        lock.lock(); cache.removeAll(); pairCache.removeAll(); lock.unlock()
    }
    static func isCached(_ site: String, key: Int) -> Bool {
        lock.lock(); defer { lock.unlock() }
        return cache[site]?.key == key
    }
    #endif
}
