import XCTest
@testable import CommandemMenuBar

@MainActor
final class BalancedHomeColumnsTests: XCTestCase {
    func testTallFirstSectionDoesNotHoldBackTheOtherColumn() {
        let plan = BalancedHomeColumns.assignment(
            heights: [300, 80, 100, 90], columns: 2, spacing: 12)

        XCTAssertEqual(plan.placements.map(\.column), [0, 1, 1, 1])
        XCTAssertEqual(plan.placements.map(\.y), [0, 0, 92, 204])
        XCTAssertEqual(plan.heights, [300, 294])
    }

    func testOneColumnPreservesSourceOrderAndSpacing() {
        let plan = BalancedHomeColumns.assignment(
            heights: [40, 60, 20], columns: 1, spacing: 8)

        XCTAssertEqual(plan.placements.map(\.column), [0, 0, 0])
        XCTAssertEqual(plan.placements.map(\.y), [0, 48, 116])
        XCTAssertEqual(plan.heights, [136])
    }

    func testEmptyConditionalSectionDoesNotCreateAGap() {
        let plan = BalancedHomeColumns.assignment(
            heights: [100, 0, 40], columns: 2, spacing: 10)

        XCTAssertEqual(plan.placements.map(\.column), [0, 1, 1])
        XCTAssertEqual(plan.placements.map(\.y), [0, 0, 0])
        XCTAssertEqual(plan.heights, [100, 40])
    }
}
