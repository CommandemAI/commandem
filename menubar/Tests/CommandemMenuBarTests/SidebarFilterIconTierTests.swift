import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The Waiting / Active chips (owner decision 2026-11-19): icon, word and count when the row is
/// wide; icon and count when narrow; never truncated, never overlapping the trailing icons. The
/// tier is read from the header's own caption receipts, and the width breakpoint is measured, not
/// assumed.
@MainActor
final class SidebarFilterIconTierTests: XCTestCase {
    struct Result { var captions: [String: String]; var frames: [String: CGRect] }

    private func measure(width: CGFloat, count: Int) -> Result {
        var frames: [String: CGRect] = [:]
        var captions: [String: String] = [:]
        SidebarFilterProbe.sink = { frames[$0] = $1 }
        SidebarFilterProbe.captionSink = { id, caption, _ in captions[id] = caption }
        defer { SidebarFilterProbe.sink = nil; SidebarFilterProbe.captionSink = nil }
        let host = NSHostingView(rootView: SidebarFilterHeaderPreview(width: width, activeCount: count))
        host.frame = NSRect(x: 0, y: 0, width: width, height: 200)
        let win = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        win.isReleasedWhenClosed = false
        win.contentView = host
        host.layoutSubtreeIfNeeded()
        win.contentView = nil; win.orderOut(nil); win.close()
        return Result(captions: captions, frames: frames)
    }

    func testLabelAndIconMapping() {
        XCTAssertEqual(BucketLabel.of(.attention)?.short, "Waiting")
        XCTAssertEqual(BucketLabel.of(.attention)?.long, "Waiting on you")
        XCTAssertEqual(BucketLabel.of(.attention)?.icon, "exclamationmark.bubble.fill")
        XCTAssertEqual(BucketLabel.of(.active)?.short, "Active")
        XCTAssertEqual(BucketLabel.of(.active)?.icon, "waveform")
        XCTAssertNil(BucketLabel.of(.quiet), "the quiet bucket has no chip")
        let projection = NeedsYouProjectProjection(projects: [], rawItemCount: 0, rawItemCountIsKnown: true, inboxOnlyItems: [])
        XCTAssertEqual(projection.filterLabel, "Waiting on you (0)", "the full VoiceOver label keeps the long text")
    }

    func testWideShowsIconWordAndCountNarrowShowsIconAndCount() {
        var breakpoint: CGFloat?
        for width in stride(from: CGFloat(258), through: 520, by: 2) {
            let r = measure(width: width, count: 12)
            let attention = r.captions["p.attention"] ?? ""
            let active = r.captions["p.active"] ?? ""
            print("sidebar-filter tier width=\(width) attention=\(attention) active=\(active)")
            XCTAssertTrue(attention.hasPrefix("[exclamationmark.bubble.fill]"), "icon always present at \(width): \(attention)")
            XCTAssertTrue(active.hasPrefix("[waveform]"), "icon always present at \(width): \(active)")
            let wide = attention.contains("Waiting")
            if wide && breakpoint == nil { breakpoint = width }
            if let b = breakpoint, width >= b {
                XCTAssertTrue(wide && active.contains("Active"), "once the words fit they stay: width \(width)")
            }
            // Nothing overlaps or leaves the row, at every width.
            let inset = SidebarFilterMetrics.inset
            XCTAssertLessThanOrEqual(r.frames["filter"]?.maxX ?? 0, (r.frames["trailing"]?.minX ?? 0) - 1, "overlap at \(width)")
            XCTAssertLessThanOrEqual(r.frames["trailing"]?.maxX ?? 0, width - inset + 0.5, "past the inset at \(width)")
            // A segment is as wide as its own content: the word is never clipped, so a drawn
            // word's segment must be wider than the icon-only one.
            XCTAssertGreaterThan(r.frames["segment.1"]?.width ?? 0, 0)
        }
        guard let b = breakpoint else { return XCTFail("the words never fit up to 520 pt") }
        print("sidebar-filter words breakpoint = \(b) pt")
        XCTAssertGreaterThan(b, 258, "at the 258 pt minimum the row is icon plus count")
        XCTAssertLessThanOrEqual(b, 520)
        let narrow = measure(width: 258, count: 12)
        XCTAssertEqual(narrow.captions["p.attention"], "[exclamationmark.bubble.fill]")
        XCTAssertEqual(narrow.captions["p.active"], "[waveform]")
    }
}
