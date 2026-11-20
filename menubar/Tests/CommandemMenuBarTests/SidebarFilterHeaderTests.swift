import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Owner report 2026-11-13: the sidebar filter row's icon buttons ran past the sidebar's right edge.
/// The sidebar's minimum is 258 pt. Measures the real header (its real compact filter, trailing
/// group and 24 pt hit frames) in a real hosting view at 258 and wider, with 1, 12 and 128 active.
@MainActor
final class SidebarFilterHeaderTests: XCTestCase {
    struct Measure { var filter: CGRect; var trailing: CGRect; var height: CGFloat; var controls: [String: CGRect] }

    private func measure<V: View>(_ view: V, width: CGFloat) -> Measure {
        var frames: [String: CGRect] = [:]
        SidebarFilterProbe.sink = { frames[$0] = $1 }
        defer { SidebarFilterProbe.sink = nil }
        let host = NSHostingView(rootView: view)
        host.frame = NSRect(x: 0, y: 0, width: width, height: 200)
        let win = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        win.isReleasedWhenClosed = false
        win.contentView = host
        host.layoutSubtreeIfNeeded()
        let h = host.fittingSize.height
        win.contentView = nil; win.orderOut(nil); win.close()
        return Measure(filter: frames["filter"] ?? .zero, trailing: frames["trailing"] ?? .zero, height: h, controls: frames)
    }

    private let inset = SidebarFilterMetrics.inset

    func testOneRowWithAllSegmentsAndInsetIconsFromTheMinimumUp() {
        for width in [258.0, 280.0, 320.0, 400.0] as [CGFloat] {
            for count in [1, 12, 128] {
                let m = measure(SidebarFilterHeaderPreview(width: width, activeCount: count), width: width)
                let tag = "width \(width) active \(count): filter \(m.filter) trailing \(m.trailing)"
                print("sidebar-filter probe \(tag) height=\(m.height)")
                for key in ["segment.0", "segment.1", "segment.2", "workspaces", "options"] {
                    let frame = m.controls[key] ?? .zero
                    XCTAssertGreaterThan(frame.width, 0, "missing real control \(key): \(tag)")
                    XCTAssertGreaterThanOrEqual(frame.minX, inset - 0.5, "leading control clip \(key): \(tag)")
                    XCTAssertLessThanOrEqual(frame.maxX, width - inset + 0.5, "trailing control clip \(key): \(tag)")
                    if key == "workspaces" || key == "options" {
                        XCTAssertEqual(frame.width, 24, accuracy: 0.5, "24 pt native hit width: \(key)")
                        XCTAssertEqual(frame.height, 24, accuracy: 0.5, "24 pt native hit height: \(key)")
                    }
                }
                // The narrow tier is icon plus count (about 130 pt), so the old 150 pt bar no longer
                // separates segments from a pop-up; the three real segment frames asserted above do.
                XCTAssertGreaterThan(m.filter.width, 100, "all three segments, not a pop-up: \(tag)")
                XCTAssertGreaterThanOrEqual(m.filter.minX, inset - 0.5, tag)
                XCTAssertLessThanOrEqual(m.filter.maxX, m.trailing.minX - 1, "filter overlaps the icons: \(tag)")
                // Owner report 2026-11-18: widening the sidebar pushed the icons
                // away from the filter. The icons stay one gap from the filter.
                XCTAssertLessThanOrEqual(m.trailing.minX - m.filter.maxX, SidebarFilterMetrics.filterGap + 1,
                                         "icons drifted away from the filter: \(tag)")
                XCTAssertLessThanOrEqual(m.trailing.maxX, width - inset + 0.5, "icons past the trailing inset: \(tag)")
                XCTAssertGreaterThanOrEqual(m.trailing.minX, 0, tag)
                XCTAssertLessThan(m.height, 44, "one row, not stacked: \(tag)")
                // Two 24 pt hit frames and the gap between them.
                XCTAssertEqual(m.trailing.width, 2 * SidebarFilterMetrics.iconHit + SidebarFilterMetrics.iconGap, accuracy: 0.5, tag)
                XCTAssertGreaterThanOrEqual(m.trailing.height, SidebarFilterMetrics.iconHit - 0.5, tag)
            }
        }
    }

    func testBelowTheMinimumTheFilterBecomesAPopUpAndStaysInsideTheRow() {
        let m = measure(SidebarFilterHeaderPreview(width: 220, activeCount: 128), width: 220)
        XCTAssertLessThan(m.filter.width, 150, "a pop-up replaces the segments only below the minimum")
        XCTAssertLessThanOrEqual(m.trailing.maxX, 220 - inset + 0.5)
    }

    func testCollapsedWidthShowsNoHeaderAndNothingAtNegativeX() {
        let m = measure(SidebarFilterHeaderPreview(width: 58, activeCount: 1), width: 58)
        XCTAssertEqual(m.filter, .zero, "no filter control at the 58 pt collapsed width")
        XCTAssertEqual(m.trailing, .zero, "no icon group at the 58 pt collapsed width")
    }

    /// The control that must stay red: the pre-fix row (system segmented control, three icons) does
    /// not fit 258 pt.
    private struct LegacyRow: View {
        @State private var c = 0
        var body: some View {
            HStack(spacing: 8) {
                Spacer().frame(width: 6)
                Picker("", selection: $c) { Text("All").tag(0); Text("Needs you").tag(1); Text("Active (128)").tag(2) }
                    .pickerStyle(.segmented).labelsHidden()
                Button {} label: { Image(systemName: "rectangle.3.group") }.sidebarIconHit()
                Button {} label: { Image(systemName: "folder") }.sidebarIconHit()
                Button {} label: { Image(systemName: "slider.horizontal.3") }.sidebarIconHit()
            }
            .buttonStyle(.borderless).padding(.horizontal, 8).frame(height: 38)
        }
    }

    private func firstSegmented(_ v: NSView) -> NSSegmentedControl? {
        if let s = v as? NSSegmentedControl { return s }
        for c in v.subviews { if let s = firstSegmented(c) { return s } }
        return nil
    }

    func testLegacyRowOverflowsAt258() {
        let host = NSHostingView(rootView: LegacyRow())
        host.frame = NSRect(x: 0, y: 0, width: 258, height: 100)
        let win = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        win.isReleasedWhenClosed = false
        win.contentView = host
        host.layoutSubtreeIfNeeded()
        let ideal = host.fittingSize.width
        win.contentView = nil; win.orderOut(nil); win.close()
        // The old row's ideal width (system segmented control, spacer, three 24 pt icons, padding)
        // exceeds the 258 pt sidebar: it must squeeze or overflow. The new header never needs more.
        XCTAssertGreaterThan(ideal, 258, "the instrument must be able to fail on the old layout (ideal width \(ideal))")
    }
}
