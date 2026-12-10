import XCTest
import SwiftUI
import AppKit
@testable import CommandemMenuBar

/// The first-run focus ring: with Full Keyboard Access on, an unnamed proxy at
/// the root of the project pane covered by the Bridge held the window's first
/// responder and drew an empty ring over the Set up agents card. A covered
/// pane's hosting view is hidden, which takes it out of the key-view loop.
/// The rendered proof is the QA VM fresh-install run (FKA on in that image).
final class CoveredPaneHidingTests: XCTestCase {
    func testACoveredPaneIsHidden() {
        XCTAssertEqual(CoveredPaneHiding.hidden(covered: true, split: nil), true)
        XCTAssertEqual(CoveredPaneHiding.hidden(covered: true, split: false), true,
                       "a covered pane stays in the key-view loop")
    }

    func testAnUncoveredPaneKeepsTheSplitState() {
        // The regression: uncovered with no split state must SHOW the pane;
        // nil left IsolatedHost's host hidden after a work pane closed.
        XCTAssertEqual(CoveredPaneHiding.hidden(covered: false, split: nil), false,
                       "a pane nothing covers must be made visible again")
        XCTAssertEqual(CoveredPaneHiding.hidden(covered: false, split: true), true)
        XCTAssertEqual(CoveredPaneHiding.hidden(covered: false, split: false), false)
    }
}

/// The relaunch regression end to end: a real IsolatedHost under
/// CoveredPaneHiding is hidden while covered and visible again once nothing
/// covers it (cbb01ce29 reverted the first version, which left it hidden).
@MainActor
final class CoveredPaneHidingHostTests: XCTestCase {
    final class Cover: ObservableObject { @Published var covered = false }

    struct Harness: View {
        @ObservedObject var cover: Cover
        var body: some View {
            IsolatedHost(key: "pane", label: "test") { Text("project pane") }
                .modifier(CoveredPaneHiding(covered: cover.covered))
        }
    }

    private func innerHosts(_ v: NSView) -> [NSView] {
        v.subviews.flatMap { sub -> [NSView] in
            (String(describing: type(of: sub)).contains("HostingView") ? [sub] : []) + innerHosts(sub)
        }
    }

    private func settle(_ host: NSView) {
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.2))
        host.layoutSubtreeIfNeeded()
    }

    func testPaneIsVisibleAgainAfterTheCoverCloses() throws {
        let cover = Cover()
        let outer = NSHostingView(rootView: Harness(cover: cover))
        outer.frame = NSRect(x: 0, y: 0, width: 400, height: 300)
        let window = NSWindow(contentRect: outer.frame, styleMask: [.borderless], backing: .buffered, defer: true)
        window.contentView = outer
        settle(outer)
        let inner = try XCTUnwrap(innerHosts(outer).first, "no IsolatedHost hosting view")
        XCTAssertFalse(inner.isHidden, "uncovered at start")
        cover.covered = true; settle(outer)
        XCTAssertTrue(inner.isHidden, "hidden while a work pane covers it")
        cover.covered = false; settle(outer)
        XCTAssertFalse(inner.isHidden, "a pane nothing covers must be visible again")
    }

    /// A relaunch restores a saved split fraction and pane layout; nothing
    /// covers the primary pane, so it must render (the 2026-12-10 blank pane).
    func testRestoredLayoutLeavesTheUncoveredPrimaryPaneVisible() throws {
        let suite = "pane-restore-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let layout = PaneLayoutModel(defaults: defaults, observeQuit: false)
        let outer = NSHostingView(rootView: DraggableSplit(fraction: .constant(0.3), layout: layout) {
            IsolatedHost(key: "primary", label: "primary") { Text("project pane") }
                .modifier(CoveredPaneHiding(covered: false))
        } second: {
            IsolatedHost(key: "second", label: "second") { Text("second") }
        })
        outer.frame = NSRect(x: 0, y: 0, width: 900, height: 400)
        let window = NSWindow(contentRect: outer.frame, styleMask: [.borderless], backing: .buffered, defer: true)
        window.isReleasedWhenClosed = false
        window.contentView = outer
        defer { window.contentView = nil; window.close() }
        settle(outer)
        let hosts = innerHosts(outer)
        XCTAssertEqual(hosts.count, 2)
        for h in hosts { XCTAssertFalse(h.isHiddenOrHasHiddenAncestor, "a restored, uncovered pane must be visible") }
    }

    func testCoveredPaneIsOutOfTheKeyViewLoopOnlyWhileCovered() throws {
        let cover = Cover()
        cover.covered = true
        let outer = NSHostingView(rootView: Harness(cover: cover))
        outer.frame = NSRect(x: 0, y: 0, width: 400, height: 300)
        let window = NSWindow(contentRect: outer.frame, styleMask: [.borderless], backing: .buffered, defer: true)
        window.isReleasedWhenClosed = false
        window.contentView = outer
        defer { window.contentView = nil; window.close() }
        settle(outer)
        let inner = try XCTUnwrap(innerHosts(outer).first)
        XCTAssertTrue(inner.isHiddenOrHasHiddenAncestor, "covered: hidden, so out of the key-view loop")
        cover.covered = false; settle(outer)
        XCTAssertFalse(inner.isHiddenOrHasHiddenAncestor, "uncovered: back in the loop")
    }
}
