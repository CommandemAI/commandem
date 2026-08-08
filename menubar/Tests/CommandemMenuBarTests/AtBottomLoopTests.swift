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

// Follow mode must survive the oscillation guard. Debouncing BOTH directions
// broke it: a new message shifts layout, the sentinel briefly leaves the
// realized window (false, accepted), returns ~100ms later, and that recovery
// was refused inside the window -- so atBottom latched false and the
// transcript stopped auto-scrolling. Reported as "chats not automatically
// showing the newest messages".
final class AtBottomAsymmetryTests: XCTestCase {

    /// Mirrors ChatTranscriptView.setAtBottom: TRUE always accepted, FALSE
    /// debounced.
    private struct Gate {
        var value = true
        var changedAt = Date(timeIntervalSince1970: 0)
        let window: TimeInterval
        mutating func set(_ v: Bool, at t: Date) {
            guard v != value else { return }
            if v { changedAt = t; value = true; return }
            guard t.timeIntervalSince(changedAt) >= window else { return }
            changedAt = t; value = false
        }
    }

    func testRegainingThePinIsNeverDelayed() {
        var g = Gate(window: ChatTranscriptView.atBottomDebounce)
        let t0 = Date(timeIntervalSince1970: 1000)
        g.set(false, at: t0)                        // layout shift loses it
        XCTAssertFalse(g.value)
        g.set(true, at: t0.addingTimeInterval(0.1)) // returns fast
        XCTAssertTrue(g.value, "follow mode died: a fast recovery was refused")
    }

    func testLosingThePinIsStillDebounced() {
        var g = Gate(window: ChatTranscriptView.atBottomDebounce)
        let t0 = Date(timeIntervalSince1970: 1000)
        // Establish a RECENT change first -- set(true) on an already-true gate
        // is a no-op, so without this the debounce window has trivially
        // elapsed and the test proves nothing.
        g.set(false, at: t0)
        g.set(true, at: t0.addingTimeInterval(0.01))   // accepted (asymmetry)
        g.set(false, at: t0.addingTimeInterval(0.05))  // must be refused
        XCTAssertTrue(g.value, "a same-frame loss was accepted; the loop can resume")
    }

    // The oscillation needs a fast flip in BOTH directions to sustain, so
    // refusing only the fast FALSE still breaks it.
    func testOscillationStillCannotSustain() {
        var g = Gate(window: ChatTranscriptView.atBottomDebounce)
        var t = Date(timeIntervalSince1970: 1000)
        var falseFlips = 0
        for _ in 0..<40 {
            let before = g.value
            g.set(!g.value, at: t)
            if before && !g.value { falseFlips += 1 }
            t = t.addingTimeInterval(0.02)   // layout-speed
        }
        XCTAssertLessThanOrEqual(falseFlips, 4,
            "atBottom still oscillates at layout speed; the freeze can recur")
    }
}
