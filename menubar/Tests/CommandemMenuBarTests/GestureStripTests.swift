import XCTest

/// Owner decision 2026-12-08: no blank strip under a chat pane. The gesture
/// start strip reserved 26pt of layout under every pane even with gestures
/// off; gestures now start anywhere, so no pane may reserve gesture height.
final class GestureStripTests: XCTestCase {
    private func windowSource() throws -> String {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        return try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/CommandemWindow.swift"),
                          encoding: .utf8)
    }

    func testNoPaneReservesAGestureStrip() throws {
        let source = try windowSource()
        XCTAssertFalse(source.contains("DesktopGesturePad("), "the pad strip must not be mounted under a pane")
        XCTAssertFalse(source.contains(".frame(height: 26)"), "no 26pt reservation under a pane")
    }
}
