import XCTest
@testable import CommandemMenuBar

/// The Admiral drawer only hides (the toolbar button reopens it), so it shows a hide-arrow, not an X.
final class HideArrowGlyphTests: XCTestCase {
    private func source(_ name: String) throws -> String {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        return try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/\(name)"), encoding: .utf8)
    }

    func testAdmiralPanelHideArrowMirrorsBySide() throws {
        XCTAssertEqual(AdmiralPanelSide.right.hideSystemImage, "arrow.right.to.line")
        XCTAssertEqual(AdmiralPanelSide.left.hideSystemImage, "arrow.left.to.line")
        let src = try source("AdmiralPanel.swift")
        XCTAssertTrue(src.contains("Button(action: close) { Image(systemName: side.hideSystemImage) }"))
        XCTAssertTrue(src.contains(".accessibilityLabel(AdmiralHotkeyHelp.close)"))
    }
}
