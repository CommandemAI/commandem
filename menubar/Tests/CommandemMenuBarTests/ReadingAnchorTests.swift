import AppKit
import XCTest
@testable import CommandemMenuBar

/// Mission 658 task 2 ("appearance rebuild moved the reader"): isolates the
/// MECHANISM behind a chat font-size change shifting the fallback
/// transcript's reading position, and proves the fix.
///
/// Reproduced via the project's sanctioned real-window acceptance script:
///
///   COMMANDEM_AUTOSCROLL_RENDERERS=fallback COMMANDEM_AUTOSCROLL_TRACE_FOLLOW=1 \
///     scripts/verify-chat-autoscroll.sh
///
/// against the pre-fix tree: fallback-always-style-before origin=2520
/// bottom=5562, fallback-always-style-after origin=2520 (BYTE-IDENTICAL,
/// i.e. nothing re-asserted it) bottom=5742. The reader's topmost visible
/// row before the font-size change was message ...A9F1FC77 (minY 2528);
/// holding that SAME raw offset after the change instead surfaced the
/// EARLIER message ...C99FA2D2 at the top (minY 2460), because every row
/// ABOVE the reader grew taller too -- unlike an append (which only grows
/// the document strictly after the reader and so never needed this). Full
/// evidence retained in /tmp/anchorfont-repro-evidence.
///
/// This file tests the mechanism and the fix deterministically against REAL
/// TextKit geometry (an actual NSTextView/NSLayoutManager, not a simulation
/// of one) -- the exact machinery `ReadingAnchor.docRows` reads in
/// production (`TranscriptDocView.updateNSView`). No SwiftUI, no flakiness.
@MainActor
final class ReadingAnchorTests: XCTestCase {

    /// A real NSScrollView hosting a real NSTextView document (wrapped in a
    /// thin "document" container with a fixed top inset, mirroring the
    /// settled doc's position below the "Show N earlier messages" banner in
    /// production -- so `docRows`' `tv.convert(_:to:)` exercises a genuine,
    /// non-identity coordinate conversion). `paragraphs` uniform rows, each
    /// carrying a distinct UUID range, at `fontSize`.
    private func makeDoc(paragraphs: Int, fontSize: CGFloat, width: CGFloat = 400, topInset: CGFloat = 40)
        -> (scroll: NSScrollView, tv: NSTextView, ranges: [UUID: NSRange]) {
        let storage = NSTextStorage()
        let layout = NSLayoutManager()
        let container = NSTextContainer(size: NSSize(width: width, height: .greatestFiniteMagnitude))
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        let tv = NSTextView(frame: .zero, textContainer: container)
        tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = false
        tv.textContainerInset = .zero

        var ranges: [UUID: NSRange] = [:]
        let full = NSMutableAttributedString()
        let font = NSFont.systemFont(ofSize: fontSize)
        for i in 0..<paragraphs {
            let id = UUID()
            let line = "Paragraph \(i). " + String(repeating: "word ", count: 20)
            let start = full.length
            full.append(NSAttributedString(string: line, attributes: [.font: font]))
            full.append(NSAttributedString(string: "\n\n", attributes: [.font: font]))
            ranges[id] = NSRange(location: start, length: line.utf16.count)
        }
        storage.setAttributedString(full)
        layout.ensureLayout(for: container)
        let h = ceil(layout.usedRect(for: container).height)
        tv.frame = NSRect(x: 0, y: topInset, width: width, height: h)

        let document = NSView(frame: NSRect(x: 0, y: 0, width: width, height: h + topInset))
        document.addSubview(tv)

        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: width, height: 300))
        scroll.hasVerticalScroller = true
        scroll.documentView = document
        return (scroll, tv, ranges)
    }

    /// Simulates a style (font-size) rebuild: every row's font grows, same
    /// text, same character ranges -- exactly what a chat font-size change
    /// does to `TranscriptDocView`'s single NSTextView.
    private func growFont(_ tv: NSTextView, to fontSize: CGFloat, width: CGFloat, topInset: CGFloat = 40) {
        guard let storage = tv.textStorage, let container = tv.textContainer,
              let layout = tv.layoutManager else { return }
        storage.beginEditing()
        storage.addAttribute(.font, value: NSFont.systemFont(ofSize: fontSize),
                             range: NSRange(location: 0, length: storage.length))
        storage.endEditing()
        container.size = NSSize(width: width, height: .greatestFiniteMagnitude)
        layout.ensureLayout(for: container)
        let h = ceil(layout.usedRect(for: container).height)
        tv.frame.size.height = h
        // The document's own height grows with it (the SwiftUI LazyVStack's
        // eventual sizeThatFits-driven resize); unaffected: tv's ORIGIN
        // within the document, which is what makes ReadingAnchor.docRows
        // accurate before that resize lands.
        tv.superview?.frame.size.height = h + topInset
    }

    private func readMiddle(_ scroll: NSScrollView, of tv: NSTextView) {
        scroll.contentView.frame.size.height = 300
        let mid = max(0, (tv.frame.maxY - 300) * 0.5)
        scroll.contentView.scroll(to: NSPoint(x: 0, y: mid))
        scroll.reflectScrolledClipView(scroll.contentView)
    }

    /// RED by construction: holding the SAME raw scroll offset across a
    /// rebuild that grows EVERY row (not just rows below the reader, unlike
    /// an append) surfaces a DIFFERENT, earlier message at the top of the
    /// viewport -- the exact mechanism behind "appearance rebuild moved the
    /// reader".
    func testRawOffsetDriftsToAnEarlierRowAfterAUniformGrowth() throws {
        let width: CGFloat = 400
        let (scroll, tv, ranges) = makeDoc(paragraphs: 40, fontSize: 13, width: width)
        readMiddle(scroll, of: tv)
        guard let document = scroll.documentView else { return XCTFail("no document") }

        let before = ReadingAnchor.docRows(tv: tv, ranges: ranges, document: document)
        let origin = scroll.contentView.bounds.minY
        let height = scroll.contentView.bounds.height
        let anchor = try TranscriptReaderOracle.capture(before, origin: origin, height: height)

        growFont(tv, to: 18, width: width)

        // Nothing re-asserts the scroll position -- today's behavior.
        let after = ReadingAnchor.docRows(tv: tv, ranges: ranges, document: document)
        let preserved = try TranscriptReaderOracle.preserves(anchor, rows: after, origin: origin, height: height)
        XCTAssertFalse(preserved,
            "Holding the same raw scroll offset after every row grows must NOT preserve the " +
            "reader's semantic anchor -- reproducing 'appearance rebuild moved the reader'.")
    }

    /// GREEN: `ReadingAnchor.capture` + `restore` puts the SAME message back
    /// at the SAME offset below the viewport's top edge after the identical
    /// growth -- Mission 658 task 2's fix.
    func testCaptureAndRestorePreservesTheSameRowAcrossAUniformGrowth() throws {
        let width: CGFloat = 400
        let (scroll, tv, ranges) = makeDoc(paragraphs: 40, fontSize: 13, width: width)
        readMiddle(scroll, of: tv)
        guard let document = scroll.documentView else { return XCTFail("no document") }

        let before = ReadingAnchor.docRows(tv: tv, ranges: ranges, document: document)
        guard let anchor = ReadingAnchor.capture(rows: before, scroll: scroll) else {
            return XCTFail("capture should find a reader anchor in a settled mid-document viewport")
        }

        growFont(tv, to: 18, width: width)

        let restored = ReadingAnchor.restore(anchor,
            rows: ReadingAnchor.docRows(tv: tv, ranges: ranges, document: document), scroll: scroll)
        XCTAssertTrue(restored, "restore must find the same anchor id in the regrown document")

        let origin = scroll.contentView.bounds.minY
        let height = scroll.contentView.bounds.height
        let after = ReadingAnchor.docRows(tv: tv, ranges: ranges, document: document)
        let preserved = try TranscriptReaderOracle.preserves(anchor, rows: after, origin: origin, height: height)
        XCTAssertTrue(preserved,
            "After restore, the SAME message must sit at the SAME offset below the viewport's " +
            "top edge -- the reader's semantic position survives the style rebuild.")
    }

    /// The bounded, time-spaced schedule (reusing FallbackScrollConverge's
    /// own delays) must still converge when the relayout settles a beat
    /// after the trigger, mirroring task 1's own convergence proof.
    func testScheduleConvergesAfterADelayedRelayout() async throws {
        let width: CGFloat = 400
        let (scroll, tv, ranges) = makeDoc(paragraphs: 40, fontSize: 13, width: width)
        readMiddle(scroll, of: tv)
        guard let document = scroll.documentView else { return XCTFail("no document") }
        guard let anchor = ReadingAnchor.capture(
            rows: ReadingAnchor.docRows(tv: tv, ranges: ranges, document: document), scroll: scroll)
        else { return XCTFail("capture should succeed") }

        // The relayout lands 80ms later -- inside the schedule's window
        // (reassertDelays reaches 400ms).
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.08) { [self] in
            growFont(tv, to: 18, width: width)
        }
        ReadingAnchor.schedule(anchor, resolveScroll: { scroll }, isDeliverable: { true },
            rowsNow: { ReadingAnchor.docRows(tv: tv, ranges: ranges, document: document) })

        try await Task.sleep(nanoseconds: 600_000_000)
        let origin = scroll.contentView.bounds.minY
        let height = scroll.contentView.bounds.height
        let after = ReadingAnchor.docRows(tv: tv, ranges: ranges, document: document)
        let preserved = try TranscriptReaderOracle.preserves(anchor, rows: after, origin: origin, height: height)
        XCTAssertTrue(preserved, "The bounded schedule must converge even when the relayout lands mid-schedule.")
    }

    /// The schedule must honor the SAME delivery-time contract
    /// `FallbackScrollConverge`'s own schedule already holds: a torn-down
    /// view (isDeliverable=false) must never move the scroll position.
    func testScheduleNeverMovesScrollWhenNotDeliverable() async throws {
        let width: CGFloat = 400
        let (scroll, tv, ranges) = makeDoc(paragraphs: 40, fontSize: 13, width: width)
        readMiddle(scroll, of: tv)
        guard let document = scroll.documentView else { return XCTFail("no document") }
        guard let anchor = ReadingAnchor.capture(
            rows: ReadingAnchor.docRows(tv: tv, ranges: ranges, document: document), scroll: scroll)
        else { return XCTFail("capture should succeed") }
        let before = scroll.contentView.bounds.origin

        ReadingAnchor.schedule(anchor, resolveScroll: { scroll }, isDeliverable: { false },
            rowsNow: { ReadingAnchor.docRows(tv: tv, ranges: ranges, document: document) })

        try await Task.sleep(nanoseconds: 600_000_000)
        XCTAssertEqual(scroll.contentView.bounds.origin, before,
            "A schedule gated by isDeliverable=false must never move the scroll position.")
    }

    func testCaptureReturnsNilWhenNoRowIsRealized() {
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        let doc = NSView(frame: NSRect(x: 0, y: 0, width: 400, height: 1000))
        scroll.documentView = doc
        XCTAssertNil(ReadingAnchor.capture(rows: [], scroll: scroll),
            "An empty row set (e.g. the very first build, before any content is realized) must " +
            "capture nothing to restore -- not throw or fabricate an anchor.")
    }

    func testRestoreReturnsFalseWhenAnchorRowIsGone() {
        let anchor = TranscriptReaderOracle.Anchor(id: UUID(), offset: 10)
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        let doc = NSView(frame: NSRect(x: 0, y: 0, width: 400, height: 1000))
        scroll.documentView = doc
        XCTAssertFalse(ReadingAnchor.restore(anchor, rows: [], scroll: scroll),
            "restore must report false (not crash) when the anchor's message has no current row.")
    }

    func testDocRowsToleratesAnUnmeasuredContainer() {
        let storage = NSTextStorage(string: "hi")
        let layout = NSLayoutManager()
        let container = NSTextContainer(size: .zero)
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        let tv = NSTextView(frame: .zero, textContainer: container)
        let id = UUID()
        XCTAssertEqual(ReadingAnchor.docRows(tv: tv, ranges: [id: NSRange(location: 0, length: 2)], document: tv),
                      [], "A zero-width container (never measured) must return no rows, not crash.")
    }
}
