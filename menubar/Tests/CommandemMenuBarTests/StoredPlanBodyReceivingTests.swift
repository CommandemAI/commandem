import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class StoredPlanBodyReceivingTests: XCTestCase {
    /// Actual local view pixels. This avoids using the accessibility observer
    /// as a proxy for text visibility, and never samples a screen rectangle.
    private func pixels(_ view: AnyView) async throws -> Data {
        let size = NSSize(width: 700, height: 400)
        let host = NSHostingView(rootView: AnyView(view.frame(width: size.width, height: size.height)
            .background(Color(nsColor: .windowBackgroundColor)).environment(\.colorScheme, .light)))
        host.frame = NSRect(origin: .zero, size: size)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: size.width, height: size.height),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        window.contentView = host; window.setIsVisible(true); window.makeFirstResponder(nil)
        defer {
            host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close()
            XCTAssertFalse(window.isVisible)
            XCTAssertNil(window.contentView)
        }
        for _ in 0..<4 {
            host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
            try await Task.sleep(for: .milliseconds(20))
        }
        let rep = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 700, pixelsHigh: 400,
            bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
            colorSpaceName: .deviceRGB, bytesPerRow: 2800, bitsPerPixel: 32))
        let data = try XCTUnwrap(rep.bitmapData)
        data.initialize(repeating: 0, count: rep.bytesPerRow * rep.pixelsHigh)
        host.cacheDisplay(in: host.bounds, to: rep)
        return Data(bytes: data, count: rep.bytesPerRow * rep.pixelsHigh)
    }

    func testLegacyPlanWithoutRunIDPaintsItsStoredBody() async throws {
        _ = NSApplication.shared
        let suite = "stored-plan-body-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        func card(_ plan: String?) -> AnyView {
            AnyView(AgentPlanCard(runID: "", task: "Owned stored plan header", commandemPath: nil,
                initialPlan: plan, expanded: true).defaultAppStorage(defaults))
        }
        let blank = try await pixels(AnyView(Color.clear))
        let withoutBody = try await pixels(card(nil))
        let withBody = try await pixels(card("# Plan\n\nAAAA AAAA AAAA AAAA"))
        let otherBody = try await pixels(card("# Plan\n\nZZZZ ZZZZ ZZZZ ZZZZ"))
        guard withoutBody != blank else { return XCTFail("INSTRUMENT_INVALID: the actual card header must paint") }
        XCTAssertNotEqual(withBody, withoutBody, "the actual legacy plan card hides its stored body")
        XCTAssertNotEqual(withBody, otherBody, "different stored words must paint different glyphs, beyond shared controls")
    }
}
