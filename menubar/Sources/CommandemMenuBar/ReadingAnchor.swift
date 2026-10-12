import AppKit

/// Mission 658 task 2 ("appearance rebuild moved the reader"): the fallback
/// transcript's settled region (`TranscriptDocView`, a single TextKit
/// document -- see the scrolled-region-as-document doctrine) renders every
/// older message through ONE NSTextView. An append only grows the document
/// strictly AFTER the reader's row, so `FallbackScrollConverge`'s
/// bottom-reassert mechanism never needed to touch a reader's EXISTING
/// position. A STYLE change (font size today; font design/density share the
/// same rebuild path) replaces every row's attributes -- including every row
/// ABOVE the reader -- so holding the SAME raw scroll offset after the
/// rebuild now points at different, earlier content.
///
/// Reproduced with scripts/verify-chat-autoscroll.sh
/// (COMMANDEM_AUTOSCROLL_RENDERERS=fallback COMMANDEM_AUTOSCROLL_TRACE_FOLLOW=1):
/// fallback-always-style-before origin=2520 bottom=5562, fallback-always-
/// style-after origin=2520 (BYTE-IDENTICAL) bottom=5742. The reader's
/// topmost visible row before the rebuild was message ...A9F1FC77 (minY
/// 2528); holding that same origin after the rebuild instead surfaced the
/// EARLIER message ...C99FA2D2 at the top (minY 2460) -- every row above the
/// reader grew taller, so the unmoved raw offset now looks further back in
/// the conversation. Evidence retained in /tmp/anchorfont-repro-evidence.
///
/// The fix: capture WHICH message sat at the top of the reader's viewport,
/// and how far below the viewport's top edge it sat, in the SAME tick the
/// rebuild is about to replace the text storage
/// (`TranscriptDocView.updateNSView`, before `setAttributedString` -- the one
/// place the OLD and NEW content are both reachable without a race: by the
/// time a `.onChange(of: fontSizeName)` on the SwiftUI side would fire, the
/// NSViewRepresentable update may already have overwritten the old text).
/// Afterward, re-drive the real NSScrollView's clip view so the SAME message
/// returns to the SAME offset, across `FallbackScrollConverge`'s own
/// bounded, time-spaced schedule -- the TextKit layout for the new font
/// needs a beat to settle through the rest of the SwiftUI layout pass,
/// exactly the reason that schedule exists for the bottom case.
enum ReadingAnchor {
    /// Captures the anchor from the CURRENT (pre-rebuild) geometry. Returns
    /// nil when nothing is realized in the viewport yet (first build, or a
    /// still-measuring region) -- there is nothing to preserve.
    static func capture(rows: [TranscriptReaderOracle.Row], scroll: NSScrollView) -> TranscriptReaderOracle.Anchor? {
        try? TranscriptReaderOracle.capture(rows, origin: scroll.contentView.bounds.minY,
                                            height: scroll.contentView.bounds.height)
    }

    /// Re-drives the clip view so `anchor`'s message returns to the same
    /// offset below the viewport's top edge, using the same
    /// `contentView.scroll(to:) + reflectScrolledClipView` pairing
    /// `FallbackScrollConverge.reassertPass` already uses for the bottom
    /// case. `rows` must be measured FRESH at call time (the caller
    /// re-measures between scheduled passes) rather than reused from the
    /// capture, since the rebuilt layout is what moved.
    @discardableResult
    static func restore(_ anchor: TranscriptReaderOracle.Anchor, rows: [TranscriptReaderOracle.Row],
                        scroll: NSScrollView) -> Bool {
        guard let row = rows.first(where: { $0.id == anchor.id }) else { return false }
        let clip = scroll.contentView
        let maxY = max(0, (scroll.documentView?.bounds.height ?? 0) - clip.bounds.height)
        let y = min(max(0, row.minY - anchor.offset), maxY)
        clip.scroll(to: NSPoint(x: clip.bounds.origin.x, y: y))
        scroll.reflectScrolledClipView(clip)
        return true
    }

    /// Schedules `restore` across `FallbackScrollConverge.reassertDelays`.
    /// `resolveScroll` is called FRESH at each pass rather than closing over
    /// one resolved scroll view: `FallbackScrollHandle` (the
    /// `EnclosingScrollViewReader`-populated handle `FallbackScrollConverge`
    /// itself uses) resolves ASYNCHRONOUSLY (one `DispatchQueue.main.async`
    /// hop behind the sentinel's own mount/update), so reading it exactly at
    /// the moment a style rebuild starts can still see `nil` even in the
    /// real app -- measured via the acceptance script's own trace
    /// (`fallback-always: appearance rebuild moved the reader`, with
    /// `scroll=false` recorded right at the capture site). The reliable
    /// resolution in THIS call site is `tv.enclosingScrollView`: a
    /// synchronous AppKit property walking `tv`'s CURRENT superview chain,
    /// no side-channel probe, no async hop. `isDeliverable` is re-checked at
    /// EACH pass's delivery time (the hosting view may have torn down -- a
    /// project switch mid-schedule); `rowsNow` re-measures the current
    /// geometry rather than closing over a stale snapshot, so a later pass
    /// lands once TextKit has actually re-measured the new font.
    static func schedule(_ anchor: TranscriptReaderOracle.Anchor,
                         resolveScroll: @escaping () -> NSScrollView?,
                         isDeliverable: @escaping () -> Bool,
                         rowsNow: @escaping () -> [TranscriptReaderOracle.Row]) {
        for delay in FallbackScrollConverge.reassertDelays {
            let fire = {
                guard isDeliverable(), let scroll = resolveScroll() else { return }
                restore(anchor, rows: rowsNow(), scroll: scroll)
            }
            if delay == 0 {
                fire()
            } else {
                DispatchQueue.main.asyncAfter(deadline: .now() + delay) { fire() }
            }
        }
    }

    /// Row geometry for a TextKit document's messages, in the coordinate
    /// space of `document` (the enclosing NSScrollView's documentView).
    /// Forces a layout pass at the container's CURRENT width: TextKit lays
    /// out independently of SwiftUI's own sizeThatFits proposal cycle, and a
    /// style rebuild never changes the container's width (only row
    /// heights), so this is accurate immediately -- it does not need to wait
    /// for SwiftUI to re-propose a width.
    static func docRows(tv: NSTextView, ranges: [UUID: NSRange], document: NSView) -> [TranscriptReaderOracle.Row] {
        guard let layout = tv.layoutManager, let container = tv.textContainer,
              let text = tv.textStorage, container.size.width.isFinite, container.size.width > 0
        else { return [] }
        layout.ensureLayout(for: container)
        var rows: [TranscriptReaderOracle.Row] = []
        rows.reserveCapacity(ranges.count)
        for (id, range) in ranges where range.length > 0 && range.location >= 0
            && range.location <= text.length && range.length <= text.length - range.location {
            let glyphs = layout.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
            var rect = layout.boundingRect(forGlyphRange: glyphs, in: container)
            rect.origin.x += tv.textContainerOrigin.x
            rect.origin.y += tv.textContainerOrigin.y
            rect = tv.convert(rect, to: document)
            rows.append(.init(id: id, minY: rect.minY, maxY: rect.maxY))
        }
        return rows
    }
}
