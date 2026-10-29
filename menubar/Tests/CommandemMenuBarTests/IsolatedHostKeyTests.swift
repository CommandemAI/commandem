import SwiftUI
import XCTest
@testable import CommandemMenuBar

// The keyed-update contract of IsolatedHost, pinned at runtime.
//
// The 2026-08-09 Roadmap freeze (hang_2026-08-09T12-02-35Z_stall-detail:
// Roadmap) happened because updateNSView pushed a fresh rootView on EVERY
// outer update: the window body re-evaluates per composer keystroke, so each
// keystroke synchronously re-rendered every hosted pane. The contract now is:
// rootView is reassigned ONLY when the identity `key` changes; an outer
// re-evaluation with an unchanged key must be a no-op skip. These tests drive
// a real NSHostingView so updateNSView actually runs -- the skip counter
// proves each phase exercised the code path rather than SwiftUI eliding the
// representable entirely (which would make a "no reassign" assertion vacuous).
@MainActor
final class IsolatedHostKeyTests: XCTestCase {

    final class Driver: ObservableObject {
        @Published var unrelated = 0
        @Published var paneKey = "a"
    }

    struct Host: View {
        @ObservedObject var driver: Driver
        var body: some View {
            VStack {
                // The keystroke stand-in: outer state the hosted content does
                // NOT depend on, forcing the outer body (and updateNSView) to
                // run with an unchanged key.
                Text("unrelated \(driver.unrelated)")
                IsolatedHost(key: driver.paneKey) {
                    Text("pane \(driver.paneKey)")
                }
                .frame(width: 200, height: 80)
            }
        }
    }

    private func pump(_ seconds: TimeInterval = 0.05) {
        RunLoop.main.run(until: Date().addingTimeInterval(seconds))
    }

    private func flush(_ hosting: NSHostingView<Host>) {
        hosting.layoutSubtreeIfNeeded()
        pump()
    }

    func testUnchangedKeySkipsRootViewReassignment() throws {
        IsolatedHostStats.reset()
        let driver = Driver()
        let hosting = NSHostingView(rootView: Host(driver: driver))
        hosting.frame = NSRect(x: 0, y: 0, width: 400, height: 200)
        let window = NSWindow(contentRect: hosting.frame,
                              styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        flush(hosting)

        let afterMount = IsolatedHostStats.reassigns
        let skipsAfterMount = IsolatedHostStats.skips

        // Outer-only change (the keystroke shape): key unchanged.
        driver.unrelated += 1
        flush(hosting)
        driver.unrelated += 1
        flush(hosting)

        guard IsolatedHostStats.skips > skipsAfterMount else {
            throw XCTSkip("updateNSView did not run in this environment; skip-count probe blind")
        }
        XCTAssertEqual(IsolatedHostStats.reassigns, afterMount, """
            IsolatedHost reassigned rootView on an outer update whose key was \
            unchanged. That re-renders every hosted pane per composer \
            keystroke -- the 2026-08-09 detail:Roadmap freeze. updateNSView \
            must skip when the key matches.
            """)

        // Identity change (the project-switch shape): key changed -> exactly
        // the reassignment path, so pane switches still retarget content.
        driver.paneKey = "b"
        flush(hosting)
        XCTAssertGreaterThan(IsolatedHostStats.reassigns, afterMount, """
            IsolatedHost did NOT reassign rootView when its key changed -- a \
            pane switch would keep showing the previous pane's content.
            """)
    }

    // Reassign ATTRIBUTION (field wedges 27+): a labeled host must record
    // WHICH key component flipped, so the wedge log's lastReassign= field can
    // convict or exonerate a remount without hand-correlating timelines.

    final class ComponentDriver: ObservableObject {
        @Published var letter = "a"
        @Published var num = 1
    }

    struct ComponentHost: View {
        @ObservedObject var driver: ComponentDriver
        var body: some View {
            IsolatedHost(key: [AnyHashable(driver.letter), AnyHashable(driver.num)],
                         label: "test", names: ["letter", "num"]) {
                Text("pane \(driver.letter) \(driver.num)")
            }
            .frame(width: 200, height: 80)
        }
    }

    func testReassignAttributionNamesTheFlippedComponent() throws {
        HostReassignLog.resetForTesting()
        IsolatedHostStats.reset()
        let driver = ComponentDriver()
        let hosting = NSHostingView(rootView: ComponentHost(driver: driver))
        hosting.frame = NSRect(x: 0, y: 0, width: 400, height: 200)
        let window = NSWindow(contentRect: hosting.frame,
                              styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        pump()

        let afterMount = IsolatedHostStats.reassigns
        XCTAssertNil(HostReassignLog.lastForTesting,
                     "a mount is not a reassign; nothing should be recorded yet")

        driver.num = 2
        hosting.layoutSubtreeIfNeeded()
        pump()
        guard IsolatedHostStats.reassigns > afterMount else {
            throw XCTSkip("updateNSView did not run in this environment; attribution probe blind")
        }
        XCTAssertEqual(HostReassignLog.lastForTesting, "test[num]",
                       "the reassign record must name exactly the flipped component")
    }

    /// `recentWithin` feeds the BLANK-transcript detector's "which hosts
    /// reassigned in the preceding ~500ms" field -- pinned directly (no
    /// NSHostingView needed, `note` is the whole surface under test).
    func testRecentWithinWindowsByAge() {
        HostReassignLog.resetForTesting()
        let base = Date()
        HostReassignLog.note(label: "composerBar", changed: ["canSend"])
        XCTAssertEqual(HostReassignLog.recentWithin(seconds: 0.5, now: base),
                       ["composerBar[canSend]"],
                       "a reassign that just happened must be inside a 0.5s window measured from now")
        XCTAssertEqual(HostReassignLog.recentWithin(seconds: 0.5, now: base.addingTimeInterval(1)),
                       [], "the same reassign must fall OUT of the window once it is old enough")
    }

    func testChangedComponentsPure() {
        typealias H = IsolatedHost<Text>
        XCTAssertEqual(H.changedComponents(old: [AnyHashable("a"), AnyHashable(1)],
                                           new: [AnyHashable("a"), AnyHashable(2)],
                                           names: ["letter", "num"]),
                       ["num"])
        XCTAssertEqual(H.changedComponents(old: [AnyHashable("a")],
                                           new: [AnyHashable("a"), AnyHashable(2)],
                                           names: []),
                       ["shape"], "a component-count change is a key-shape change")
        XCTAssertEqual(H.changedComponents(old: [AnyHashable("a"), AnyHashable(1)],
                                           new: [AnyHashable("b"), AnyHashable(1)],
                                           names: ["letter"]),
                       ["letter"], "names shorter than the key fall back per index")
        XCTAssertEqual(H.changedComponents(old: [AnyHashable(1), AnyHashable(2)],
                                           new: [AnyHashable(1), AnyHashable(3)],
                                           names: ["a"]),
                       ["#1"], "an unnamed index self-describes")
    }
}
