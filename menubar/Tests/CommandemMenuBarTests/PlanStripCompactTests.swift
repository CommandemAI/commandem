import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Coordinator review of live-16: the Plan strip's wrapped 112-point tiles filled
/// the pane and pushed the Missions list off screen. The tile area must be a
/// compact strip of at most two rows at any width, with the rest behind
/// "More (N)", and the whole strip must leave the list visible.
@MainActor
final class PlanStripCompactTests: XCTestCase {
    private func strip(width: CGFloat) -> CGFloat {
        let summary = PlanDashboard.derive(cards: [], activeNow: [], scope: .fleet)
        let view = PlanDashboardStrip(summary: summary, filter: nil, collapsed: false, working: false,
                                      onToggleCollapsed: {}, onFilter: { _ in }, onOpen: { _ in },
                                      onChat: { _ in }, onMarkDone: { _ in })
            .frame(width: width)
        let host = NSHostingView(rootView: view)
        host.frame = NSRect(x: 0, y: 0, width: width, height: 2000)
        host.layoutSubtreeIfNeeded()
        return host.fittingSize.height
    }

    func testStripStaysShortAtEveryWidth() {
        let paneHeight: CGFloat = 680
        // 490 is the live default Plan column; 760 and 1160 are the other pane widths.
        for width in [490, 760, 1160] as [CGFloat] {
            let h = strip(width: width)
            XCTAssertLessThanOrEqual(h, 0.35 * paneHeight, "strip at \(Int(width)) pt is \(Int(h)) pt tall")
        }
    }
}
