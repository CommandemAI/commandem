#if DEBUG
import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Separately admitted native representable calibration, not a full Window test.
/// Ordinary matching runs skip it. A skip never qualifies the binding instrument.
@MainActor
final class GuidedAppTestDriverWindowBindingTests: XCTestCase {
    func testInstalledDragAreaBindsHiddenOwnerAndRetiresOnDetach() throws {
        guard GuidedAppTestDriverSlice.enabled else {
            throw XCTSkip("Requires separately admitted isolated Guided live fixture environment")
        }
        _ = NSApplication.shared
        let visibleToken = UUID(), hiddenToken = UUID()
        let visible = NSWindow(contentRect: NSRect(x: -12000, y: -12000, width: 80, height: 40),
                               styleMask: [.borderless], backing: .buffered, defer: false)
        let hidden = NSWindow(contentRect: NSRect(x: -12100, y: -12000, width: 80, height: 40),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        visible.isReleasedWhenClosed = false; hidden.isReleasedWhenClosed = false
        let visibleHost = NSHostingView(rootView: WindowDragArea(appTestDriverGeneration: visibleToken))
        let hiddenHost = NSHostingView(rootView: WindowDragArea(appTestDriverGeneration: hiddenToken))
        defer {
            visible.contentView = nil; hidden.contentView = nil
            visible.close(); hidden.close()
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            withExtendedLifetime((visibleHost, hiddenHost, visible, hidden)) {}
        }
        visible.contentView = visibleHost; hidden.contentView = hiddenHost
        visible.setIsVisible(true); hidden.setIsVisible(true)
        visibleHost.layoutSubtreeIfNeeded(); hiddenHost.layoutSubtreeIfNeeded()
        // A single bounded lifecycle drain, no repeating readiness poll.
        RunLoop.main.run(until: Date().addingTimeInterval(0.1))
        guard GuidedAppTestDriverSlice.owns(window: visible, generation: visibleToken),
              GuidedAppTestDriverSlice.owns(window: hidden, generation: hiddenToken) else {
            XCTFail("INVALID: actual mounted drag-area binding was not installed"); return
        }
        XCTAssertFalse(visible.isKeyWindow)
        XCTAssertFalse(hidden.isKeyWindow)
        hidden.orderOut(nil)
        XCTAssertFalse(hidden.isVisible)
        XCTAssertTrue(GuidedAppTestDriverSlice.owns(window: hidden, generation: hiddenToken))
        XCTAssertFalse(GuidedAppTestDriverSlice.owns(window: visible, generation: hiddenToken),
                       "Hidden installed owner must not borrow the visible capture host")
        hidden.contentView = nil
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        XCTAssertNil(GuidedAppTestDriverSlice.boundWindow(generation: hiddenToken))
        XCTAssertTrue(GuidedAppTestDriverSlice.owns(window: visible, generation: visibleToken))
    }
}
#endif
