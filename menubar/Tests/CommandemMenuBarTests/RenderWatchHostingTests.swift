import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class RenderWatchHostingTests: XCTestCase {
    private final class Driver: ObservableObject {
        @Published var bridgeRevision = 0
    }

    private struct Editor: NSViewRepresentable {
        let view: NSTextView
        func makeNSView(context: Context) -> NSTextView { view }
        func updateNSView(_ editor: NSTextView, context: Context) {}
    }

    private struct Fixture: View {
        @ObservedObject var driver: Driver
        let model: CommandemModel
        let editor: NSTextView
        let status: AdmiralStatusStore
        let delivery: AdmiralWakeDeliverer
        let steps: AdmiralStepsStore
        let defaults: UserDefaults

        var body: some View {
            IsolatedHost(key: driver.bridgeRevision) {
                BridgePaneView(model: model, previewInput: BridgeFixtures.dashboardEmpty)
                    .defaultAppStorage(defaults)
            }
            .overlay(alignment: .trailing) {
                AdmiralPanelSurface(store: status, deliverer: delivery, steps: steps,
                                    commandemPath: nil, deliver: { _ in }, isPinned: true,
                                    setPinned: { _ in }, close: {}) {
                    Editor(view: editor)
                }
                .frame(width: 320)
            }
        }
    }

    // Copy this file to the instrument baseline and compile its test target
    // with -D RENDERWATCH_FOCUS_BASELINE to exercise the previous diagnostic path.
    func testBridgeRedrawUsesItsHostWhileAdmiralHasFirstResponder() throws {
        try XCTSkipUnless(RenderWatch.enabled)
        // A sampler another class left running drains the recorder counts this
        // test reads; stop it and prove it is stopped before measuring.
        #if DEBUG
        RenderWatch.stopSamplerForTesting()
        XCTAssertFalse(RenderWatch.samplerRunningForTesting)
        #endif
        _ = NSApplication.shared
        let frame = NSRect(x: 0, y: 0, width: 960, height: 640)
        let window = NSWindow(contentRect: frame, styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        defer { window.close() }
        let suite = "RenderWatchHostingTests.\(UUID())"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let driver = Driver()
        let editor = NSTextView(frame: .zero)
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults))
        let fixture = Fixture(driver: driver, model: model, editor: editor,
                              status: AdmiralStatusStore(), delivery: AdmiralWakeDeliverer(),
                              steps: AdmiralStepsStore(), defaults: defaults)
            .defaultAppStorage(defaults)
        _ = RenderWatch.drainSampleCounts()
        #if RENDERWATCH_FOCUS_BASELINE
        let host = NSHostingView(rootView: fixture)
        #else
        let host = NSHostingView(rootView: fixture.environment(\.renderContext, .init(window: "main-fixture")))
        #endif
        host.frame = frame
        window.contentView = host
        func flush() {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            host.layoutSubtreeIfNeeded()
        }
        flush()
        let line = "STORM BridgeView 150/s (2s)"
        #if RENDERWATCH_FOCUS_BASELINE
        XCTAssertGreaterThan(RenderWatch.drainSampleCounts()["BridgeView", default: 0], 0)
        #else
        let initial = RenderWatch.drainRecorderCounts()
        let admiral = RenderWatch.Recorder(view: "AdmiralPanelSurface",
                                           context: .init(window: "main-fixture", pane: "admiral"))
        XCTAssertGreaterThan(initial[admiral, default: 0], 0, "\(initial.keys.sorted { $0.view < $1.view })")
        #endif
        XCTAssertTrue(editor.window === window)
        XCTAssertTrue(window.makeFirstResponder(editor))
        XCTAssertTrue(window.firstResponder === editor)
        XCTAssertFalse(window.isKeyWindow)
        #if RENDERWATCH_FOCUS_BASELINE
        // The old composer callback wrote this process-wide focus breadcrumb.
        RenderWatch.markWindow("admiral")
        defer { RenderWatch.markWindow("?") }
        #endif
        flush()
        _ = RenderWatch.drainSampleCounts()
        driver.bridgeRevision += 1
        flush()
        XCTAssertTrue(window.firstResponder === editor)
        XCTAssertFalse(window.isKeyWindow)

        #if RENDERWATCH_FOCUS_BASELINE
        XCTAssertGreaterThan(RenderWatch.drainSampleCounts()["BridgeView", default: 0], 0)
        let reported = RenderWatch.windowTaggedLine(line)
        #else
        let redraw = RenderWatch.drainRecorderCounts()
        let bridgeRecorders = redraw.keys.filter { $0.view == "BridgeView" }
        let bridge = try XCTUnwrap(bridgeRecorders.first)
        XCTAssertEqual(bridgeRecorders.count, 1)
        XCTAssertGreaterThan(redraw[bridge, default: 0], 0)
        let reported = RenderWatch.stormLine(line, recorder: bridge)
        #endif
        XCTAssertEqual(reported, line + " pane=bridge window=main-fixture")
    }
}
