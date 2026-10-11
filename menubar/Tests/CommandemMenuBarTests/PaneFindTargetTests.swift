import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class PaneFindTargetTests: XCTestCase {
    private var windows: [NSWindow] = []
    override func tearDown() {
        for window in windows {
            window.orderOut(nil); window.contentView = nil; window.close()
        }
        windows = []
        super.tearDown()
    }

    private func window() -> NSWindow {
        _ = NSApplication.shared
        let w = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 300, height: 200),
                         styleMask: [.titled], backing: .buffered, defer: false)
        w.isReleasedWhenClosed = false
        w.contentView = NSView(frame: NSRect(x: 0, y: 0, width: 300, height: 200))
        w.orderFront(nil); windows.append(w)
        return w
    }
    private func target(in window: NSWindow, key: String = "pane",
                        tab: ProjectDetailView.Tab = .files, call: @escaping () -> Void) -> PaneFindTargetNSView {
        let t = PaneFindTargetNSView(frame: NSRect(x: 0, y: 0, width: 100, height: 100))
        t.paneKey = key; t.tab = tab; t.onFind = call
        window.contentView!.addSubview(t)
        return t
    }

    func testActualNotificationOnlyPerformsForExactWindowPaneAndTab() {
        let own = window(), other = window()
        var hits = 0, foreign = 0, sibling = 0, wrongTab = 0
        // Register foreign first: its duplicate project key cannot claim ours.
        _ = target(in: other) { foreign += 1 }
        _ = target(in: own, key: "sibling") { sibling += 1 }
        _ = target(in: own, tab: .log) { wrongTab += 1 }
        _ = target(in: own) { hits += 1 }
        XCTAssertTrue(PaneFindRequest.post(in: own, paneKey: "pane", tab: .files))
        XCTAssertEqual(hits, 1)
        XCTAssertEqual(foreign, 0); XCTAssertEqual(sibling, 0); XCTAssertEqual(wrongTab, 0)
    }

    func testWrongWindowReceiveCannotClaimOrPerformAndRequestIsExactlyOnce() {
        let own = window(), other = window()
        var hits = 0, foreign = 0
        let a = target(in: own) { hits += 1 }
        let b = target(in: other) { foreign += 1 }
        let request = PaneFindRequest(window: own, paneKey: "pane", tab: .files)
        b.receive(request)
        XCTAssertFalse(request.handled); XCTAssertEqual(foreign, 0)
        a.receive(request); a.receive(request)
        XCTAssertTrue(request.handled); XCTAssertEqual(hits, 1)
        XCTAssertEqual(foreign, 0)
    }

    func testAbsentDetachedDuplicateAndHiddenTargetsKeepFallback() {
        let w = window()
        XCTAssertFalse(PaneFindRequest.post(in: w, paneKey: "pane", tab: .files))
        var calls = 0
        let a = target(in: w) { calls += 1 }
        let b = target(in: w) { calls += 1 }
        XCTAssertFalse(PaneFindRequest.post(in: w, paneKey: "pane", tab: .files))
        XCTAssertEqual(calls, 0)
        b.removeFromSuperview()
        a.isHidden = true
        XCTAssertFalse(PaneFindRequest.post(in: w, paneKey: "pane", tab: .files))
        a.isHidden = false
        XCTAssertTrue(PaneFindRequest.post(in: w, paneKey: "pane", tab: .files))
        a.removeFromSuperview()
        a.receive(PaneFindRequest(window: w, paneKey: "pane", tab: .files))
        XCTAssertEqual(calls, 1)
    }

    func testUpdatingTargetValuesAndCallbackInvalidatesOldRoute() {
        let w = window()
        var values: [Int] = []
        let t = target(in: w) { values.append(1) }
        t.paneKey = "replacement"; t.tab = .history; t.onFind = { values.append(2) }
        XCTAssertFalse(PaneFindRequest.post(in: w, paneKey: "pane", tab: .files))
        XCTAssertTrue(PaneFindRequest.post(in: w, paneKey: "replacement", tab: .history))
        XCTAssertEqual(values, [2])
        t.paneKey = nil
        XCTAssertFalse(PaneFindRequest.post(in: w, paneKey: "replacement", tab: .history))
    }

    private final class Driver: ObservableObject {
        @Published var key = "initial"
        @Published var generation = 1
        var calls: [Int] = []
    }
    private struct Fixture: View {
        @ObservedObject var driver: Driver
        var body: some View {
            let captured = driver.generation
            Text("Find fixture").frame(width: 300, height: 200)
                .onPaneFind(paneKey: driver.key, tab: .files) { driver.calls.append(captured) }
        }
    }
    func testMountedRepresentableRefreshesImmutableCallbackAndRoute() {
        let w = window(), driver = Driver()
        w.contentView = NSHostingView(rootView: Fixture(driver: driver))
        func settle(until key: String) {
            let deadline = Date().addingTimeInterval(2)
            while Date() < deadline {
                w.contentView?.layoutSubtreeIfNeeded()
                RunLoop.current.run(until: Date().addingTimeInterval(0.01))
                if PaneFindTargetNSView.all(in: w.contentView!).contains(where: { $0.paneKey == key }) { return }
            }
            XCTFail("Mounted endpoint did not update")
        }
        settle(until: "initial")
        XCTAssertTrue(PaneFindRequest.post(in: w, paneKey: "initial", tab: .files))
        driver.generation = 2; driver.key = "updated"
        settle(until: "updated")
        XCTAssertFalse(PaneFindRequest.post(in: w, paneKey: "initial", tab: .files))
        XCTAssertTrue(PaneFindRequest.post(in: w, paneKey: "updated", tab: .files))
        XCTAssertEqual(driver.calls, [1, 2])
    }
}
