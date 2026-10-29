import XCTest
@testable import CommandemMenuBar

final class HomeWidgetLayoutTests: XCTestCase {
    func testLegacyLayoutAppendsDeclaredVisibilityAndPreservesChoices() {
        let legacy = HomeLayout(items: HomeWidgetRegistry.all.prefix(9).map { .init(id: $0.id) })
        let migrated = legacy.normalized()
        XCTAssertTrue(HomeWidgetRegistry.all.prefix(9).allSatisfy(\.defaultVisible))
        // "approvals" was removed from the registry 2026-10-28 (Option C,
        // menu-redundancy audit), so the first 9 registry entries now
        // include "inbox" itself (previously the 10th) -- it is no longer
        // part of the appended tail below.
        XCTAssertEqual(Array(migrated.items.dropFirst(9)), [
            .init(id: "nextaction"), .init(id: "stalled", visible: false),
            .init(id: "repos", visible: false), .init(id: "reminders", visible: false),
            // machine/monitors/spend default on since 2026-10-20 (owner decision).
            .init(id: "machine"), .init(id: "monitors"), .init(id: "spend")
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
        XCTAssertTrue(home.contains("await pollFast()\n                await refreshInbox()"))
        XCTAssertTrue(home.contains("if tick % 4 == 0 { await refreshUsage(); await refreshNextAction(); await refreshStalled();"))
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
        // machine/monitors/spend default ON since 2026-10-20 (owner decision);
        // repos/reminders are unaffected and stay default-hidden.
        let stillDefaultHidden: Set<String> = ["repos", "reminders"]
        for name in ["Repos", "Reminders", "Machine", "Monitors", "Spend"] {
            let id = name.lowercased()
            let source = try String(contentsOf: sources.appendingPathComponent(name + "Widget.swift"), encoding: .utf8)
            XCTAssertFalse(source.contains("ForEach("))
            XCTAssertFalse(source.contains("LazyVStack"))
            XCTAssertEqual(source.components(separatedBy: "Text(rows.map").count - 1, 1)
            XCTAssertTrue(home.contains("layout.mounted().contains(where: { $0.id == \"" + id + "\" }) else { return }"))
            XCTAssertTrue(home.contains("if next != " + id + "Rows { " + id + "Rows = next }"))
            XCTAssertTrue(snapshot.contains("shot(\"home-" + id + "\""))
            let isMounted = HomeLayout().mounted().contains { $0.id == id }
            XCTAssertEqual(isMounted, !stillDefaultHidden.contains(id),
                           "\(id) default-visibility is wrong: expected hidden=\(stillDefaultHidden.contains(id))")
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
        // "flow" sits at registry index 5 (fleet, committee, chats,
        // messages, memory, flow, ...) since "approvals" was removed from
        // the registry 2026-10-28 (Option C, menu-redundancy audit) --
        // it was index 6 before. -5 (not -6) moves it to the front.
        layout.move("flow", by: -5)
        layout.resize("fleet", to: .wide)
        let decoded = HomeLayout(encoded: layout.encoded).normalized()
        XCTAssertEqual(decoded, layout)
        XCTAssertEqual(decoded.items.first?.id, "flow")
        XCTAssertEqual(decoded.items.first { $0.id == "fleet" }?.size, .wide)
        // machine/monitors/spend default ON since 2026-10-20 and sit at the
        // tail of registry order (unmoved); stalled/repos/reminders stay
        // default-hidden. "approvals" was removed from the registry
        // 2026-10-28 (Option C, menu-redundancy audit) -- its function
        // merged into the "inbox" widget, renamed "Needs You".
        XCTAssertEqual(decoded.mounted().map(\.id), ["flow", "fleet", "chats", "messages", "memory",
                                                     "branches", "usage", "inbox", "nextaction",
                                                     "machine", "monitors", "spend"])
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
        // machine/monitors/spend default ON since 2026-10-20, appended at the
        // registry tail like the other not-explicitly-ordered widgets.
        // "approvals" was removed from the registry 2026-10-28 (Option C).
        XCTAssertEqual(migrated.mounted().map(\.id), ["inbox", "nextaction", "fleet", "committee",
                                                       "chats", "messages", "flow", "usage",
                                                       "machine", "monitors", "spend"])
        XCTAssertEqual(HomeLayout.migrate(legacyOrder: "").items.prefix(2).map(\.id), ["inbox", "nextaction"])
        let saved = HomeLayout(encoded: "branches:false:wide,fleet:true:compact").normalized()
        XCTAssertEqual(saved.items.prefix(2).map(\.id), ["branches", "fleet"])
        XCTAssertEqual(HomeLayout(encoded: saved.encoded).normalized(), saved)
    }

    // MARK: - Default-visibility migration (machine/monitors/spend on by
    // default, owner decision 2026-10-20)

    func testFreshDefaultsShowMachineMonitorsAndSpend() {
        let mounted = Set(HomeLayout().normalized().mounted().map(\.id))
        for id in ["machine", "monitors", "spend"] {
            XCTAssertTrue(mounted.contains(id), "\(id) should be visible on a brand-new layout")
        }
        // Unrelated still-default-hidden widgets are untouched.
        for id in ["stalled", "repos", "reminders"] {
            XCTAssertFalse(mounted.contains(id), "\(id) default visibility must not have changed")
        }
    }

    func testMigrationTurnsOnOnlyTheNamedStillHiddenWidgets() {
        // An "old" saved layout, as it would have been written before this
        // version: the three newly-defaulted widgets explicitly hidden,
        // alongside an unrelated widget (stalled) that was ALSO hidden and
        // must stay that way (it is not part of this migration's id set).
        // "stalled" is already default-hidden, so it needs no toggle here --
        // toggling an already-false widget would flip it TRUE, the opposite
        // of the "was already hidden" premise this test sets up.
        var old = HomeLayout().normalized()
        for id in ["machine", "monitors", "spend"] { old.toggle(id) }
        XCTAssertTrue(old.items.filter { ["machine", "monitors", "spend", "stalled"].contains($0.id) }
            .allSatisfy { !$0.visible })

        let (migrated, version) = old.migratingDefaultVisibility(fromStoredVersion: 0)
        XCTAssertEqual(version, HomeLayout.currentMigrationVersion)
        for id in ["machine", "monitors", "spend"] {
            XCTAssertTrue(migrated.items.first { $0.id == id }!.visible, "\(id) must be turned on")
        }
        XCTAssertFalse(migrated.items.first { $0.id == "stalled" }!.visible,
                       "a widget outside the named migration set must be left exactly as saved")
    }

    func testMigrationIsIdempotentOnASecondLaunch() {
        var old = HomeLayout().normalized()
        for id in ["machine", "monitors", "spend"] { old.toggle(id) }
        let (migrated, version) = old.migratingDefaultVisibility(fromStoredVersion: 0)

        // A second launch reads the PERSISTED version back (now 1) and must
        // not touch anything further, even though it re-runs the same call.
        let (again, version2) = migrated.migratingDefaultVisibility(fromStoredVersion: version)
        XCTAssertEqual(again, migrated)
        XCTAssertEqual(version2, version)
    }

    func testAnExplicitHideMadeAfterTheMigrationSurvivesALaterLaunch() {
        var old = HomeLayout().normalized()
        for id in ["machine", "monitors", "spend"] { old.toggle(id) }
        let (migrated, version) = old.migratingDefaultVisibility(fromStoredVersion: 0)
        XCTAssertTrue(migrated.items.first { $0.id == "monitors" }!.visible)

        // The user explicitly hides it again, AFTER the migration ran --
        // this is now an ordinary user preference, not a stale default.
        var afterUserHide = migrated
        afterUserHide.toggle("monitors")
        XCTAssertFalse(afterUserHide.items.first { $0.id == "monitors" }!.visible)

        // A later launch reads the already-bumped version (1) and must not
        // re-apply the migration and clobber the user's explicit choice.
        let (final, finalVersion) = afterUserHide.migratingDefaultVisibility(fromStoredVersion: version)
        XCTAssertEqual(final, afterUserHide, "a post-migration hide must never be reverted")
        XCTAssertEqual(finalVersion, version)
    }

    func testMigrationNeverInsertsAWidgetThatIsNotAlreadyPresent() {
        // A minimal, never-normalized layout that has simply never seen
        // "monitors" at all (distinct from having it present-and-hidden).
        // Seeding a brand-new widget is normalized()'s job (via
        // defaultVisible), not this migration's -- it must act only on
        // items already present.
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
