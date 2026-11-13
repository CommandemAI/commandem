import Observation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class WindowPreferencesTests: XCTestCase {
    private final class ChangeCounter: @unchecked Sendable {
        private let lock = NSLock()
        private var count = 0
        func increment() { lock.withLock { count += 1 } }
        func read() -> Int { lock.withLock { count } }
    }

    private func isolatedDefaults() -> (UserDefaults, String) {
        let name = "commandem.tests.window-preferences.\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: name)!
        defaults.removePersistentDomain(forName: name)
        return (defaults, name)
    }

    func testDefaultsMatchRemovedAppStorageWrappers() {
        let (defaults, name) = isolatedDefaults()
        defer { defaults.removePersistentDomain(forName: name) }
        let prefs = WindowPreferences(defaults: defaults, observe: false)

        XCTAssertEqual(prefs.sidebarSingleClick, "open")
        XCTAssertEqual(prefs.sidebarDoubleClick, "sidebar-files")
        XCTAssertTrue(prefs.dualPaneDefault)
        XCTAssertEqual(prefs.defaultSecondPane, SecondPanePreference.defaultMode)
        XCTAssertEqual(prefs.paneSplit, 0.5)
        XCTAssertEqual(prefs.sidebarGroup, "status")
        XCTAssertEqual(prefs.sidebarStatusRaw, "action")
    }

    func testPropertyWritePersistsCompatibilityKey() {
        let (defaults, name) = isolatedDefaults()
        defer { defaults.removePersistentDomain(forName: name) }
        let prefs = WindowPreferences(defaults: defaults, observe: false)

        prefs.paneSplit = 0.63
        prefs.sidebarCollapsed = true

        XCTAssertEqual(defaults.double(forKey: "commandem.paneSplit"), 0.63)
        XCTAssertTrue(defaults.bool(forKey: "commandem.sidebarCollapsed"))
    }

    func testUnrelatedWritePublishesNothingButTrackedWriteStaysLive() {
        let (defaults, name) = isolatedDefaults()
        defer { defaults.removePersistentDomain(forName: name) }
        let prefs = WindowPreferences(defaults: defaults, observe: false)
        let changes = ChangeCounter()
        withObservationTracking {
            _ = prefs.sidebarCollapsed
        } onChange: {
            changes.increment()
        }

        defaults.set("noise", forKey: "commandem.unrelated.test-key")
        prefs.reloadChangedValues()
        XCTAssertEqual(changes.read(), 0, "an unrelated defaults write must not dirty the observed property")

        defaults.set(true, forKey: "commandem.sidebarCollapsed")
        prefs.reloadChangedValues()
        XCTAssertEqual(changes.read(), 1)
        XCTAssertTrue(prefs.sidebarCollapsed)
    }
}
