import XCTest
@testable import CommandemMenuBar

/// The hover action bar floats at a bubble's right edge, vertically centered;
/// a code card's header keeps its Copy control at the SAME right edge, so the
/// bar covered it (owner, 2026-09-17). The placement must step off any header
/// it would overlap and leave everything else where it was.
final class HoverBarHeaderAvoidanceTests: XCTestCase {
    private let bounds = NSRect(x: 0, y: 0, width: 600, height: 2000)

    func testNoOverlapLeavesTheBarAlone() {
        let bar = NSRect(x: 400, y: 100, width: 120, height: 24)
        let header = NSRect(x: 40, y: 300, width: 500, height: 18)
        XCTAssertEqual(HoverBarPlacement.avoidingHeaders(bar: bar, headers: [header], bounds: bounds), bar)
    }

    func testOverlappingAHeaderDropsTheBarBelowIt() {
        let header = NSRect(x: 40, y: 100, width: 500, height: 18)   // the BASH · Copy line
        let bar = NSRect(x: 400, y: 96, width: 120, height: 24)      // centered on it
        let moved = HoverBarPlacement.avoidingHeaders(bar: bar, headers: [header], bounds: bounds)
        XCTAssertFalse(moved.intersects(header), "the bar must not cover the Copy control")
        XCTAssertEqual(moved.origin.y, header.maxY + 4)
        XCTAssertEqual(moved.origin.x, bar.origin.x, "only the vertical position changes")
    }

    func testMultipleHeadersStepsBelowTheLowestOverlapped() {
        let h1 = NSRect(x: 40, y: 100, width: 500, height: 18)
        let h2 = NSRect(x: 40, y: 112, width: 500, height: 18)
        let bar = NSRect(x: 400, y: 104, width: 120, height: 24)
        let moved = HoverBarPlacement.avoidingHeaders(bar: bar, headers: [h1, h2], bounds: bounds)
        XCTAssertFalse(moved.intersects(h1)); XCTAssertFalse(moved.intersects(h2))
    }

    func testAtTheBottomEdgeItMovesAboveInstead() {
        let small = NSRect(x: 0, y: 0, width: 600, height: 140)
        let header = NSRect(x: 40, y: 110, width: 500, height: 18)
        let bar = NSRect(x: 400, y: 106, width: 120, height: 24)
        let moved = HoverBarPlacement.avoidingHeaders(bar: bar, headers: [header], bounds: small)
        XCTAssertFalse(moved.intersects(header))
        XCTAssertLessThanOrEqual(moved.maxY, small.maxY)
        XCTAssertLessThan(moved.maxY, header.minY, "no room below: it goes above")
    }
}
