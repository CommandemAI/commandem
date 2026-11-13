import AppKit
import SwiftUI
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

    func testLastChatTabPreferenceDefaultsAndRoundTrips() throws {
        let name = "commandem.tests.tabfallback." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        XCTAssertEqual(ChatTabFallbackPrefs.mode(in: defaults), .roadmap)
        defaults.set("future-mode", forKey: ChatTabFallbackPrefs.key)
        XCTAssertEqual(ChatTabFallbackPrefs.mode(in: defaults), .roadmap)
        for mode in ChatTabFallbackPrefs.Mode.allCases {
            defaults.set(mode.rawValue, forKey: ChatTabFallbackPrefs.key)
            let reopened = try XCTUnwrap(ScratchDefaults(suiteName: name))
            XCTAssertEqual(ChatTabFallbackPrefs.mode(in: reopened), mode)
        }
        XCTAssertTrue(SettingsWindowView.resettableKeys.contains(ChatTabFallbackPrefs.key))
        for term in ["last tab", "last chat tab", "fallback", "roadmap"] {
            XCTAssertTrue(SettingsWindowView.matchesSection("chat-defaults", query: term))
        }
    }

    func testFallbackActionReadsLatestChoiceAndPreservesTheSoleConversation() throws {
        let name = "Fallback action fixture " + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
        // ISOLATION: ProjectViewState.tab's didSet writes ChatTabPrefs
        // (no injectable `defaults` parameter) via TestPrefsOverride --
        // armed with the SAME isolated suite so that side effect lands
        // there too, instead of the real UserDefaults.standard domain.
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: name)
        }
        let state = ProjectViewState(project: name)
        let sole = ChatTabStore.state(for: name)
        state.tab = .chat
        state.showLastChatTabFallback(in: defaults)
        XCTAssertEqual(state.tab, .overview)
        defaults.set("chat", forKey: ChatTabFallbackPrefs.key)
        XCTAssertEqual(state.tab, .overview, "Settings alone must not change the pane")
        state.showLastChatTabFallback(in: defaults)
        XCTAssertEqual(state.tab, .chat, "the next action must read the updated choice")
        XCTAssertEqual(ChatTabStore.state(for: name), sole, "fallback never closes or rekeys the sole tab")
    }

    func testSettingsFallbackControlSavesTheActualNativeSelection() async throws {
        let name = "commandem.tests.tabfallback.control." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        let _ = NSApplication.shared
        let host = NSHostingView(rootView:
            Form { Section("Conversation behavior") { ChatTabFallbackSetting() } }
                .formStyle(.grouped).defaultAppStorage(defaults)
                .frame(width: 520, height: 180))
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 520, height: 180),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = host
        window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil }
        try await Task.sleep(for: .milliseconds(200))
        host.layoutSubtreeIfNeeded()
        func segmentedControl(in view: NSView) -> NSSegmentedControl? {
            if let control = view as? NSSegmentedControl { return control }
            return view.subviews.lazy.compactMap { segmentedControl(in: $0) }.first
        }
        let control = try XCTUnwrap(segmentedControl(in: host))
        XCTAssertEqual(control.segmentCount, 2)
        XCTAssertEqual(control.label(forSegment: 0), "Show Overview")
        XCTAssertEqual(control.label(forSegment: 1), "Stay on Chat")
        XCTAssertEqual(control.selectedSegment, 0)
        XCTAssertTrue(control.isEnabled)
        control.selectedSegment = 1
        XCTAssertTrue(control.sendAction(control.action, to: control.target))
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(ChatTabFallbackPrefs.mode(in: defaults), .chat)
        host.layoutSubtreeIfNeeded()
        if let path = ProcessInfo.processInfo.environment["COMMANDEM_FALLBACK_CAPTURE"] {
            let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
            host.cacheDisplay(in: host.bounds, to: bitmap)
            let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
            try png.write(to: URL(fileURLWithPath: path + "-settings.png"), options: .withoutOverwriting)
        }
        control.selectedSegment = 0
        XCTAssertTrue(control.sendAction(control.action, to: control.target))
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(ChatTabFallbackPrefs.mode(in: defaults), .roadmap)
    }

    func testOpenSettingsSelectsSectionBeforeRaisingWindowCommand() {
        // ISOLATION: CommandemModel.openSettings writes "commandem.settingsTab"
        // via a bare UserDefaults.standard call (no injectable `defaults`
        // parameter) -- routed through TestPrefsOverride into an isolated
        // suite instead of racing other `swift test` processes on the real,
        // shared UserDefaults.standard domain.
        let key = "commandem.settingsTab"
        let suiteName = "commandem-open-settings-test-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }

        let model = CommandemModel()
        model.openSettings(.security)

        XCTAssertEqual(defaults.string(forKey: key), "security")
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
