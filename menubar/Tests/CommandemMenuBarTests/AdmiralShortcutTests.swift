import AppKit
import Carbon.HIToolbox
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class AdmiralShortcutTests: XCTestCase {
    func testRegistersDefaultWithOneModifierAndRoutesToAdmiral() {
        let chord = AdmiralShortcutChord.defaultChord
        XCTAssertEqual(chord, .optionSpace)
        guard let chord else { return }
        let status = GlobalHotKey.registerAdmiral(chord) { key, modifiers, id in
            XCTAssertEqual(key, UInt32(kVK_Space))
            XCTAssertEqual(modifiers, UInt32(optionKey))
            XCTAssertEqual(GlobalHotKey.notification(for: id), .commandemOpenAdmiral)
            return noErr
        }
        XCTAssertEqual(status, noErr)

        var events: [String] = []
        AdmiralShortcutRoute.open(setCommand: { events.append($0) }, raiseWindow: { events.append("raise-window") })
        XCTAssertEqual(events, [AdmiralShortcutRoute.focusCommand, "raise-window"])
    }

    func testRejectsAppMenuAndConfiguredShortcutCollisions() {
        let chord = AdmiralShortcutChord.optionSpace
        XCTAssertTrue(chord.conflicts(with: KeyBinding(key: "space", opt: true)))
        XCTAssertFalse(chord.conflicts(with: KeyBinding(key: "space", cmd: true, opt: true)))
        let menu = NSMenu()
        let item = NSMenuItem(title: "A command", action: nil, keyEquivalent: " ")
        item.keyEquivalentModifierMask = .option
        menu.addItem(item)
        XCTAssertTrue(chord.conflicts(in: menu))
        item.keyEquivalentModifierMask = [.option, .shift]
        XCTAssertFalse(chord.conflicts(in: menu))
    }

    func testExplicitOffPersistsAcrossSettingsInstances() throws {
        let suite = "admiral-shortcut-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let settings = AdmiralShortcutSettings(defaults: defaults)
        settings.select(nil)
        XCTAssertNil(AdmiralShortcutSettings(defaults: defaults).selection)
        settings.select(.commandEscape)
        XCTAssertEqual(AdmiralShortcutSettings(defaults: defaults).selection, .commandEscape)
    }

    func testBadgeTracksUnreadActiveAlertIDsAndMenusShowChord() {
        let store = AdmiralStepsStore()
        var queue = AdmiralStepQueue.empty
        queue.alerts = [.init(id: "issue", title: "Open issue", detail: nil, lane: nil, project: nil, since: nil, actions: [])]
        store.setQueueForPreview(queue)
        XCTAssertEqual(AdmiralMenuItemLabel.title(unread: store.unreadAlertCount, shortcut: .optionSpace),
                       "Admiral (1)  ⌥Space")
        store.markAlertsRead()
        XCTAssertEqual(store.unreadAlertCount, 0)
        store.setQueueForPreview(queue)
        XCTAssertEqual(store.unreadAlertCount, 0)
        store.setQueueForPreview(.empty)
        store.setQueueForPreview(queue)
        XCTAssertEqual(store.unreadAlertCount, 1)
    }

    func testShortcutSnapshotCasesCoverSettingsAndMenu() throws {
        let suite = "admiral-shortcut-snapshot-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let settings = AdmiralShortcutSettings(defaults: defaults)
        for appearance in [ColorScheme.light, .dark] {
            let settingsImage = ImageRenderer(content: AdmiralShortcutSettingsRow(settings: settings)
                .environment(\.colorScheme, appearance).frame(width: 410, height: 110))
            XCTAssertEqual(try XCTUnwrap(settingsImage.cgImage).width, 410)
            let menuImage = ImageRenderer(content: AdmiralMenuItemLabel(unread: 3, shortcut: .optionSpace)
                .environment(\.colorScheme, appearance).frame(width: 260, height: 70))
            XCTAssertEqual(try XCTUnwrap(menuImage.cgImage).width, 260)
        }
        for scheme in ["light", "dark"] {
            XCTAssertTrue(AdmiralSnapshotCatalog.names.contains("admiral-shortcut-settings-\(scheme).png"))
            XCTAssertTrue(AdmiralSnapshotCatalog.names.contains("admiral-shortcut-menu-\(scheme).png"))
        }
    }
}
