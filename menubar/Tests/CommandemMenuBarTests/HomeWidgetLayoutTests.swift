import XCTest
@testable import CommandemMenuBar

final class HomeWidgetLayoutTests: XCTestCase {
    func testWideWidgetsReserveBothColumns() {
        let plan = BalancedHomeColumns.assignment(heights: [100, 40, 60, 30],
            columns: 2, spacing: 10, wide: [false, false, true, false])
        XCTAssertEqual(plan.placements.map(\.column), [0, 1, 0, 0])
        XCTAssertEqual(plan.placements.map(\.y), [0, 0, 110, 180])
        XCTAssertEqual(plan.heights, [210, 170])
        let narrow = BalancedHomeColumns.assignment(heights: [100, 40, 60],
            columns: 1, spacing: 10, wide: [false, true, false])
        XCTAssertEqual(narrow.placements.map(\.y), [0, 110, 160])
    }

    func testRoundTripAndMountedOrder() {
        var layout = HomeLayout().normalized()
        layout.toggle("committee")
        layout.move("flow", by: -6)
        layout.resize("fleet", to: .wide)
        let decoded = HomeLayout(encoded: layout.encoded).normalized()
        XCTAssertEqual(decoded, layout)
        XCTAssertEqual(decoded.items.first?.id, "flow")
        XCTAssertEqual(decoded.items.first { $0.id == "fleet" }?.size, .wide)
        XCTAssertEqual(decoded.mounted().map(\.id), ["flow", "fleet", "approvals", "chats", "messages", "memory", "branches", "usage"])
        for item in layout.items where item.visible { layout.toggle(item.id) }
        XCTAssertTrue(layout.mounted().isEmpty)
    }

    func testNormalizeAndMigration() {
        let layout = HomeLayout(encoded: "unknown:true:wide,flow:false:compact,flow:true:wide").normalized()
        XCTAssertEqual(layout.items.count, HomeWidgetRegistry.all.count)
        XCTAssertEqual(layout.items.first, HomeLayout.Item(id: "flow", visible: false, size: .compact))
        XCTAssertEqual(layout.items.dropFirst().map(\.id), HomeWidgetRegistry.all.map(\.id).filter { $0 != "flow" })
        XCTAssertTrue(layout.items.dropFirst().allSatisfy { $0.visible && $0.size == .regular })
        XCTAssertEqual(layout.normalized(), layout)
        let migrated = HomeLayout.migrate(legacyOrder: "branches\nfleet\ngit\nfleet", legacyHidden: "memory,branches")
        XCTAssertEqual(Array(migrated.items.prefix(2).map(\.id)), ["branches", "fleet"])
        XCTAssertEqual(migrated.mounted().map(\.id), ["fleet", "committee", "approvals", "chats", "messages", "flow", "usage"])
        XCTAssertEqual(HomeLayout.migrate(legacyOrder: ""), HomeLayout().normalized())
    }

    func testNativeMoveOffsetsAndMalformedEncoding() {
        var layout = HomeLayout().normalized()
        layout.move(from: IndexSet([0, 2]), to: layout.items.count)
        XCTAssertEqual(layout.items.suffix(2).map(\.id), ["fleet", "approvals"])
        layout.move(from: IndexSet([7, 8]), to: 0)
        XCTAssertEqual(layout.items.prefix(2).map(\.id), ["fleet", "approvals"])
        XCTAssertEqual(HomeLayout(encoded: "fleet:yes:wide,chats:true:huge,bad").normalized(), HomeLayout().normalized())
    }
}
