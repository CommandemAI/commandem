import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The constraint-quiet cut: a fill-only pane host must not schedule window
/// constraint passes from its own graph invalidations.
///
/// Mechanism (08:04/08:19 mid-wedge samples + the 04:04 crash): inner chat
/// replay invalidates the pane's graph ~100+/s at launch; each invalidation
/// set needsUpdateConstraints on the hosting view, whose SETTER runs the
/// container-inform walk up to the window and schedules a full Auto Layout
/// sweep over BOTH hosted subtrees -- ~10ms with the full roadmap companion,
/// so main saturated at replay rate. The host is fill-only (sizingOptions ==
/// []), publishing no intrinsic size, so the flag carries no information and
/// the cut returns before super -- the walk never runs.
///
/// OBSERVABLE, learned the hard way: the GETTER is not one. A fresh
/// NSHostingView reads needsUpdateConstraints == true before its first
/// constraint pass regardless of what the setter did, so the first version of
/// these tests failed against correct behavior. What is load-bearing is
/// whether super's setter (and with it the inform walk) ran, and the
/// swallowed/passed counters sit exactly at that branch -- they are the same
/// counters the wedge line prints, so the unit test and the field
/// verification read one instrument.
@MainActor
final class HostConstraintQuietTests: XCTestCase {

    func testFillOnlyHostSwallowsTheSet() {
        // ARMED state: in a window, first constraint pass done. A bare host
        // must NOT swallow (the mount handshake needs the real path -- the
        // blank-panes regression, caught twice by the assembled window).
        let host = CountingHostingView(rootView: AnyView(Text("x")))
        host.sizingOptions = []
        let win = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 300, height: 200),
                           styleMask: [.borderless], backing: .buffered, defer: false)
        win.contentView = host
        defer { win.contentView = nil }
        host.updateConstraints()          // the arming pass
        let before = HostConstraintStats.snapshot()
        host.needsUpdateConstraints = true
        let after = HostConstraintStats.snapshot()
        XCTAssertEqual(after.swallowed, before.swallowed + 1,
                       "a fill-only host's set-true must take the swallow branch: its own flag "
                       + "carries no information and the inform walk is the wedge's amplifier")
        XCTAssertEqual(after.passed, before.passed,
                       "the swallow branch must not ALSO count as passed")
        XCTAssertTrue(host.needsLayout,
                      "the swallow must still schedule the inner update via needsLayout -- the "
                      + "first version returned bare and the assembled window rendered BLANK "
                      + "panes, because NSHostingView drives its graph flush through this path")
    }

    func testSizingHostPassesTheSetThrough() {
        // The composer's host reports an intrinsic height (onHeight != nil ->
        // .intrinsicContentSize): its constraint updates are real and must
        // keep flowing, or the composer stops growing as you type.
        let host = CountingHostingView(rootView: AnyView(Text("x")))
        host.sizingOptions = [.intrinsicContentSize]
        let before = HostConstraintStats.snapshot()
        host.needsUpdateConstraints = true
        let after = HostConstraintStats.snapshot()
        XCTAssertEqual(after.passed, before.passed + 1,
                       "a host that DOES publish sizing must keep its constraint updates")
        XCTAssertEqual(after.swallowed, before.swallowed,
                       "a sizing host must never be swallowed")
    }

    func testUnmountedHostNeverSwallows() {
        // Before the window attach + first pass, everything passes through:
        // the mount handshake establishes the host's own frame.
        let host = CountingHostingView(rootView: AnyView(Text("x")))
        host.sizingOptions = []
        let before = HostConstraintStats.snapshot()
        host.needsUpdateConstraints = true
        let after = HostConstraintStats.snapshot()
        XCTAssertEqual(after.swallowed, before.swallowed,
                       "swallowing during mount is the blank-panes regression")
    }

    func testClearingNeverCounts() {
        // Only set-TRUE is gated or counted; clearing must reach super
        // untouched (AppKit clears the flag after each pass -- interfering
        // there desyncs its bookkeeping).
        let host = CountingHostingView(rootView: AnyView(Text("x")))
        host.sizingOptions = []
        let before = HostConstraintStats.snapshot()
        host.needsUpdateConstraints = false
        let after = HostConstraintStats.snapshot()
        XCTAssertEqual(after.swallowed, before.swallowed)
        XCTAssertEqual(after.passed, before.passed)
    }
}
