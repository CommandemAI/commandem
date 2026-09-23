import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ContextualSettingsTests: XCTestCase {
    func testSettingsSectionsHaveStableUniqueDestinations() {
        XCTAssertEqual(SettingsSection.allCases.map(\.rawValue), [
            "agents", "work-modes", "security", "chat-defaults", "audio", "notifications", "appearance",
            "layout", "projects", "mobile", "keyboard", "system",
        ])
        XCTAssertEqual(Set(SettingsSection.allCases.map(\.rawValue)).count,
                       SettingsSection.allCases.count)
        XCTAssertEqual(SettingsSection.mobile.title, "Mobile")
        XCTAssertEqual(SettingsSection.mobile.icon, "iphone")
        XCTAssertEqual(SettingsSection.agents.icon, "person.crop.circle")
        XCTAssertEqual(SettingsSection.agents.title, "Profiles")
        XCTAssertEqual(SettingsSection.security.title, "Security")
        XCTAssertEqual(SettingsSection.security.icon, "shield.lefthalf.filled")
        XCTAssertEqual(SettingsSection.notifications.title, "Notifications")
        XCTAssertEqual(SettingsSection.notifications.icon, "bell.badge")
    }

    func testConfigurationDestinationsStaySmallAndDirect() {
        XCTAssertEqual(ConfigurationDestination.allCases.map(\.rawValue), [
            "profiles", "loadouts", "security", "all-settings",
        ])
        XCTAssertEqual(ConfigurationDestination.allCases.map(\.windowCommand), [
            "configure:profiles", "configure:loadouts", "configure:security",
            "configure:all-settings",
        ])
        XCTAssertEqual(ConfigurationDestination.profiles.title, "Profiles")
    }

    func testOpenSettingsSelectsSectionBeforeRaisingWindowCommand() {
        let key = "commandem.settingsTab"
        let prior = UserDefaults.standard.object(forKey: key)
        defer {
            if let prior { UserDefaults.standard.set(prior, forKey: key) }
            else { UserDefaults.standard.removeObject(forKey: key) }
        }

        let model = CommandemModel()
        model.openSettings(.security)

        XCTAssertEqual(UserDefaults.standard.string(forKey: key), "security")
        XCTAssertEqual(model.pendingWindowCommand, "settings")
    }

    func testOpenConfigurationRaisesStableWindowCommand() {
        let model = CommandemModel()
        model.openConfiguration(.profiles)
        XCTAssertEqual(model.pendingWindowCommand, "configure:profiles")
    }

    func testDeferredContextMenuStaysLazyAndRunsIndependentAction() {
        var builds = 0
        var fired = false
        let coordinator = DeferredMenu.Coordinator(
            items: { [.init(title: "Primary")] },
            contextItems: {
                builds += 1
                return [.init(title: "Settings…") { fired = true }]
            })

        XCTAssertEqual(builds, 0)
        let menu = coordinator.makeContextMenu()
        XCTAssertEqual(builds, 1)
        XCTAssertEqual(menu?.items.map(\.title), ["Settings…"])

        let item = try! XCTUnwrap(menu?.items.first)
        XCTAssertTrue(item.isEnabled)
        XCTAssertNotNil(item.action)
        _ = (item.target as? NSObject)?.perform(item.action, with: item)
        XCTAssertTrue(fired)
    }
}
