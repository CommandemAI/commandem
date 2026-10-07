import XCTest

@testable import CommandemMenuBar

// TitlebarGeometryTests pins the title-bar accessory's pure geometry
// (CommandemApp.swift's TitlebarGeometry enum) -- the arithmetic three
// same-day fixes (52pt -> 40pt -> 32pt -> fill-and-center) shipped against
// with no regression test, per the 2026-10-07 committee audit. Each case
// below names the real incident it pins so a future change can't silently
// reintroduce one.
final class TitlebarGeometryTests: XCTestCase {

    // MARK: - targetHeight

    /// The ordinary case: a real title-bar band measurement wins over both
    /// the content's own height and the floor, matching the fill-and-center
    /// fix's whole point (the band's height belongs to the window toolbar
    /// style, not to this row's own content).
    func testTargetHeightUsesTheMeasuredBandWhenAvailable() {
        let h = TitlebarGeometry.targetHeight(floor: 28, contentHeight: 24, titlebarHeight: 38)
        XCTAssertEqual(h, 38)
    }

    /// Committee audit finding #4: with a native window tab bar visible, the
    /// caller passes titlebarHeight=0 (it cannot separate the toolbar's
    /// height from the tab bar's in one `frame.height - contentLayoutRect
    /// .height` measurement). This must fall back to content-driven sizing,
    /// NOT silently accept 0 and collapse to the floor, and must NEVER
    /// balloon to the tab-inclusive band height a naive fill would read.
    func testTargetHeightFallsBackToContentWhenTheBandCannotBeMeasured() {
        let h = TitlebarGeometry.targetHeight(floor: 28, contentHeight: 24, titlebarHeight: 0)
        XCTAssertEqual(h, 28, "contentHeight 24 < floor 28, so the floor wins -- never 0")
    }

    /// Content taller than both the floor and a (small, or unmeasured) band
    /// must still win -- the row must never clip its own hosted controls.
    func testTargetHeightNeverShrinksBelowContent() {
        let h = TitlebarGeometry.targetHeight(floor: 28, contentHeight: 44, titlebarHeight: 32)
        XCTAssertEqual(h, 44)
    }

    /// The floor is the absolute minimum regardless of how small content and
    /// a (possibly bogus, e.g. a negative delta from a not-yet-laid-out
    /// window) band measurement both read.
    func testTargetHeightNeverGoesBelowTheFloor() {
        let h = TitlebarGeometry.targetHeight(floor: 28, contentHeight: 10, titlebarHeight: 0)
        XCTAssertEqual(h, 28)
    }

    // MARK: - anchorY

    /// The ordinary case: center on the traffic lights' real measured
    /// position, not the container's own geometric center.
    func testAnchorYUsesTheMeasuredLightsCenter() {
        let a = TitlebarGeometry.anchorY(lightsMidY: 19, containerHeight: 38)
        XCTAssertEqual(a, 19)
    }

    /// Startup fallback: `install()` calls layout() synchronously before
    /// AppKit has placed the accessory in a window, so a measurement isn't
    /// available yet (nil). Falls back to the container's own center rather
    /// than crashing or anchoring at 0.
    func testAnchorYFallsBackToContainerCenterWhenUnmeasured() {
        let a = TitlebarGeometry.anchorY(lightsMidY: nil, containerHeight: 38)
        XCTAssertEqual(a, 19)
    }

    /// A measurement outside the container's own bounds (e.g. a coordinate-
    /// space mismatch, or the window the buttons were read from isn't this
    /// container's window) must be rejected rather than trusted blindly --
    /// the full-screen case the committee audit named, where the title bar
    /// is hosted in a separate window than the content.
    func testAnchorYRejectsAnOutOfBoundsMeasurement() {
        XCTAssertEqual(TitlebarGeometry.anchorY(lightsMidY: -5, containerHeight: 38), 19)
        XCTAssertEqual(TitlebarGeometry.anchorY(lightsMidY: 0, containerHeight: 38), 19)
        XCTAssertEqual(TitlebarGeometry.anchorY(lightsMidY: 38, containerHeight: 38), 19)
        XCTAssertEqual(TitlebarGeometry.anchorY(lightsMidY: 500, containerHeight: 38), 19)
    }

    // MARK: - contentOriginY

    /// The ordinary case: a view shorter than the container centers
    /// symmetrically on the anchor.
    func testContentOriginYCentersOnTheAnchor() {
        let y = TitlebarGeometry.contentOriginY(anchorY: 19, contentHeight: 22, containerHeight: 38)
        XCTAssertEqual(y, 8)
    }

    /// An anchor near the top edge must not push a view's origin negative.
    func testContentOriginYClampsAboveTheTopEdge() {
        let y = TitlebarGeometry.contentOriginY(anchorY: 2, contentHeight: 22, containerHeight: 38)
        XCTAssertEqual(y, 0)
    }

    /// An anchor near the bottom edge must not push a view's origin past
    /// the container's own bottom.
    func testContentOriginYClampsBelowTheBottomEdge() {
        let y = TitlebarGeometry.contentOriginY(anchorY: 36, contentHeight: 22, containerHeight: 38)
        XCTAssertEqual(y, 16, "container bottom (38) - content height (22)")
    }

    /// A view taller than the container itself (a transient layout pass
    /// mid-resize) must clamp to 0, never a negative origin.
    func testContentOriginYClampsWhenContentExceedsTheContainer() {
        let y = TitlebarGeometry.contentOriginY(anchorY: 19, contentHeight: 50, containerHeight: 38)
        XCTAssertEqual(y, 0)
    }
}
