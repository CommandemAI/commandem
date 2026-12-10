import XCTest
import SwiftUI
import AppKit
@testable import CommandemMenuBar

// Owner 2026-12-09: the Admiral panel's header buttons sat on the bottom edge.
// Mechanism: the controls row had top padding only, so inside its own band the
// buttons hugged the bottom. Each control's midY must equal the band's midY.
@MainActor
final class AdmiralHeaderCenteringTests: XCTestCase {
    func testHeaderControlsAreCenteredOnTheBandMidline() throws {
        _ = NSApplication.shared
        LayoutFrameProbe.enabled = true
        defer { LayoutFrameProbe.enabled = false }
        var frames: [String: CGRect] = [:]
        let view = AdmiralPanelSurface(
            store: AdmiralStatusStore.fixture(.idle),
            deliverer: AdmiralWakeDeliverer.fixture(on: true, undelivered: nil),
            steps: AdmiralStepsStore(), commandemPath: nil, deliver: { _ in },
            isPinned: false, setPinned: { _ in }, close: {}, reload: {}) { Color.clear }
            .layoutFrameProbeRoot { frames = $0 }
        // Measured from layout frames (preferences), not the accessibility tree:
        // SwiftUI publishes no AX for a window that is never ordered on screen.
        let host = NSHostingView(rootView: view)
        host.frame = NSRect(x: 0, y: 0, width: 400, height: 700)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer { window.contentView = nil; window.close() }
        for _ in 0..<20 { RunLoop.current.run(until: Date().addingTimeInterval(0.05)); host.layoutSubtreeIfNeeded() }
        // Four controls since the layout menu replaced the size buttons and the dock-side button.
        let controls = frames.filter { $0.key.hasPrefix("admiral.panel.") }
        XCTAssertGreaterThanOrEqual(controls.count, 4, "controls not found: \(frames.keys.sorted())")
        let bandMid = AdmiralPanelHeader.controlsBandHeight / 2
        for (id, frame) in controls {
            XCTAssertEqual(frame.midY, bandMid, accuracy: 0.5, "\(id) midY \(frame.midY) vs band midline \(bandMid)")
        }
    }
}
