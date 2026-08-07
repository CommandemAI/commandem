import XCTest
@testable import CommandemMenuBar

// The atBottom oscillation guard.
//
// The bottom sentinel reports visibility via onAppear/onDisappear, and the
// floating "Latest" button renders whenever !atBottom -- animated. Showing the
// button changes layout, which can push the sentinel back across the
// visibility boundary, flipping atBottom, toggling the button, forever.
// Measured mid-freeze: pane + composer menu both at 208/s, transcript at
// exactly 416/s (locked ratios = one driver), main wedged inside
// NSAnimationContext.runAnimationGroup -> NSHostingView.layout().
//
// The debounce is the fix, so its VALUE matters: too short and the loop
// survives (a layout round-trip is milliseconds), too long and a real scroll
// feels unresponsive.
final class AtBottomLoopTests: XCTestCase {

    // Must outlast a layout round-trip by a wide margin -- that is the whole
    // point. A few ms would let the oscillation right through.
    func testDebounceOutlastsALayoutPass() {
        XCTAssertGreaterThanOrEqual(ChatTranscriptView.atBottomDebounce, 0.1,
            "too short to break a layout-speed oscillation")
    }

    // But not so long that a genuine scroll-to-bottom feels laggy.
    func testDebounceStaysImperceptible() {
        XCTAssertLessThanOrEqual(ChatTranscriptView.atBottomDebounce, 0.5,
            "long enough for a real scroll to feel unresponsive")
    }

    // The guard's logic, stated independently of SwiftUI: a reversal inside
    // the window is dropped; one after it is accepted.
    func testReversalInsideWindowIsRejected() {
        let window = ChatTranscriptView.atBottomDebounce
        var value = true
        var changedAt = Date()

        func apply(_ v: Bool, at t: Date) -> Bool {
            guard v != value else { return false }
            guard t.timeIntervalSince(changedAt) >= window else { return false }
            changedAt = t; value = v
            return true
        }

        let t0 = changedAt
        // The oscillation: flips arriving a layout pass apart.
        XCTAssertFalse(apply(false, at: t0.addingTimeInterval(0.01)),
                       "a same-frame reversal must be rejected")
        XCTAssertFalse(apply(false, at: t0.addingTimeInterval(0.05)))
        // A real user scroll, well after the window.
        XCTAssertTrue(apply(false, at: t0.addingTimeInterval(window + 0.1)),
                      "a genuine scroll must still register")
        XCTAssertFalse(value)
    }

    // Re-asserting the SAME value is a no-op, never a state write -- a
    // redundant write would itself invalidate the view.
    func testSameValueIsNotAWrite() {
        var writes = 0
        var value = true
        func apply(_ v: Bool) { guard v != value else { return }; value = v; writes += 1 }
        apply(true); apply(true)
        XCTAssertEqual(writes, 0)
    }
}
