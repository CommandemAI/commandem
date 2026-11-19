import XCTest
import AppKit
@testable import CommandemMenuBar

@MainActor
final class MenuResponsivenessTests: XCTestCase {
    private func coordinator(_ fired: @escaping () -> Void) -> DeferredMenu.Coordinator {
        DeferredMenu.Coordinator(items: { [.init(title: "Pick", action: fired)] }, contextItems: nil)
    }

    // Menu items hold their target weakly. A choice must still fire when the
    // coordinator rebuilt (or lost) its handler list after the menu was shown,
    // which is what an open menu sees when SwiftUI re-renders or the catalog
    // refresh replaces items underneath it.
    func testAChoiceStillFiresAfterTheCoordinatorRebuildsItsHandlers() {
        var count = 0
        let c = coordinator { count += 1 }
        let shown = c.makePrimaryMenu()
        _ = c.makePrimaryMenu()                 // clears the handler list the first menu relied on
        shown.performActionForItem(at: 0)
        XCTAssertEqual(count, 1, "the shown menu's choice must not depend on the coordinator's handler list")
    }

    func testAChoiceStillFiresAfterTheCoordinatorIsReleased() {
        var count = 0
        var c: DeferredMenu.Coordinator? = coordinator { count += 1 }
        let shown = c!.makePrimaryMenu()
        c = nil
        shown.performActionForItem(at: 0)
        XCTAssertEqual(count, 1)
    }

    // MARK: hit-test instrument

    func testTheHitLoggerIsRateLimitedButReportsAChangedPicture() {
        var limiter = MouseHitLogger.Limiter(minInterval: 2)
        let t0 = Date(timeIntervalSince1970: 1000)
        XCTAssertTrue(limiter.shouldLog(chain: "A", now: t0))
        XCTAssertFalse(limiter.shouldLog(chain: "A", now: t0.addingTimeInterval(1)), "same chain inside the interval")
        XCTAssertTrue(limiter.shouldLog(chain: "B", now: t0.addingTimeInterval(1.1)), "a different hit view is news")
        XCTAssertTrue(limiter.shouldLog(chain: "B", now: t0.addingTimeInterval(4)), "after the interval")
    }

    func testDescribeNamesTheHitViewAndItsAncestors() {
        let parent = NSView(frame: NSRect(x: 0, y: 0, width: 200, height: 100))
        let child = NSButton(frame: NSRect(x: 10, y: 5, width: 60, height: 20))
        parent.addSubview(child)
        let text = MouseHitLogger.describe(child)
        XCTAssertTrue(text.hasPrefix("NSButton(60x20@10,5) < NSView(200x100@0,0)"), text)
        XCTAssertEqual(MouseHitLogger.describe(nil), "none")
    }
}
