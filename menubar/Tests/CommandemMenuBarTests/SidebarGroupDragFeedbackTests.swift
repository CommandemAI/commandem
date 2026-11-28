import XCTest
@testable import CommandemMenuBar

// Drag feedback for sidebar group reorder: where the insertion line shows and
// where a drop lands are decided by these pure functions.
@MainActor
final class SidebarGroupDragFeedbackTests: XCTestCase {
    private let fb = "Ungrouped"
    private let shown = ["A", "B", "C", "Ungrouped"]

    func testOverHeaderInsertsBeforeThatGroup() {
        XCTAssertEqual(SidebarGroupOrder.slot(over: "B", lowerHalf: false, displayed: shown, fallback: fb), .before("B"))
        // The header half does not matter for a header drop: callers pass false.
    }

    func testOverRowsUpperHalfBeforeLowerHalfAfter() {
        XCTAssertEqual(SidebarGroupOrder.slot(over: "B", lowerHalf: false, displayed: shown, fallback: fb), .before("B"))
        XCTAssertEqual(SidebarGroupOrder.slot(over: "B", lowerHalf: true, displayed: shown, fallback: fb), .before("C"))
    }

    func testLowerHalfOfLastMovableGroupMeansEnd() {
        XCTAssertEqual(SidebarGroupOrder.slot(over: "C", lowerHalf: true, displayed: shown, fallback: fb), .end)
        XCTAssertEqual(SidebarGroupOrder.slot(over: "C", lowerHalf: true, displayed: ["A", "B", "C"], fallback: fb), .end)
    }

    func testFallbackAlwaysMeansEnd() {
        XCTAssertEqual(SidebarGroupOrder.slot(over: fb, lowerHalf: false, displayed: shown, fallback: fb), .end)
        XCTAssertEqual(SidebarGroupOrder.slot(over: fb, lowerHalf: true, displayed: shown, fallback: fb), .end)
    }

    func testRowHalfByIndex() {
        XCTAssertFalse(SidebarGroupOrder.lowerHalf(rowIndex: 0, count: 4))
        XCTAssertFalse(SidebarGroupOrder.lowerHalf(rowIndex: 1, count: 4))
        XCTAssertTrue(SidebarGroupOrder.lowerHalf(rowIndex: 2, count: 4))
        XCTAssertTrue(SidebarGroupOrder.lowerHalf(rowIndex: 3, count: 4))
        XCTAssertFalse(SidebarGroupOrder.lowerHalf(rowIndex: 0, count: 1), "a single row reads as the upper half")
    }

    func testNoOpSlotsShowNoLine() {
        // A dropped just before B, or before itself, changes nothing.
        XCTAssertTrue(SidebarGroupOrder.isNoOp("A", .before("B"), displayed: shown, fallback: fb))
        XCTAssertTrue(SidebarGroupOrder.isNoOp("A", .before("A"), displayed: shown, fallback: fb))
        XCTAssertTrue(SidebarGroupOrder.isNoOp("C", .end, displayed: shown, fallback: fb))
        XCTAssertFalse(SidebarGroupOrder.isNoOp("A", .before("C"), displayed: shown, fallback: fb))
        XCTAssertFalse(SidebarGroupOrder.isNoOp("A", .end, displayed: shown, fallback: fb))
    }

    func testApplyingSlotMatchesReordering() {
        XCTAssertEqual(SidebarGroupOrder.reordering("A", slot: .before("C"), displayed: shown, fallback: fb), ["B", "A", "C"])
        XCTAssertEqual(SidebarGroupOrder.reordering("A", slot: .end, displayed: shown, fallback: fb), ["B", "C", "A"])
        XCTAssertNil(SidebarGroupOrder.reordering(fb, slot: .end, displayed: shown, fallback: fb))
    }

    func testDragModelLifecycleWritesNothingUntilDrop() {
        let m = SidebarGroupDragModel()
        XCTAssertNil(m.dragging)
        m.begin(mode: .groups, name: "A")
        XCTAssertEqual(m.dragging?.name, "A")
        m.hover(.before("C"))
        XCTAssertEqual(m.slot, .before("C"))
        m.hover(nil)
        XCTAssertNil(m.slot)
        // A drop outside any target cancels: the model clears and nothing reorders.
        m.cancel()
        XCTAssertNil(m.dragging)
        XCTAssertNil(m.slot)
    }

    func testDragModelIgnoresWrongModeHover() {
        let m = SidebarGroupDragModel()
        m.begin(mode: .tags, name: "x")
        XCTAssertFalse(m.accepts(mode: .groups))
        XCTAssertTrue(m.accepts(mode: .tags))
        m.cancel()
    }
}
