import XCTest
@testable import CommandemMenuBar

// DemotionCountdown is pure arithmetic deliberately factored out of
// DemotionCountdownBanner so the "ask"-mode countdown is testable without a
// live run loop, a real Task.sleep, or any CommandemChat/pane state --
// exactly the render-storm doctrine's "countdown state lives in a leaf
// view" rule made checkable.
final class DemotionCountdownTests: XCTestCase {
    func testRemainingCountsDownAndFloorsAtZero() {
        XCTAssertEqual(DemotionCountdown.remaining(total: 8, elapsed: 0), 8)
        XCTAssertEqual(DemotionCountdown.remaining(total: 8, elapsed: 1), 7)
        XCTAssertEqual(DemotionCountdown.remaining(total: 8, elapsed: 7.9), 1)
        XCTAssertEqual(DemotionCountdown.remaining(total: 8, elapsed: 8), 0)
        // Past expiry never goes negative, including a wildly overdue tick
        // (e.g. the app was asleep) -- the leaf view's own guard fires
        // onExpire exactly once regardless of how far past zero this reads.
        XCTAssertEqual(DemotionCountdown.remaining(total: 8, elapsed: 50), 0)
    }

    func testRemainingHonorsConfiguredTotal() {
        XCTAssertEqual(DemotionCountdown.remaining(total: 3, elapsed: 0), 3)
        XCTAssertEqual(DemotionCountdown.remaining(total: 30, elapsed: 29), 1)
    }

    @MainActor
    func testPendingDemotionIsPlainEquatableDisplayState() {
        // PendingDemotion carries no closures, no Date, nothing that would
        // make it compare unequal across identical decisions -- confirming
        // CommandemChat can set it exactly once per decision (never a
        // per-tick mutation) and SwiftUI's observation sees one change.
        let a = CommandemChat.PendingDemotion(tier: "simple", tierLabel: "simple request",
                                               workerLabel: "Sonnet", superLabel: "Opus",
                                               countdownSeconds: 8)
        let b = CommandemChat.PendingDemotion(tier: "simple", tierLabel: "simple request",
                                               workerLabel: "Sonnet", superLabel: "Opus",
                                               countdownSeconds: 8)
        XCTAssertEqual(a, b)
    }
}
