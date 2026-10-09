import XCTest
import SwiftUI
@testable import CommandemMenuBar

/// Owner report, 2026-10-09: opening a Cmd+T tab, then switching its agent
/// (e.g. to Codex), left the ChatTabStrip caption on the old agent until an
/// unrelated redraw (a project switch) happened to touch it. ChatTabStrip is
/// built by the DETAIL view's body, which observes the PANE's (tab 0) view
/// state, not the selected tab's -- so a non-zero tab's own agent change
/// published no signal that body was subscribed to. ObservingViewState closes
/// that gap by observing the selected tab's state directly and only
/// re-evaluating the wrapped content.
@MainActor
final class ObservingViewStateTests: XCTestCase {
    private func pump(_ seconds: TimeInterval = 0.05) {
        RunLoop.main.run(until: Date().addingTimeInterval(seconds))
    }

    func testContentReevaluatesWhenTheObservedStatePublishes() throws {
        let state = ProjectViewState(project: "observing-" + UUID().uuidString)
        var evals = 0
        let hosting = NSHostingView(rootView:
            ObservingViewState(state: state) {
                evals += 1
                return Text(state.chatAgent)
            }
        )
        hosting.frame = NSRect(x: 0, y: 0, width: 200, height: 60)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        pump()

        let initial = evals
        guard initial > 0 else {
            throw XCTSkip("NSHostingView did not evaluate SwiftUI bodies in this environment")
        }

        state.chatAgent = state.chatAgent == "codex" ? "claude" : "codex"
        hosting.layoutSubtreeIfNeeded()
        pump()

        XCTAssertGreaterThan(evals, initial,
            "a published change on the observed state must re-evaluate the wrapped content")
    }
}
