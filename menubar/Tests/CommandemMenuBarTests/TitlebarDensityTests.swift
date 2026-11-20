import AppKit
import SwiftUI
import XCTest

@testable import CommandemMenuBar

// Pins that the title-bar groups never overlap or clip at any window width
// (live capture 2026-11-19: Home drawn over the photo and split icons at
// 1080pt). Widths come from real hosted views, not constants: the real
// TitlebarLeadingCluster, CoreStageButtonsBar, NotificationBadgeIcon and
// TitlebarPalettePill, laid out through the same TitlebarDensityStack.
@MainActor
final class TitlebarDensityTests: XCTestCase {
    private let inset: CGFloat = 72
    // Measured from the real trailing control: the overflow menu button.
    private var rightWidth: CGFloat {
        NSHostingView(rootView: Menu { Button("x") {} } label: { Image(systemName: "ellipsis.circle") }
            .menuStyle(.borderlessButton).fixedSize()).fittingSize.width
    }

    private func width<V: View>(_ v: V, _ d: TitlebarDensity) -> CGFloat {
        NSHostingView(rootView: TitlebarDensityScope(density: d, content: v)).fittingSize.width
    }

    private var leading: some View {
        TitlebarLeadingCluster(
            sidebarCollapsed: false, secondPaneShowing: false, paneSplitVertical: false,
            splitDisabled: false, toggleSecondPane: {}, openImage: {}, toggleSidebar: {})
    }

    private func center(includeLegacyHome: Bool = false) -> some View {
        TitlebarDensityStack(kind: .center) {
            if includeLegacyHome {
                Button {} label: { Image(systemName: "house") }.buttonStyle(.borderless)
            }
            CoreStageButtonsBar(windowWidth: 1600, isActive: { _ in false }, onSelect: { _ in })
            Button {} label: {
                NotificationBadgeIcon(count: 3, active: false, countIsLowerBound: false)
            }.buttonStyle(.borderless)
            TitlebarPalettePill(action: {})
        }
    }

    private func solve(_ w: CGFloat, sidebar: CGFloat) -> TitlebarPlacement {
        TitlebarPlacement.solve(
            windowWidth: w, inset: inset, sidebarEdge: sidebar, rightWidth: rightWidth,
            leftWidth: { self.width(self.leading, $0) }, centerWidth: { self.width(self.center(), $0) })
    }

    func testGroupsNeverOverlapOrClipAtAnyWidth() {
        for w: CGFloat in [900, 1000, 1080, 1280, 1600] {
            for sidebar: CGFloat in [58, 260, 318, 360] {
                let p = solve(w, sidebar: sidebar)
                let l = NSRect(x: p.leftX, y: 0, width: width(leading, p.density), height: 20)
                let c = NSRect(x: p.centerX, y: 0, width: width(center(), p.density), height: 20)
                let r = NSRect(x: p.rightX, y: 0, width: rightWidth, height: 20)
                let label = "window \(w) sidebar \(sidebar) density \(p.density)"
                XCTAssertFalse(l.intersects(c), "left over center at \(label): \(l) \(c)")
                XCTAssertFalse(c.intersects(r), "center over right at \(label): \(c) \(r)")
                XCTAssertFalse(l.intersects(r), "left over right at \(label)")
                let container = NSRect(x: 0, y: 0, width: w - inset - 6, height: 20)
                for (name, f) in [("left", l), ("center", c), ("right", r)] {
                    XCTAssertTrue(container.contains(f), "\(name) clipped at \(label): \(f) in \(container)")
                }
            }
        }
    }

    /// The incident: the old placement (right-align left group to the sidebar,
    /// center the middle group on the window, no cross-check) overlaps at
    /// 1080pt with a 318pt sidebar. Proves the fixture can see the bug.
    func testLegacyPlacementOverlapsAtTheReportedWidth() {
        let lw = width(leading, .full), cw = width(center(includeLegacyHome: true), .full)
        let leftX = max(6, (318 - 14 - inset) - lw)
        let centerX = (1080 / 2 - inset) - cw / 2
        XCTAssertGreaterThan(leftX + lw, centerX, "legacy placement must overlap here")
    }

    func testRoomyWindowKeepsTheFullDensity() {
        XCTAssertEqual(solve(1600, sidebar: 260).density, .full)
    }

    func testCompactDensityOrderDropsLowPriorityFirst() {
        XCTAssertTrue(TitlebarDensity.narrowPill.showsPaneButtons)
        XCTAssertFalse(TitlebarDensity.noPaneButtons.showsPaneButtons)
        XCTAssertTrue(TitlebarDensity.noPaneButtons.showsStageButtons)
        XCTAssertFalse(TitlebarDensity.noStageButtons.showsStageButtons)
        XCTAssertNil(TitlebarDensity.iconPill.pillWidth)
    }
}
