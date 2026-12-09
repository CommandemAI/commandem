import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Pop out (Mission m-f94b0e58): a view can live in its own window while it
/// hosts the SAME live model; closing the window docks it back. Offscreen:
/// the injected show behavior orders the window front without activating.
@MainActor
final class PopOutWindowsTests: XCTestCase {
    private final class Probe: ObservableObject { @Published var n = 0 }

    private struct ProbeView: View {
        @ObservedObject var model: Probe
        var body: some View { Text("probe \(model.n)").frame(width: 300, height: 200) }
    }

    func testPopOutHostsTheSameModelAndCloseDocksBack() throws {
        let name = "commandem.tests.popout.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        var shown: [NSWindow] = []
        let controller = PopOutController(defaults: defaults, show: { w in shown.append(w); w.orderFrontRegardless() })
        let model = Probe()

        XCTAssertFalse(controller.isPoppedOut(.allProjects))
        let window = controller.popOut(.allProjects, content: ProbeView(model: model))

        XCTAssertNotNil(window, "popOut made no window")
        XCTAssertTrue(controller.isPoppedOut(.allProjects))
        XCTAssertEqual(shown.count, 1, "the injected show behavior was not used")
        let host = window?.contentViewController as? NSHostingController<ProbeView>
        XCTAssertNotNil(host, "window does not host the content")
        XCTAssertTrue(host?.rootView.model === model, "the window hosts a copy, not the live model")
        XCTAssertFalse(controller.isPoppedOut(.admiral), "the other view reads as popped out")
        XCTAssertNil(defaults.string(forKey: PopOutController.frameKey(.allProjects)), "frame written before any close")

        window?.close()

        XCTAssertFalse(controller.isPoppedOut(.allProjects), "closing did not dock the view back")
        XCTAssertNil(controller.window(for: .allProjects), "window still tracked after close")
        XCTAssertEqual(controller.frameWriteCount[.allProjects], 1, "frame must be written once on close")
        XCTAssertNotNil(defaults.string(forKey: PopOutController.frameKey(.allProjects)), "frame not persisted")
        XCTAssertNil(defaults.string(forKey: PopOutController.frameKey(.admiral)), "wrong view's key written")
    }

    func testDockClosesTheWindowAndPopOutTwiceKeepsOneWindow() throws {
        let name = "commandem.tests.popout.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        let controller = PopOutController(defaults: defaults, show: { $0.orderFrontRegardless() })
        let model = Probe()
        let first = controller.popOut(.admiral, content: ProbeView(model: model))
        let second = controller.popOut(.admiral, content: ProbeView(model: model))
        XCTAssertTrue(first != nil && first === second, "a second pop out must reuse the one window")
        controller.dock(.admiral)
        XCTAssertFalse(controller.isPoppedOut(.admiral))
        XCTAssertFalse(first?.isVisible ?? true)
    }
}
