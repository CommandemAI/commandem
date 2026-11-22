import XCTest
import SwiftUI
import AppKit
@testable import CommandemMenuBar

@MainActor
final class TerminalPersistenceTests: XCTestCase {
    private func suite() -> UserDefaults {
        let name = "commandem.test.terminalpersistence.\(UUID().uuidString)"
        let d = ScratchDefaults(suiteName: name)!
        addTeardownBlock { d.removePersistentDomain(forName: name) }
        return d
    }

    func testUnsetPreferenceIsOffForEveryone() {
        XCTAssertFalse(TerminalPersistence.keepsRunning(suite()), "migration: existing installs start unchecked")
    }

    func testOffSweepRunsCloseAllThroughTheExplicitClosePath() {
        var calls: [[String]] = []
        let ran = TerminalPersistence.sweepUnlessKept(defaults: suite()) { calls.append($0); return true }
        XCTAssertTrue(ran)
        XCTAssertEqual(calls, [["open", "--shell-session", "close-all", "--json"]])
    }

    func testOnRetainsHolders() {
        let d = suite(); d.set(true, forKey: TerminalPersistence.key)
        var calls = 0
        XCTAssertFalse(TerminalPersistence.sweepUnlessKept(defaults: d) { _ in calls += 1; return true })
        XCTAssertEqual(calls, 0)
    }

    func testQuitHookSweepsOncePerProcessWhenOff() {
        let registry = TerminalRegistry.isolatedForTesting()
        var calls = 0
        registry.sweepHoldersForQuit(defaults: suite()) { _ in calls += 1; return true }
        registry.sweepHoldersForQuit(defaults: suite()) { _ in calls += 1; return true }
        XCTAssertEqual(calls, 1, "willTerminate must not repeat the shouldTerminate sweep")
    }

    func testQuitHookKeepsHoldersWhenOn() {
        let d = suite(); d.set(true, forKey: TerminalPersistence.key)
        var calls = 0
        TerminalRegistry.isolatedForTesting().sweepHoldersForQuit(defaults: d) { _ in calls += 1; return true }
        XCTAssertEqual(calls, 0)
    }

    func testSettingsRowRendersUncheckedByDefault() throws {
        let d = suite()
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = d
        defer { TestPrefsOverride.active = prior }
        let host = NSHostingView(rootView: Form { TerminalPersistenceSettingsRow() }.formStyle(.grouped)
            .frame(width: 640, height: 140))
        host.frame = NSRect(x: 0, y: 0, width: 640, height: 140)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 640, height: 140),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = host; window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil }
        RunLoop.current.run(until: Date().addingTimeInterval(0.5)); host.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: bitmap)
        let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
        XCTAssertGreaterThan(png.count, 2000)
        if let dir = ProcessInfo.processInfo.environment["COMMANDEM_POST_TALK_RENDER_DIR"] {
            try png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("terminal-persistence-row.png"))
        }
        XCTAssertFalse(TerminalPersistence.keepsRunning(d))
    }
}
