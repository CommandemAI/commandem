import AppKit
import XCTest
@testable import CommandemMenuBar

final class ChatHoverBarPlacementTests: XCTestCase {
    // MARK: hover bar placement (item 2)
    func testHoverBarSitsOutsideTheBubbleNeverOverText() {
        let bounds = NSRect(x: 0, y: 0, width: 600, height: 2000)
        let size = CGSize(width: 120, height: 28)
        for bubble in [NSRect(x: 300, y: 400, width: 280, height: 90),
                       NSRect(x: 30, y: 400, width: 540, height: 600),
                       NSRect(x: 300, y: 2, width: 280, height: 40)] {   // near the top edge
            let bar = HoverBarPlacement.outside(size: size, bubble: bubble, bounds: bounds)
            XCTAssertFalse(bar.intersects(bubble), "bar \(bar) covers bubble \(bubble)")
            XCTAssertGreaterThanOrEqual(bar.minX, bounds.minX)
            XCTAssertLessThanOrEqual(bar.maxX, bounds.maxX)
            XCTAssertGreaterThanOrEqual(bar.minY, bounds.minY)
            XCTAssertLessThanOrEqual(bar.maxY, bounds.maxY)
        }
    }

}
