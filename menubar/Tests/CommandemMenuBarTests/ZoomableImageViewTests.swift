import AppKit
import XCTest
@testable import CommandemMenuBar

/// The image pane's zoom (owner report 2026-09-23: chat images "can't be
/// double clicked to zoom"; the pane had no zoom at all).
final class ZoomableImageViewTests: XCTestCase {
    private func pane(image size: NSSize, viewport: NSSize = NSSize(width: 400, height: 300)) -> ZoomScrollView {
        let scroll = ZoomScrollView(frame: NSRect(origin: .zero, size: viewport))
        // Pin overlay scrollers: a legacy (always-visible) scroller takes
        // ~15pt of the viewport, and the style is a system/test-environment
        // setting (the full suite ran with legacy scrollers and fit to 0.236).
        scroll.scrollerStyle = .overlay
        scroll.show(NSImage(size: size))
        scroll.layoutSubtreeIfNeeded()
        return scroll
    }

    func testOpensFitToPaneAndNeverUpscalesOnFit() {
        let big = pane(image: NSSize(width: 1600, height: 1200))
        XCTAssertEqual(big.magnification, 0.25, accuracy: 0.01)
        XCTAssertTrue(big.fitting)
        let small = pane(image: NSSize(width: 100, height: 80))
        XCTAssertEqual(small.magnification, 1, accuracy: 0.001, "fit must not upscale past 100%")
    }

    func testDoubleClickTogglesFitAndActualSize() {
        let scroll = pane(image: NSSize(width: 1600, height: 1200))
        var reported: [CGFloat] = []
        scroll.onZoom = { reported.append($0) }
        scroll.toggle(at: NSPoint(x: 800, y: 600))
        XCTAssertEqual(scroll.magnification, 1, accuracy: 0.001)
        XCTAssertFalse(scroll.fitting)
        scroll.toggle(at: NSPoint(x: 800, y: 600))
        XCTAssertEqual(scroll.magnification, 0.25, accuracy: 0.01)
        XCTAssertTrue(scroll.fitting)
        XCTAssertEqual(reported.count, 2, "each settled zoom reports once for the % label")
    }

    func testHeaderCommandsStepAndClamp() {
        let scroll = pane(image: NSSize(width: 1600, height: 1200))
        scroll.apply(.zoomIn)
        XCTAssertEqual(scroll.magnification, 0.25 * ZoomScrollView.zoomStep, accuracy: 0.01)
        scroll.apply(.actual)
        XCTAssertEqual(scroll.magnification, 1, accuracy: 0.001)
        for _ in 0..<40 { scroll.apply(.zoomIn) }
        XCTAssertEqual(scroll.magnification, scroll.maxMagnification, accuracy: 0.001)
        scroll.apply(.fit)
        XCTAssertEqual(scroll.magnification, 0.25, accuracy: 0.01)
    }

    func testResizeRefitsOnlyWhileFitting() {
        let scroll = pane(image: NSSize(width: 1600, height: 1200))
        scroll.setFrameSize(NSSize(width: 800, height: 600))
        scroll.layoutSubtreeIfNeeded()
        XCTAssertEqual(scroll.magnification, 0.5, accuracy: 0.01, "fit follows the pane")
        scroll.apply(.actual)
        scroll.setFrameSize(NSSize(width: 400, height: 300))
        scroll.layoutSubtreeIfNeeded()
        XCTAssertEqual(scroll.magnification, 1, accuracy: 0.001, "a chosen zoom survives a resize")
    }
}
