import XCTest
@testable import CommandemMenuBar

final class AdvancedMenuTests: XCTestCase {
    private func source(_ name: String) throws -> String {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/\(name)")
        return try String(contentsOf: url, encoding: .utf8)
    }

    func testAdvancedHoldsTheSevenPowerSurfacesWithFrozenCommands() {
        XCTAssertEqual(AdvancedMenu.items.map(\.command),
                       ["automations", "experiments", "runner", "discover", "gitRollup", "brief", "allGraph"])
        XCTAssertEqual(AdvancedMenu.items.map(\.title),
                       [ProductWorkspace.automations.title, ProductWorkspace.experiments.title, "Runner settings",
                        "Discover recipes", ProductPaneName.gitAcrossProjects, ProductPaneName.standingDirectives,
                        ProductWorkspace.matrix.title])
        for item in AdvancedMenu.items {
            XCTAssertEqual(WorkPane.forCommand(item.command), item.pane, item.command)
        }
    }

    func testToolsMenuMirrorsAdvancedAndConfigureIsFoldedIntoTheAppMenu() throws {
        let app = try source("CommandemApp.swift")
        XCTAssertTrue(app.contains("AdvancedToolsSubmenu { run($0) }"))
        XCTAssertFalse(app.contains(#"CommandMenu("Configure")"#), "folded into the app menu")
        XCTAssertFalse(app.contains(#"Button("Runner Settings…")"#), "Runner moved out of Agents")
        let settings = try XCTUnwrap(app.range(of: "CommandGroup(after: .appSettings)"))
        let tail = String(app[settings.upperBound...].prefix(900))
        XCTAssertTrue(tail.contains("ConfigurationDestination.profiles.windowCommand"))
        XCTAssertTrue(tail.contains("ConfigurationDestination.security.windowCommand"))
    }

    func testSettingsAdvancedGroupHoldsInputAndSystemWithRawValuesUnchanged() {
        let advanced = SettingsWindowView.settingsGroups.first { $0.title == "Advanced" }
        XCTAssertEqual(advanced?.sections, [.keyboard, .system])
        XCTAssertEqual(SettingsSection.keyboard.rawValue, "keyboard")
        XCTAssertEqual(SettingsSection.system.rawValue, "system")
        XCTAssertEqual(SettingsSection.audio.rawValue, "audio", "the Audio deep link is untouched")
        let all = SettingsWindowView.settingsGroups.flatMap(\.sections)
        XCTAssertEqual(Set(all), Set(SettingsSection.allCases), "every section is in one group")
        XCTAssertEqual(all.count, Set(all).count)
    }

    func testNewGroupIsAButtonInsideManageGroups() throws {
        let m = try source("ManageGroups.swift")
        XCTAssertTrue(m.contains(#"Label("New group…""#))
        XCTAssertTrue(m.contains("CreateGroupView(model: model)"))
        let w = try source("CommandemWindow.swift")
        XCTAssertFalse(w.contains(#"Label("New group…", systemImage: "folder.badge.plus")"#),
                       "the sidebar options menu no longer carries New group")
    }

    func testCallersKeepTheirCommands() throws {
        XCTAssertEqual(WorkPane.gitRollup.command, "gitRollup")
        XCTAssertEqual(WorkPane.experiments.command, "experiments")
        XCTAssertTrue(try source("HomeVitals.swift").contains(#"command: "gitRollup""#))
        XCTAssertTrue(try source("HomeCommandCenter.swift").contains(#"pendingWindowCommand = "gitRollup""#))
    }
}
