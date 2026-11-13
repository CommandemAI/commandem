import XCTest
@testable import CommandemMenuBar

final class PrefsMigrationTests: XCTestCase {
    // A throwaway defaults suite so the test never touches the real domain.
    private func scratch() -> UserDefaults {
        let d = ScratchDefaults(suiteName: "PrefsMigrationTests-\(UUID().uuidString)")!
        return d
    }

    // The bug: a stale, divergent window-frame key ("CommandemMainWindow",
    // far-right position) plus Polaris-era keys competed with SwiftUI's own
    // "commandem-main" key, so the window opened off-position. reconcile drops
    // the stale keys and KEEPS the live one.
    func testReconcileDropsStaleFrameKeysKeepsLive() {
        let d = scratch()
        d.set("3413 99 1707 1311 0 0 5120 1410", forKey: "NSWindow Frame CommandemMainWindow")
        d.set("1706 99 1708 1311 0 0 5120 1410", forKey: "NSWindow Frame PolarisMainWindow")
        // The STALE BARE key the old manual autosaver wrote (default size) -> drop.
        d.set("2020 414 1080 680 0 0 5120 1410", forKey: "NSWindow Frame commandem-main")
        d.set("[]", forKey: "NSSplitView Subview Frames polaris-main, SidebarNavigationSplitView")
        d.set("[]", forKey: "NSSplitView Subview Frames commandem-main, SidebarNavigationSplitView")
        // SwiftUI's REAL per-instance frame key (the user's resized window) -> KEEP.
        d.set("1706 99 1708 1311 0 0 5120 1410", forKey: "NSWindow Frame commandem-main-AppWindow-1")
        // An unrelated window's frame must be untouched.
        d.set("2287 690 640 450 0 0 5120 1410", forKey: "NSWindow Frame com_apple_SwiftUI_Settings_window")

        PrefsMigration.reconcileWindowFrames(d)

        XCTAssertNil(d.object(forKey: "NSWindow Frame CommandemMainWindow"), "stale manual key dropped")
        XCTAssertNil(d.object(forKey: "NSWindow Frame PolarisMainWindow"), "stale Polaris key dropped")
        XCTAssertNil(d.object(forKey: "NSSplitView Subview Frames polaris-main, SidebarNavigationSplitView"),
                     "stale Polaris split key dropped")
        XCTAssertNil(d.object(forKey: "NSWindow Frame commandem-main"),
                     "the stale BARE commandem-main (default size) is dropped")
        XCTAssertNil(d.object(forKey: "NSSplitView Subview Frames commandem-main, SidebarNavigationSplitView"),
                     "the stale bare split key is dropped")
        XCTAssertNotNil(d.object(forKey: "NSWindow Frame commandem-main-AppWindow-1"),
                        "SwiftUI's REAL per-instance frame (the resized window) is KEPT")
        XCTAssertNotNil(d.object(forKey: "NSWindow Frame com_apple_SwiftUI_Settings_window"),
                        "an unrelated window's frame is untouched")
    }

    // It must run ONCE. A second run (or a later launch) must NOT wipe a frame
    // the user has since saved -- otherwise persistence would never stick.
    func testReconcileIsOneShot() {
        let d = scratch()
        d.set("1 2 3 4 0 0 5120 1410", forKey: "NSWindow Frame CommandemMainWindow")
        PrefsMigration.reconcileWindowFrames(d)              // first run: drops it
        XCTAssertNil(d.object(forKey: "NSWindow Frame CommandemMainWindow"))

        // Simulate the user (or SwiftUI) re-saving a frame under a would-be-stale
        // name AFTER the one-shot ran; a second reconcile must leave it alone.
        d.set("9 9 9 9 0 0 5120 1410", forKey: "NSWindow Frame CommandemMainWindow")
        PrefsMigration.reconcileWindowFrames(d)              // guarded: no-op
        XCTAssertNotNil(d.object(forKey: "NSWindow Frame CommandemMainWindow"),
                        "the one-shot flag prevents re-wiping on later launches")
    }
}
