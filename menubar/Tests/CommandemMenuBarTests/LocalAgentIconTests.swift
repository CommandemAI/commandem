import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor final class LocalAgentIconTests: XCTestCase {
    private func oldLetter(_ text: String) -> NSImage {
        NSImage(size: NSSize(width: 16, height: 16), flipped: false) { rect in
            let attributes: [NSAttributedString.Key: Any] = [
                .font: NSFont.monospacedSystemFont(ofSize: text.count > 1 ? 8 : 11, weight: .semibold),
                .foregroundColor: NSColor.black,
            ]
            let value = text as NSString
            let size = value.size(withAttributes: attributes)
            value.draw(at: NSPoint(x: rect.midX - size.width / 2, y: rect.midY - size.height / 2), withAttributes: attributes)
            return true
        }
    }

    func testLocalAndCustomAgentDrawGlyphsRatherThanLetters() throws {
        for (kind, letters) in [(AgentIconKind.local, "L"), (.acp, "AC")] {
            let actual = try XCTUnwrap(AgentIconImages.image(for: kind).tiffRepresentation)
            XCTAssertNotEqual(actual, try XCTUnwrap(oldLetter(letters).tiffRepresentation), "A processor/terminal glyph must replace the letter fallback")
        }
        XCTAssertEqual(AgentIconKind.unknown.monogram, "?", "Unknown identity remains a question mark")
        XCTAssertNotEqual(try XCTUnwrap(AgentIconImages.image(for: .unknown).tiffRepresentation),
                          try XCTUnwrap(oldLetter("?").tiffRepresentation), "The question mark is a full optical glyph, not the old tiny raster")
    }

    func testLocalAndCustomTemplatesAreCreatedOnceAndShared() {
        let local = AgentIconImages.image(for: .local)
        let custom = AgentIconImages.image(for: .acp)
        let creations = AgentIconImages.creationCountForTesting
        for _ in 0..<1000 {
            XCTAssertTrue(AgentIconImages.image(for: "local") === local)
            XCTAssertTrue(AgentIconImages.image(for: "acp:fixture") === custom)
        }
        XCTAssertEqual(AgentIconImages.creationCountForTesting, creations)
        XCTAssertTrue(local.isTemplate)
        XCTAssertTrue(custom.isTemplate)
        XCTAssertEqual(local.size, NSSize(width: 16, height: 16))
        XCTAssertEqual(custom.size, NSSize(width: 16, height: 16))
        XCTAssertNotEqual(local.tiffRepresentation, custom.tiffRepresentation)
    }

    private final class Background: NSView {
        override var isOpaque: Bool { true }
        override func draw(_ rect: NSRect) { NSColor.windowBackgroundColor.setFill(); rect.fill() }
    }

    func testNativeLocalAndCustomChipsInBothThemes() throws {
        for dark in [false, true] {
            let background = Background(frame: NSRect(x: 0, y: 0, width: 460, height: 56))
            let window = NSWindow(contentRect: background.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
            window.contentView = background
            defer { window.contentView = nil }
            let bar = ChatTabBarView(frame: NSRect(x: 8, y: 12, width: 444, height: 32))
            background.addSubview(bar)
            let items = ChatTabStrip.items(ids: [0, 1], agent: { $0 == 0 ? "local" : "acp:fixture" }, busy: { _ in false },
                label: { id, _ in id == 0 ? "Local" : "Custom agent" })
            bar.apply(items: items, selected: 0, paneKey: "Local icon fixture", accent: .systemBlue,
                style: .underline, dark: dark, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
                closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
            background.layoutSubtreeIfNeeded()
            let image = try XCTUnwrap(background.bitmapImageRepForCachingDisplay(in: background.bounds))
            window.effectiveAppearance.performAsCurrentDrawingAppearance { background.cacheDisplay(in: background.bounds, to: image) }
            XCTAssertGreaterThanOrEqual(WindowSelfCapture.opaqueSampleFraction(image), 0.95)
            XCTAssertNotNil(bar.chipView(for: 0))
            XCTAssertNotNil(bar.chipView(for: 1))
            if let output = ProcessInfo.processInfo.environment["COMMANDEM_POST_TALK_RENDER_DIR"] {
                let file = URL(fileURLWithPath: output).appendingPathComponent("local-icons-" + (dark ? "dark.png" : "light.png"))
                try XCTUnwrap(image.representation(using: .png, properties: [:])).write(to: file)
            }
        }
    }
}
