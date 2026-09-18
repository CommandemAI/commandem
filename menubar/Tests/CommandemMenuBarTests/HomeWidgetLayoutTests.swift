import XCTest
@testable import CommandemMenuBar

final class HomeWidgetLayoutTests: XCTestCase {
    func testLegacyLayoutAppendsDeclaredVisibilityAndPreservesChoices() {
        let legacy = HomeLayout(items: HomeWidgetRegistry.all.prefix(9).map { .init(id: $0.id) })
        let migrated = legacy.normalized()
        XCTAssertTrue(HomeWidgetRegistry.all.prefix(9).allSatisfy(\.defaultVisible))
        XCTAssertEqual(Array(migrated.items.suffix(3)), [
            .init(id: "inbox"), .init(id: "nextaction"), .init(id: "stalled", visible: false)
        ])
        var chosen = migrated
        chosen.toggle("stalled")
        chosen.toggle("inbox")
        XCTAssertEqual(chosen.normalized(), chosen)
        XCTAssertFalse(HomeLayout.migrate(legacyOrder: "fleet").mounted().contains { $0.id == "stalled" })
    }

    func testWaveTwoRenderAndPollingContract() throws {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let sources = root.appendingPathComponent("Sources/CommandemMenuBar")
        let home = try String(contentsOf: sources.appendingPathComponent("HomeCommandCenter.swift"), encoding: .utf8)
        let snapshot = try String(contentsOf: sources.appendingPathComponent("Snapshot.swift"), encoding: .utf8)
        for (name, id, state) in [("Inbox", "inbox", "inboxRows"), ("NextAction", "nextaction", "nextActionRows"), ("Stalled", "stalled", "stalledRows")] {
            let source = try String(contentsOf: sources.appendingPathComponent(name + "Widget.swift"), encoding: .utf8)
            XCTAssertFalse(source.contains("ForEach("))
            XCTAssertFalse(source.contains("LazyVStack"))
            XCTAssertFalse(source.contains(".task"))
            XCTAssertTrue(source.contains("Text(rows.map"))
            XCTAssertTrue(source.contains(".openURL"))
            XCTAssertTrue(home.contains("layout.mounted().contains(where: { $0.id == \"" + id + "\" }) else { return }"))
            XCTAssertTrue(home.contains("if next != " + state + " { " + state + " = next }"))
            XCTAssertTrue(snapshot.contains("shot(\"home-" + id + "\""))
        }
        XCTAssertTrue(home.contains("await pollFast()\n                await refreshInbox()\n                await refreshStalled()"))
        XCTAssertTrue(home.contains("if tick % 4 == 0 { await refreshUsage(); await refreshNextAction();"))
        let pane = try String(contentsOf: sources.appendingPathComponent("CommandemChatPane.swift"), encoding: .utf8)
        // Mount, project switch, and a live draft update must all consume the handoff.
        XCTAssertEqual(pane.components(separatedBy: "consumePendingDraft()").count - 1, 4)
    }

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
        XCTAssertEqual(decoded.mounted().map(\.id), ["flow", "fleet", "approvals", "chats", "messages", "memory", "branches", "usage", "inbox", "nextaction"])
        for item in layout.items where item.visible { layout.toggle(item.id) }
        XCTAssertTrue(layout.mounted().isEmpty)
    }

    func testNormalizeAndMigration() {
        let layout = HomeLayout(encoded: "unknown:true:wide,flow:false:compact,flow:true:wide").normalized()
        XCTAssertEqual(layout.items.count, HomeWidgetRegistry.all.count)
        XCTAssertEqual(layout.items.first, HomeLayout.Item(id: "flow", visible: false, size: .compact))
        XCTAssertEqual(layout.items.dropFirst().map(\.id), HomeWidgetRegistry.all.map(\.id).filter { $0 != "flow" })
        XCTAssertTrue(layout.items.dropFirst().allSatisfy { $0.visible == ($0.id != "stalled") && $0.size == .regular })
        XCTAssertEqual(layout.normalized(), layout)
        let migrated = HomeLayout.migrate(legacyOrder: "branches\nfleet\ngit\nfleet", legacyHidden: "memory,branches")
        XCTAssertEqual(Array(migrated.items.prefix(2).map(\.id)), ["branches", "fleet"])
        XCTAssertEqual(migrated.mounted().map(\.id), ["fleet", "committee", "approvals", "chats", "messages", "flow", "usage", "inbox", "nextaction"])
        XCTAssertEqual(HomeLayout.migrate(legacyOrder: ""), HomeLayout().normalized())
    }

    func testNativeMoveOffsetsAndMalformedEncoding() {
        var layout = HomeLayout().normalized()
        layout.move(from: IndexSet([0, 2]), to: layout.items.count)
        XCTAssertEqual(layout.items.suffix(2).map(\.id), ["fleet", "approvals"])
        layout.move(from: IndexSet([layout.items.count - 2, layout.items.count - 1]), to: 0)
        XCTAssertEqual(layout.items.prefix(2).map(\.id), ["fleet", "approvals"])
        XCTAssertEqual(HomeLayout(encoded: "fleet:yes:wide,chats:true:huge,bad").normalized(), HomeLayout().normalized())
    }
}
