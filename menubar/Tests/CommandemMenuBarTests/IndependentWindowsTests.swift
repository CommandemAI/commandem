import AppKit
import XCTest
@testable import CommandemMenuBar

/// Mission "Independent windows": two main windows share one model and one
/// defaults store, and each must keep its own screen and project. These tests
/// build the shared state two windows see, offscreen (no window is shown or
/// activated).
@MainActor
final class IndependentWindowsTests: XCTestCase {
    private func isolatedDefaults() -> (UserDefaults, String) {
        let name = "commandem.tests.independent-windows.\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: name)!
        defaults.removePersistentDomain(forName: name)
        return (defaults, name)
    }

    /// Per-window navigation written by window A must not be pushed into B.
    func testNavigationPreferencesDoNotLiveSyncAcrossWindows() {
        let (defaults, name) = isolatedDefaults()
        defer { defaults.removePersistentDomain(forName: name) }
        let a = WindowPreferences(defaults: defaults, observe: false)
        let b = WindowPreferences(defaults: defaults, observe: false)

        a.lastSelectionRaw = "Alpha"
        a.lastSecondaryRaw = "Alpha"
        a.sidebarCollapsed = true
        a.paneSplit = 0.7
        a.paneSplitVertical = true
        a.focusGroup = "g1"
        // What the notification observer does in window B.
        b.reloadChangedValues()

        XCTAssertEqual(b.lastSelectionRaw, "", "project selection mirrored into the other window")
        XCTAssertEqual(b.lastSecondaryRaw, "")
        XCTAssertFalse(b.sidebarCollapsed, "sidebar collapse mirrored")
        XCTAssertEqual(b.paneSplit, 0.5, "split mirrored")
        XCTAssertFalse(b.paneSplitVertical)
        XCTAssertEqual(b.focusGroup, "")
        // The write still seeds the NEXT new window.
        XCTAssertEqual(WindowPreferences(defaults: defaults, observe: false).lastSelectionRaw, "Alpha")
    }

    /// App-wide preferences (Settings) still reach every window live.
    func testAppWidePreferencesStayLive() {
        let (defaults, name) = isolatedDefaults()
        defer { defaults.removePersistentDomain(forName: name) }
        let a = WindowPreferences(defaults: defaults, observe: false)
        let b = WindowPreferences(defaults: defaults, observe: false)
        a.sidebarSingleClick = "select"
        a.hiddenRaw = "Beta"
        a.dualPaneDefault = false
        b.reloadChangedValues()
        XCTAssertEqual(b.sidebarSingleClick, "select")
        XCTAssertEqual(b.hiddenRaw, "Beta")
        XCTAssertFalse(b.dualPaneDefault)
    }

    /// One shared command is addressed to exactly one of two windows.
    func testCommandRunsInOnlyTheTargetWindow() {
        let windowA: AnyObject = NSObject(), windowB: AnyObject = NSObject()
        let handlers: [AnyObject] = [windowA, windowB].filter {
            WindowCommandRoute.handles(window: $0, target: windowB)
        }
        XCTAssertEqual(handlers.count, 1)
        XCTAssertTrue(handlers.first === windowB)
        // Unknown window or target keeps the single-window behavior.
        XCTAssertTrue(WindowCommandRoute.handles(window: nil, target: windowB))
        XCTAssertTrue(WindowCommandRoute.handles(window: windowA, target: nil))
    }

    /// Cmd+N opens neutral; only the first window restores the last project.
    func testNewWindowDoesNotSeedFromSharedLastSelection() {
        XCTAssertTrue(WindowCommandRoute.seedsFromLastSelection(otherOpenWindows: 0))
        XCTAssertFalse(WindowCommandRoute.seedsFromLastSelection(otherOpenWindows: 1))
    }
}
