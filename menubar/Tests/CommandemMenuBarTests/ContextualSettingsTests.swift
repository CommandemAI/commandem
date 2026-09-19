import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ContextualSettingsTests: XCTestCase {
    func testSettingsSectionsHaveStableUniqueDestinations() {
        XCTAssertEqual(SettingsSection.allCases.map(\.rawValue), [
            "chat-defaults", "audio", "mobile", "agents", "work-modes", "appearance",
            "layout", "projects", "keyboard", "system",
        ])
        XCTAssertEqual(Set(SettingsSection.allCases.map(\.rawValue)).count,
                       SettingsSection.allCases.count)
        XCTAssertEqual(SettingsSection.mobile.title, "Mobile")
        XCTAssertEqual(SettingsSection.mobile.icon, "iphone")
    }

    func testOpenSettingsSelectsSectionBeforeRaisingWindowCommand() {
        let key = "commandem.settingsTab"
        let prior = UserDefaults.standard.object(forKey: key)
        defer {
            if let prior { UserDefaults.standard.set(prior, forKey: key) }
            else { UserDefaults.standard.removeObject(forKey: key) }
        }

        let model = CommandemModel()
        model.openSettings(.missions)

        XCTAssertEqual(UserDefaults.standard.string(forKey: key), "work-modes")
        XCTAssertEqual(model.pendingWindowCommand, "settings")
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
