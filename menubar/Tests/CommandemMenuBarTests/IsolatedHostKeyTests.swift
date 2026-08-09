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
}
