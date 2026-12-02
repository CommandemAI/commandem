import XCTest
@testable import CommandemMenuBar

/// The top-right cluster lost its Usage and gear buttons and several
/// duplicate overflow rows (owner 2026-11-04). Source scans pin that each
/// removed entry is still reachable, and that the retired controls are gone.
final class TopRightClusterReachabilityTests: XCTestCase {
    private func source(_ name: String) throws -> String {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/\(name)")
        return try String(contentsOf: url, encoding: .utf8)
    }

    /// The text of `titlebarTrailingButtons` only, so unrelated mentions elsewhere don't count.
    private func trailing() throws -> String {
        let w = try source("CommandemWindow.swift")
        let start = try XCTUnwrap(w.range(of: "@ViewBuilder private var titlebarTrailingButtons"))
        let end = try XCTUnwrap(w.range(of: "@ViewBuilder private var titlebarCenterGroup", range: start.upperBound..<w.endIndex))
        return String(w[start.lowerBound..<end.lowerBound])
    }

    func testUsageAndGearButtonsAreGone() throws {
        let t = try trailing()
        XCTAssertFalse(t.contains(#"Image(systemName: "chart.bar")"#))
        XCTAssertFalse(t.contains(#"Image(systemName: "gearshape")"#))
        XCTAssertFalse(t.contains(#"Label("Usage""#))
        XCTAssertEqual(t.components(separatedBy: "Menu {").count - 1, 1, "only the overflow menu remains")
    }

    func testOverflowMenuStartsWithSettingsSection() throws {
        let t = try trailing()
        let order = ["ConfigurationDestination.profiles.title", "ConfigurationDestination.loadouts.title",
                     "ConfigurationDestination.security.title", #"Text("Settings…")"#]
        var last = t.startIndex
        for needle in order {
            let r = try XCTUnwrap(t.range(of: needle, range: last..<t.endIndex), needle)
            last = r.upperBound
        }
        XCTAssertFalse(t.contains("allSettings.title"), "label is Settings…, not All Settings")
        // Advanced sits at the bottom, directly above Guide and Keyboard shortcuts.
        let adv = try XCTUnwrap(t.range(of: "AdvancedOverflowSubmenu"))
        let guide = try XCTUnwrap(t.range(of: #"Label("Guide (help)…""#))
        let keys = try XCTUnwrap(t.range(of: #"Label("Keyboard shortcuts…""#))
        XCTAssertLessThan(adv.lowerBound, guide.lowerBound)
        XCTAssertLessThan(guide.lowerBound, keys.lowerBound)
        XCTAssertEqual(t[adv.upperBound..<guide.lowerBound].filter { $0 == "\n" }.count, 1,
                       "nothing between Advanced and Guide")
        XCTAssertFalse(t.contains("New project (guided)"), "guided new is not an overflow row")
        for moved in [#"Label("Discover recipes""#, "openWorkPane(.gitRollup)", "openWorkPane(.brief)",
                      "openWorkPane(.matrix)", "openWorkPane(.automations)"] {
            XCTAssertFalse(t.contains(moved), "\(moved) lives under Advanced")
        }
        // Settings section precedes the first non-settings row.
        XCTAssertLessThan(try XCTUnwrap(t.range(of: #"Text("Settings…")"#)).lowerBound,
                          try XCTUnwrap(t.range(of: "Week (weekly review)")).lowerBound)
    }

    func testRemovedOverflowRowsStayReachable() throws {
        let t = try trailing()
        // Removed from the overflow menu because a visible icon duplicates them.
        XCTAssertFalse(t.contains(#"Label("Plan""#))
        XCTAssertFalse(t.contains("ProductWorkspace.commandCenter.title"))
        XCTAssertFalse(t.contains("Inbox (approvals, review, notifications)"))
        let w = try source("CommandemWindow.swift")
        XCTAssertTrue(try source("CoreStageButtons.swift").contains(#"case .bridge: ProductWorkspace.bridge.systemImage"#), "Bridge icon")
        XCTAssertTrue(w.contains("Inbox: approvals, review, and notification history"), "Inbox icon")
        XCTAssertTrue(try source("CoreStageButtons.swift").contains(#"case .plan: "roadmapBoard""#), "Plan icon")
        XCTAssertTrue(w.contains("PaletteTable.rows.map"))
        XCTAssertTrue(PaletteTable.rows.contains(PaletteRow(title: "Plan", command: "roadmapBoard")))
        XCTAssertTrue(PaletteTable.rows.contains(PaletteRow(title: ProductWorkspace.bridge.title, command: "bridge")))
    }

    func testUsageRoutesToMonitorProvidersWithUsageDetails() throws {
        let w = try source("CommandemWindow.swift")
        XCTAssertTrue(PaletteTable.rows.contains(PaletteRow(title: "Provider usage", command: "usage")))
        XCTAssertTrue(w.contains(#"case "usage": openMonitor(.providers)"#))
        // Usage is now a work pane: the window mounts it in the .usage arm and
        // Monitor's "Usage details" hands off to it through the pane host.
        XCTAssertTrue(w.contains("case .usage:"))
        XCTAssertTrue(w.contains("UsageView(model: model"), "the usage view is still mounted")
        let m = try source("MonitorDialog.swift")
        XCTAssertTrue(m.contains(#"Button("Usage details""#))
        XCTAssertTrue(m.contains("paneHost.handoff(.pane(.usage))"))
        XCTAssertTrue(m.contains("scope == .providers"))
        // The palette command id and its shortcut slot are unchanged.
        let usage = try XCTUnwrap(KBCommandAction.palette.first { $0.id == "usage" })
        XCTAssertEqual(usage.command, "usage")
    }

    func testGlobalDisplayRenames() throws {
        let t = try trailing()
        XCTAssertTrue(t.contains(#"Label("All projects", systemImage: "rectangle.grid.2x2")"#))
        XCTAssertFalse(t.contains(#"Label("Home""#))
        XCTAssertEqual(KBCommandAction.palette.first { $0.id == "overview" }?.title, "All projects")
        XCTAssertFalse(t.contains(#"Label("Overview""#))
        XCTAssertTrue(t.contains(#"Label("Log""#))
        XCTAssertFalse(t.contains(#"Label("Activity log""#))
        // Command ids stay compatible.
        XCTAssertEqual(KBCommandAction.palette.first { $0.id == "overview" }?.command, "palette:overview")
    }

    func testEveryConfigurationDestinationStillHasAMenuAndWindowRoute() throws {
        let app = try source("CommandemApp.swift")
        XCTAssertTrue(app.contains("ConfigurationDestination.profiles.windowCommand"))
        XCTAssertTrue(app.contains("ConfigurationDestination.loadouts.windowCommand"))
        // All Settings is the Settings scene itself (Cmd-,); the window still routes its command.
        XCTAssertTrue(try source("CommandemWindow.swift").contains("ConfigurationDestination.allSettings.windowCommand"))
    }
}
