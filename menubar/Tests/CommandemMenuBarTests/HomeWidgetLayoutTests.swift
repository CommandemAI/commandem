import XCTest
@testable import CommandemMenuBar

final class HomeWidgetLayoutTests: XCTestCase {
    func testLegacyLayoutAppendsDeclaredVisibilityAndPreservesChoices() {
        let legacy = HomeLayout(items: HomeWidgetRegistry.all.prefix(9).map { .init(id: $0.id) })
        let migrated = legacy.normalized()
        // All-projects Home redesign (Mission m-3e8cf49c): every widget is
        // opt-in, so a widget the saved layout has never seen is appended
        // HIDDEN, in registry order. The nine the legacy layout named keep
        // the visibility it saved.
        XCTAssertTrue(HomeWidgetRegistry.all.allSatisfy { !$0.defaultVisible })
        XCTAssertTrue(migrated.items.prefix(9).allSatisfy(\.visible))
        XCTAssertEqual(migrated.items.dropFirst(9).map(\.id), HomeWidgetRegistry.all.dropFirst(9).map(\.id))
        XCTAssertTrue(migrated.items.dropFirst(9).allSatisfy { !$0.visible })
        var chosen = migrated
        chosen.toggle("stalled")
        chosen.toggle("inbox")
        XCTAssertEqual(chosen.normalized(), chosen)
        XCTAssertTrue(chosen.items.first { $0.id == "stalled" }!.visible)
        XCTAssertFalse(chosen.items.first { $0.id == "inbox" }!.visible)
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
        XCTAssertTrue(home.contains("await pollFast()\n                await refreshInbox()"))
        XCTAssertTrue(home.contains("if tick % 4 == 0 { await refreshUsage(); await refreshDue(); await refreshNextAction(); await refreshStalled();"))
        XCTAssertTrue(home.contains("as: StalledWidgetEnvelope.self, timeout: 10)"))
        XCTAssertEqual(home.components(separatedBy: "await refreshStalled()").count - 1, 1)
        let pane = try String(contentsOf: sources.appendingPathComponent("CommandemChatPane.swift"), encoding: .utf8)
        // Mount, project switch, and a live draft update must all consume the handoff.
        XCTAssertEqual(pane.components(separatedBy: "consumePendingDraft()").count - 1, 4)
    }

    func testWaveTwoBMountAndDocumentContract() throws {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let sources = root.appendingPathComponent("Sources/CommandemMenuBar")
        let home = try String(contentsOf: sources.appendingPathComponent("HomeCommandCenter.swift"), encoding: .utf8)
        let snapshot = try String(contentsOf: sources.appendingPathComponent("Snapshot.swift"), encoding: .utf8)
        // Redesign: no widget is on by default. Repos, reminders, machine and
        // monitors are still READ every slow tick because the conditional chips
        // and the hygiene line need them (alwaysPolled); spend stays gated on
        // its own widget being mounted.
        for name in ["Repos", "Reminders", "Machine", "Monitors", "Spend"] {
            let id = name.lowercased()
            let source = try String(contentsOf: sources.appendingPathComponent(name + "Widget.swift"), encoding: .utf8)
            XCTAssertFalse(source.contains("ForEach("))
            XCTAssertFalse(source.contains("LazyVStack"))
            XCTAssertEqual(source.components(separatedBy: "Text(rows.map").count - 1, 1)
            if id == "spend" {
                XCTAssertTrue(home.contains("layout.mounted().contains(where: { $0.id == \"" + id + "\" }) else { return }"))
            } else {
                XCTAssertTrue(home.contains("guard !editingLayout, wants(\"" + id + "\") else { return }"))
                XCTAssertTrue(HomeFleetFeed.alwaysPolled.contains(id), "\(id) feeds a default Home element")
            }
            XCTAssertTrue(home.contains("if next != " + id + "Rows { " + id + "Rows = next }"))
            XCTAssertTrue(snapshot.contains("shot(\"home-" + id + "\""))
            XCTAssertFalse(HomeLayout().normalized().mounted().contains { $0.id == id },
                           "\(id) must be opt-in on a fresh layout")
        }
        XCTAssertTrue(home.contains("await refreshWaveTwoSlow(slowTick: tick / 4)"))
        XCTAssertTrue(home.contains("if SpendWidgetDocument.shouldRefresh(slowTick: slowTick) { await refreshSpend() }"))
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
        layout.toggle("flow")
        // "flow" sits at registry index 5 (fleet, committee, chats,
        // messages, memory, flow, ...). -5 moves it to the front.
        layout.move("flow", by: -5)
        layout.resize("fleet", to: .wide)
        let decoded = HomeLayout(encoded: layout.encoded).normalized()
        XCTAssertEqual(decoded, layout)
        XCTAssertEqual(decoded.items.first?.id, "flow")
        XCTAssertEqual(decoded.items.first { $0.id == "fleet" }?.size, .wide)
        // Everything is opt-in now: only what was switched on is mounted.
        XCTAssertEqual(decoded.mounted().map(\.id), ["flow", "committee"])
        for item in layout.items where item.visible { layout.toggle(item.id) }
        XCTAssertTrue(layout.mounted().isEmpty)
    }

    func testNormalizeAndMigration() {
        let layout = HomeLayout(encoded: "unknown:true:wide,flow:false:compact,flow:true:wide").normalized()
        XCTAssertEqual(layout.items.count, HomeWidgetRegistry.all.count)
        XCTAssertEqual(layout.items.first, HomeLayout.Item(id: "flow", visible: false, size: .compact))
        XCTAssertEqual(layout.items.dropFirst().map(\.id), HomeWidgetRegistry.all.map(\.id).filter { $0 != "flow" })
        XCTAssertTrue(layout.items.dropFirst().allSatisfy { item in item.visible == (HomeWidgetRegistry.all.first { $0.id == item.id }?.defaultVisible ?? false) && item.size == .regular })
        XCTAssertEqual(layout.normalized(), layout)
        let migrated = HomeLayout.migrate(legacyOrder: "branches\nfleet\ngit\nfleet", legacyHidden: "memory,branches")
        XCTAssertEqual(Array(migrated.items.prefix(4).map(\.id)), ["inbox", "nextaction", "branches", "fleet"])
        // branches was hidden by legacyHidden; the rest of the registry is
        // appended hidden (everything is opt-in).
        XCTAssertEqual(migrated.mounted().map(\.id), ["inbox", "nextaction", "fleet"])
        XCTAssertEqual(HomeLayout.migrate(legacyOrder: "").items.prefix(2).map(\.id), ["inbox", "nextaction"])
        let saved = HomeLayout(encoded: "branches:false:wide,fleet:true:compact").normalized()
        XCTAssertEqual(saved.items.prefix(2).map(\.id), ["branches", "fleet"])
        XCTAssertEqual(HomeLayout(encoded: saved.encoded).normalized(), saved)
    }

    // MARK: - Default-visibility migrations

    func testFreshDefaultsAreAllOptIn() {
        XCTAssertTrue(HomeLayout().normalized().mounted().isEmpty)
        // The widgets the redesign took off the page stay registered.
        let ids = Set(HomeWidgetRegistry.all.map(\.id))
        for id in ["reviewqueue", "buckets", "usageblock", "connectphone",
                   "committee", "flow", "memory", "repos", "usage"] {
            XCTAssertTrue(ids.contains(id), "\(id) must stay reachable as an opt-in widget")
        }
    }

    /// The pre-redesign default after migration 1: the 13 widgets that were on.
    private func oldDefaultLayout() -> HomeLayout {
        HomeLayout(items: HomeWidgetRegistry.all.map {
            .init(id: $0.id, visible: HomeLayout.preRedesignDefaultVisible.contains($0.id))
        })
    }

    func testMigrationOneStillTurnsOnTheNamedWidgetsOfACustomisedLayout() {
        // A customised layout (only fleet on; machine/monitors/spend hidden)
        // at version 0 still gets migration 1's three widgets, and is NOT
        // reset by migration 2.
        var old = HomeLayout().normalized()
        old.toggle("fleet")
        let (migrated, version) = old.migratingDefaultVisibility(fromStoredVersion: 0)
        XCTAssertEqual(version, HomeLayout.currentMigrationVersion)
        for id in ["fleet", "machine", "monitors", "spend"] {
            XCTAssertTrue(migrated.items.first { $0.id == id }!.visible, "\(id)")
        }
        XCTAssertFalse(migrated.items.first { $0.id == "stalled" }!.visible)
    }

    func testRedesignMigrationAppliesTheNewDefaultToAnUntouchedLayoutOnly() {
        var old = oldDefaultLayout()
        old.resize("fleet", to: .wide)
        old.move("usage", by: -3)
        let order = old.items.map(\.id)
        let (migrated, version) = old.migratingDefaultVisibility(fromStoredVersion: 1)
        XCTAssertEqual(version, HomeLayout.currentMigrationVersion)
        XCTAssertTrue(migrated.mounted().isEmpty, "an untouched pre-redesign layout adopts the new default")
        XCTAssertEqual(migrated.items.map(\.id), order, "order survives")
        XCTAssertEqual(migrated.items.first { $0.id == "fleet" }?.size, .wide, "sizes survive")
        // A version-0 install with the three hidden reaches the same result:
        // migration 1 turns them on, which makes the layout untouched.
        var v0 = oldDefaultLayout()
        for id in ["machine", "monitors", "spend"] { v0.toggle(id) }
        XCTAssertTrue(v0.migratingDefaultVisibility(fromStoredVersion: 0).layout.mounted().isEmpty)
    }

    func testRedesignMigrationLeavesACustomisedLayoutExactlyAsSaved() {
        var custom = oldDefaultLayout()
        custom.toggle("committee")        // hid one of the old defaults
        custom.toggle("stalled")          // and turned on a hidden one
        let (migrated, version) = custom.migratingDefaultVisibility(fromStoredVersion: 1)
        XCTAssertEqual(version, HomeLayout.currentMigrationVersion)
        // Migration 2 leaves it alone; migration 3 hides only the two cards
        // Needs you duplicates (here "stalled", which the user had turned on).
        var expected = custom
        expected.toggle("stalled")
        expected.toggle("inbox")
        XCTAssertEqual(migrated.items.map(\.id), custom.items.map(\.id))
        XCTAssertEqual(migrated.items.filter(\.visible).map(\.id),
                       custom.items.filter { $0.visible && !HomeLayout.coveredByNeedsYou.contains($0.id) }.map(\.id),
                       "a layout the user shaped keeps everything except the duplicated cards")
        _ = expected
    }

    func testMigrationsAreIdempotentAndAPostMigrationChoiceSurvives() {
        let (migrated, version) = oldDefaultLayout().migratingDefaultVisibility(fromStoredVersion: 1)
        let (again, version2) = migrated.migratingDefaultVisibility(fromStoredVersion: version)
        XCTAssertEqual(again, migrated)
        XCTAssertEqual(version2, version)
        // The user turns the Fleet card back on AFTER the migration ran; a
        // later launch reads the bumped version and must not undo it.
        var afterUser = migrated
        afterUser.toggle("fleet")
        let (final, finalVersion) = afterUser.migratingDefaultVisibility(fromStoredVersion: version)
        XCTAssertEqual(final, afterUser)
        XCTAssertEqual(finalVersion, version)
    }

    func testMigrationNeverInsertsAWidgetThatIsNotAlreadyPresent() {
        // A never-normalized layout that has not seen "monitors" at all.
        // Seeding a brand-new widget is normalized()'s job, not the
        // migration's.
        let minimal = HomeLayout(items: [.init(id: "fleet")])
        let (migrated, _) = minimal.migratingDefaultVisibility(fromStoredVersion: 0)
        XCTAssertEqual(migrated.items.map(\.id), ["fleet"])
    }

    func testNativeMoveOffsetsAndMalformedEncoding() {
        var layout = HomeLayout().normalized()
        layout.move(from: IndexSet([0, 2]), to: layout.items.count)
        // Registry index 2 is "chats" now that "approvals" was removed
        // from the registry 2026-10-28 (Option C, menu-redundancy audit).
        XCTAssertEqual(layout.items.suffix(2).map(\.id), ["fleet", "chats"])
        layout.move(from: IndexSet([layout.items.count - 2, layout.items.count - 1]), to: 0)
        XCTAssertEqual(layout.items.prefix(2).map(\.id), ["fleet", "chats"])
        XCTAssertEqual(HomeLayout(encoded: "fleet:yes:wide,chats:true:huge,bad").normalized(), HomeLayout().normalized())
    }
}
