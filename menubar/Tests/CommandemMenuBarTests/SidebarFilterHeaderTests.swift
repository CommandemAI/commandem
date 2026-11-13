import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Owner report 2026-11-13: the sidebar filter row clipped at the window edge and squeezed its icons.
/// Measures the real header in a real hosting view at the minimum, owner and wide sidebar widths and
/// with 1, 2 and 3 digit Active counts.
@MainActor
final class SidebarFilterHeaderTests: XCTestCase {
    struct Measure { var picker: CGRect; var trailing: CGRect; var stacked: Bool; var segFrame: CGRect?; var segFitting: CGFloat?; var height: CGFloat }

    private func firstSegmented(_ v: NSView) -> NSControl? {
        if let s = v as? NSSegmentedControl { return s }
        if let p = v as? NSPopUpButton { return p }
        for c in v.subviews { if let s = firstSegmented(c) { return s } }
        return nil
    }

    private func measure<V: View>(_ view: V, width: CGFloat) -> Measure {
        var frames: [CGRect] = []; var stacked = false
        SidebarFilterLayout.placementProbe = { f, s in frames = f; stacked = s }
        defer { SidebarFilterLayout.placementProbe = nil }
        let host = NSHostingView(rootView: view)
        host.frame = NSRect(x: 0, y: 0, width: width, height: 200)
        let win = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        win.contentView = host
        host.layoutSubtreeIfNeeded()
        let seg = firstSegmented(host)
        firstSegmentedIsPopUp = seg is NSPopUpButton
        // The visible control, not its focus-ring-padded frame.
        let segFrame = seg.map { host.convert($0.alignmentRect(forFrame: $0.bounds), from: $0) }
        let h = host.fittingSize.height
        win.contentView = nil
        return Measure(picker: frames.first ?? .zero, trailing: frames.last ?? .zero, stacked: stacked,
                       segFrame: segFrame, segFitting: seg?.fittingSize.width, height: h)
    }

    private var firstSegmentedIsPopUp = false
    private let inset = SidebarFilterPlacement.inset

    func testNoClippingOverlapOrTruncationAcrossWidthsAndCounts() {
        for width in [200.0, 225.0, 260.0, 320.0, 478.0] as [CGFloat] {
            for count in [1, 12, 123] {
                let m = measure(SidebarFilterHeaderPreview(width: width, activeCount: count), width: width)
                print("sidebar-filter probe w=\(Int(width)) n=\(count) picker=\(m.picker) trailing=\(m.trailing) seg=\(String(describing: m.segFrame)) fit=\(String(describing: m.segFitting)) stacked=\(m.stacked)")
                let tag = "width \(width) active \(count) stacked \(m.stacked)"
                XCTAssertGreaterThanOrEqual(m.picker.minX, inset, tag)
                XCTAssertLessThanOrEqual(m.picker.maxX, width - inset + 0.5, tag)
                XCTAssertGreaterThanOrEqual(m.trailing.minX, inset, tag)
                XCTAssertLessThanOrEqual(m.trailing.maxX, width - inset + 0.5, tag)
                XCTAssertFalse(m.picker.intersects(m.trailing), "overlap: \(tag)")
                if let seg = m.segFrame, let fit = m.segFitting {
                    XCTAssertGreaterThanOrEqual(seg.minX, inset - 0.5, "segmented left edge \(tag)")
                    XCTAssertLessThanOrEqual(seg.maxX, width - inset + 0.5, "segmented right edge \(tag)")
                    // A pop-up's fittingSize includes about 5 pt of bezel padding outside its alignment rect.
                    let bezel: CGFloat = firstSegmentedIsPopUp ? 5 : 0
                    XCTAssertGreaterThanOrEqual(seg.width + 0.5 + bezel, fit, "a segment label is truncated: \(tag)")
                } else { XCTFail("no segmented control or pop-up found: \(tag)") }
            }
        }
    }

    func testPickerTierFollowsTheWidth() {
        let narrow = measure(SidebarFilterHeaderPreview(width: 225, activeCount: 123), width: 225)
        XCTAssertLessThan(narrow.picker.width, 100, "225 pt cannot hold any segmented control; a pop-up is used")
        let mid = measure(SidebarFilterHeaderPreview(width: 318, activeCount: 1), width: 318)
        XCTAssertGreaterThan(mid.picker.width, 200, "318 pt keeps the real segmented control")
        XCTAssertTrue(mid.stacked, "the icons move to a second row rather than squeezing it")
        XCTAssertFalse(measure(SidebarFilterHeaderPreview(width: 478, activeCount: 123), width: 478).stacked)
    }

    /// The control that must stay red: the pre-fix row (6 pt spacer, picker taking the proposed
    /// width, three icons, 8 pt side padding) violates the same rules the new header must meet.
    private struct LegacyRow: View {
        @State private var c = 0
        var body: some View {
            HStack(spacing: 8) {
                Spacer().frame(width: 6)
                Picker("", selection: $c) { Text("All").tag(0); Text("Needs you").tag(1); Text("Active (123)").tag(2) }
                    .pickerStyle(.segmented).labelsHidden()
                Image(systemName: "rectangle.3.group"); Image(systemName: "folder"); Image(systemName: "slider.horizontal.3")
            }
            .buttonStyle(.borderless).padding(.horizontal, 8).frame(height: 38)
        }
    }

    func testLegacyRowViolatesTheRulesAtTheOwnersWidth() {
        let m = measure(LegacyRow(), width: 225)
        guard let seg = m.segFrame else { return XCTFail("no segmented control in the legacy row") }
        let flushLeft = seg.minX < inset
        let clippedOrSqueezed = seg.width + 0.5 < (m.segFitting ?? 0) || seg.maxX > 225 - inset
        print("sidebar-filter legacy at 225: segmented x=\(Int(seg.minX))...\(Int(seg.maxX)) width=\(Int(seg.width)) fitting=\(Int(m.segFitting ?? 0)) flushLeft=\(flushLeft) squeezed=\(clippedOrSqueezed)")
        XCTAssertTrue(flushLeft || clippedOrSqueezed, "the instrument must be able to fail on the old layout")
    }

    func testPlacementRules() {
        let r = SidebarFilterPlacement.place(width: 225, picker: CGSize(width: 170, height: 24), trailing: CGSize(width: 70, height: 24))
        XCTAssertTrue(r.stacked)
        XCTAssertEqual(r.picker.minX, 10)
        XCTAssertEqual(r.trailing.maxX, 215)
        let w = SidebarFilterPlacement.place(width: 400, picker: CGSize(width: 170, height: 24), trailing: CGSize(width: 70, height: 24))
        XCTAssertFalse(w.stacked)
        XCTAssertEqual(w.trailing.maxX, 390)
        XCTAssertFalse(w.picker.intersects(w.trailing))
    }
}
