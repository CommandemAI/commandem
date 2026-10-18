import XCTest
import AppKit
@testable import CommandemMenuBar

/// Evidence-local proposal only. Run in the isolated XCTest process/private HOME;
/// this mutates its NSApplication icon, never the running owner's application.
@MainActor
final class MascotDockOverdueCallbackTests: XCTestCase {
    private func blockOnlyTestMainQueue() -> (DispatchTimeoutResult, TimeInterval) {
        let blockedAt = Date()
        let release = DispatchSemaphore(value: 0)
        DispatchQueue.global(qos: .userInitiated).asyncAfter(deadline: .now() + 0.75) {
            release.signal()
        }
        let released = release.wait(timeout: .now() + 5)
        return (released, Date().timeIntervalSince(blockedAt))
    }
    func testOverduePendingPaintCannotOverwriteANewerImmediatePaint() async {
        let app = NSApplication.shared
        app.finishLaunching()
        let oldIcon = app.applicationIconImage
        let gap: TimeInterval = 0.5
        MascotDock.resetForTesting(minGap: gap)
        defer {
            MascotDock.resetForTesting()
            app.applicationIconImage = oldIcon
        }

        MascotDock.apply(.quiet)
        XCTAssertEqual(MascotDock.appliedForTesting, .resting)
        let quietImage = app.applicationIconImage?.tiffRepresentation
        XCTAssertNotNil(quietImage, "INVALID: actual initial icon bytes unavailable")

        MascotDock.apply(.attention(1))
        XCTAssertEqual(MascotDock.appliedForTesting, .resting,
                       "INVALID delivery: attention must be queued before its gap elapses")
        XCTAssertEqual(app.applicationIconImage?.tiffRepresentation, quietImage,
                       "INVALID delivery: queuing must leave the actual image unchanged")

        // Deliberately block ONLY this test process's main thread. A background
        // signal lets real minGap expire without servicing its queued main callback.
        // This is an injected scheduler ordering, not a load/timing benchmark.
        let (released, blockedFor) = blockOnlyTestMainQueue()
        XCTAssertEqual(released, .success, "INVALID: background release did not arrive")
        XCTAssertGreaterThanOrEqual(blockedFor, gap,
                                    "INVALID: the real immediate eligibility gap did not elapse")
        XCTAssertEqual(MascotDock.appliedForTesting, .resting,
                       "INVALID: the old main callback must remain unserviced during blockage")

        MascotDock.apply(.working)
        XCTAssertEqual(MascotDock.appliedForTesting, .commanding,
                       "INVALID: new working input must paint through the immediate branch")
        let latestImage = app.applicationIconImage?.tiffRepresentation
        XCTAssertNotNil(latestImage, "INVALID: actual working icon bytes unavailable")
        XCTAssertNotEqual(latestImage, quietImage,
                          "INVALID: actual-icon comparison cannot discriminate these expressions")

        // The old callback deadline is already overdue. This later main-queue
        // sentinel explicitly delivers an opportunity to service it. No host
        // window, owner-app process, provider or operating-system input is used.
        let mainQueueServiced = expectation(description: "later main-queue sentinel serviced")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.1) {
            mainQueueServiced.fulfill()
        }
        await fulfillment(of: [mainQueueServiced], timeout: 5)

        XCTAssertEqual(MascotDock.appliedForTesting, .commanding,
                       "an overdue older request must not repaint alert over newer working")
        XCTAssertEqual(app.applicationIconImage?.tiffRepresentation, latestImage,
                       "the actual NSApplication icon must retain the latest immediate paint")
    }
}
