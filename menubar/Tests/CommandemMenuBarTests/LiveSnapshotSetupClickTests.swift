import AppKit
import XCTest
@testable import CommandemMenuBar

/// Models NSControlTrackMouse: a window whose mouse-down handler runs a
/// tracking loop that pulls events from the application's queue and returns
/// only once it has pulled the matching mouse-up.
private final class TrackingWindow: NSWindow {
    var appQueue: [NSEvent] = []
    var upDelivered = false
    var downReturnedWithoutUp = false

    override func sendEvent(_ event: NSEvent) {
        switch event.type {
        case .leftMouseDown:
            // A deadlock shows as a failure after 1s instead of hanging.
            let deadline = Date().addingTimeInterval(1)
            while !upDelivered, Date() < deadline {
                if let next = appQueue.first, next.type == .leftMouseUp {
                    appQueue.removeFirst()
                    upDelivered = true
                } else {
                    RunLoop.current.run(mode: .default, before: Date().addingTimeInterval(0.01))
                }
            }
            if !upDelivered { downReturnedWithoutUp = true }
        default: break
        }
    }
}

@MainActor
final class LiveSnapshotSetupClickTests: XCTestCase {
    func testDoneClickIsPostedNotSentSynchronously() throws {
        let window = TrackingWindow(contentRect: NSRect(x: 0, y: 0, width: 200, height: 100),
                                    styleMask: [.titled], backing: .buffered, defer: true)
        try LiveSnapshot.pressObservedSetupDone(NSPoint(x: 50, y: 50), in: window) {
            window.appQueue.append($0)
        }
        XCTAssertEqual(window.appQueue.map(\.type), [.leftMouseDown, .leftMouseUp],
                       "SETUP_DONE_CLICK_MUST_POST_BOTH_EVENTS_BEFORE_RETURNING")
        // The run loop later delivers the down; its tracking finds the up queued.
        let down = window.appQueue.removeFirst()
        window.sendEvent(down)
        XCTAssertFalse(window.downReturnedWithoutUp, "SETUP_DONE_CLICK_MUST_NOT_DEADLOCK_TRACKING")
        XCTAssertTrue(window.upDelivered)
    }
}
