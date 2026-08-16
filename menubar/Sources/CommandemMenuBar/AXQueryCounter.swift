import AppKit
import SwiftUI

// COUNT WHAT IS ACTUALLY HAPPENING, instead of inferring it from a permissions
// list (phase 170).
//
// WHY THIS REPLACES AN INFERENCE. The freeze campaign concluded that an attached
// accessibility client is the dominant amplifier (5/6 arms wedged with one
// attached vs 1/6 without, p=0.04). It then tried to name the client from the
// TCC grant list -- and that reasoning was WRONG, because kTCCServiceAccessibility
// gates TWO different capabilities behind one permission:
//
//   * INPUT-EVENT monitoring (CGEventTap: keystroke/mouse counting) -- what a
//     tool like WhatPulse actually needs. It never reads our view tree.
//   * AXUIElement TREE TRAVERSAL -- what a window manager (Magnet), a screen
//     reader, or an automation agent needs. THIS is what costs us main-thread
//     time.
//
// A grant cannot distinguish them, so the grant list names suspects, not causes.
// The only way to settle it is to count the requests that actually arrive.
//
// WHAT THIS ANSWERS THAT NO INFERENCE CAN:
//   1. Is ANYTHING traversing this app at all? (rate > 0)
//   2. Does traversal spike around wedges? (the ax= field on STALL/HANG lines)
//   3. WHICH app is doing it -- as a 60-second experiment the owner can run
//      alone: revoke one app's Accessibility, watch the rate, restore it.
//
// COST DISCIPLINE: this must never become the cost it measures. Each intercept
// is one atomic increment (the RenderWatch.tick class, ~20-50ns) and nothing
// else -- no allocation, no string work, no logging on the hot path.
//
// ATTRIBUTION, stated honestly: macOS passes NO caller identity into these
// callbacks. There is no supported way to ask "who is asking". So this counts
// VOLUME only; naming the caller is done separately and by sampling (see
// RenderWatch's wedge-time AX-caller sampling), never guessed here.
enum AXQueryCounter {
    private static let lock = NSLock()
    private static var total: UInt64 = 0
    private static var lastSampleTotal: UInt64 = 0

    /// Bump. Called from AppKit's accessibility callbacks on the main thread.
    /// Deliberately trivial -- see the cost note above.
    @inline(__always)
    static func bump() {
        lock.lock()
        total &+= 1
        lock.unlock()
    }

    /// Lifetime count of intercepted accessibility requests.
    static var lifetime: UInt64 {
        lock.lock(); defer { lock.unlock() }
        return total
    }

    /// Requests since the previous call, for the background sampler's per-second
    /// rate. Reading RESETS the window, so exactly one consumer may sample it
    /// (RenderWatch's 1s tick).
    static func drainSinceLastSample() -> UInt64 {
        lock.lock(); defer { lock.unlock() }
        let d = total &- lastSampleTotal
        lastSampleTotal = total
        return d
    }

    /// The most recent per-second rate, plus a short rolling history.
    ///
    /// THE HISTORY IS LOAD-BEARING, and the first live test is why. During a
    /// wedge the instantaneous rate collapses to 0 BY CONSTRUCTION: AX requests
    /// are serviced on our main thread, so a client waiting on a wedged app
    /// completes nothing and the counter stops advancing. Reading `+0/s` at a
    /// wedge as "nothing was traversing us" would therefore be exactly backwards
    /// -- it is the signature of a client BLOCKED on us. The informative number
    /// is the rate in the seconds BEFORE main went down, so a wedge line reports
    /// both: the current rate and the recent peak.
    private static var rate: UInt64 = 0
    private static var history: [UInt64] = []
    private static let historyDepth = 15
    static func publish(rate r: UInt64) {
        lock.lock()
        rate = r
        history.append(r)
        if history.count > historyDepth { history.removeFirst(history.count - historyDepth) }
        lock.unlock()
    }
    static var currentRate: UInt64 {
        lock.lock(); defer { lock.unlock() }
        return rate
    }
    /// Peak per-second rate over the last `historyDepth` seconds -- what was
    /// arriving just before a wedge.
    static var recentPeakRate: UInt64 {
        lock.lock(); defer { lock.unlock() }
        return history.max() ?? 0
    }
}

/// An NSHostingView that counts the accessibility requests arriving at it.
///
/// Our panes are already hosted in per-pane `NSHostingView`s (see IsolatedHost),
/// which is precisely where a client's traversal enters our view tree -- so
/// subclassing it puts the counter on the real path with no new plumbing.
///
/// The overridden methods are the ones a traversal actually calls: children and
/// frame dominate a tree walk, value/label/title are the per-element reads, and
/// hit-testing is what a window manager uses to find an element at a point. Each
/// override counts and then defers to super, so BEHAVIOR IS UNCHANGED -- this is
/// an instrument, not a policy.
final class CountingHostingView<Content: View>: NSHostingView<Content> {
    override func accessibilityChildren() -> [Any]? {
        AXQueryCounter.bump()
        return super.accessibilityChildren()
    }
    override func accessibilityFrame() -> NSRect {
        AXQueryCounter.bump()
        return super.accessibilityFrame()
    }
    override func accessibilityValue() -> Any? {
        AXQueryCounter.bump()
        return super.accessibilityValue()
    }
    override func accessibilityLabel() -> String? {
        AXQueryCounter.bump()
        return super.accessibilityLabel()
    }
    override func accessibilityTitle() -> String? {
        AXQueryCounter.bump()
        return super.accessibilityTitle()
    }
    override func accessibilityRole() -> NSAccessibility.Role? {
        AXQueryCounter.bump()
        return super.accessibilityRole()
    }
    override func accessibilityHitTest(_ point: NSPoint) -> Any? {
        AXQueryCounter.bump()
        return super.accessibilityHitTest(point)
    }
    override func isAccessibilityElement() -> Bool {
        AXQueryCounter.bump()
        return super.isAccessibilityElement()
    }
}
