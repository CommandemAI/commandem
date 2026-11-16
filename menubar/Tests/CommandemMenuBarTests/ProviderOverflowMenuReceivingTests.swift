import AppKit
import XCTest
@testable import CommandemMenuBar

/// Existing APIs only: no future paint helper, context enum or new icon kind.
/// Inspects actual private-builder NSMenuItem images without opening a popup.
@MainActor
final class ProviderOverflowMenuReceivingTests: XCTestCase {
    private enum Invalid: Error { case host, controls, raster }
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frame: NSRect, to screen: NSScreen?) -> NSRect { frame }
    }
    private let stops = ["4285F4", "EA4335", "FBBC04", "34A853"]
    private func pixels(_ image: NSImage) throws -> [NSColor] {
        let bitmap = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 64, pixelsHigh: 64,
            bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
            colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0))
        bitmap.size = NSSize(width: 64, height: 64)
        let context = try XCTUnwrap(NSGraphicsContext(bitmapImageRep: bitmap))
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = context
        context.cgContext.clear(NSRect(x: 0, y: 0, width: 64, height: 64))
        image.draw(in: NSRect(x: 0, y: 0, width: 64, height: 64))
        NSGraphicsContext.restoreGraphicsState()
        let result = (0..<64).flatMap { y in (0..<64).compactMap { x in
            bitmap.colorAt(x: x, y: y)?.usingColorSpace(.sRGB)
        } }.filter { $0.alphaComponent > 0.995 }
        guard result.count > 4 else { throw Invalid.raster }
        return result
    }
    private func hue(_ color: NSColor) -> CGFloat? {
        let c = TranscriptContrast.rgb(color), high = max(c.r, max(c.g, c.b)), low = min(c.r, min(c.g, c.b))
        let delta = high - low
        guard delta > 0.08 else { return nil }
        let sector: CGFloat
        if high == c.r { sector = (c.g - c.b) / delta }
        else if high == c.g { sector = (c.b - c.r) / delta + 2 }
        else { sector = (c.r - c.g) / delta + 4 }
        let value = sector * 60
        return value < 0 ? value + 360 : value
    }
    private func coverage(_ colors: [NSColor]) throws -> [Bool] {
        let hues = colors.compactMap(hue)
        return try stops.map { raw in
            let target = try XCTUnwrap(hue(try XCTUnwrap(NSColor(hex: raw))))
            return hues.contains { actual in let d = abs(actual - target); return min(d, 360 - d) <= 12 }
        }
    }
    private func reference(_ colors: [NSColor]) throws -> NSImage {
        let gradient = try XCTUnwrap(NSGradient(colors: colors))
        return NSImage(size: NSSize(width: 16, height: 16), flipped: false) { rect in
            gradient.draw(in: rect, angle: 0)
            return true
        }
    }
    private func apply(_ container: ChatTabBarContainerView, items: [ChatTabStrip.Item], level: ChatColourLevel,
                       dark: Bool) {
        container.apply(items: items, selected: 0, paneKey: "owned-overflow-provider-fixture", accent: .systemPurple,
            style: .glass, dark: dark, canStartDrag: false, onSelect: { _ in }, onClose: { _ in }, onAdd: {},
            closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil },
            iconsOnly: false, colourLevel: level, statusStyle: .standard)
    }
    func testActualOverflowMenuOwnsFourColourGeminiImageAndOffRestoresTemplate() throws {
        let known = try stops.map { try XCTUnwrap(NSColor(hex: $0)) }
        guard try coverage(pixels(reference(known))) == [true, true, true, true],
              try coverage(pixels(reference([known[3], known[3]]))) != [true, true, true, true] else {
            XCTFail("INSTRUMENT_INVALID: known four-stop and solid controls must discriminate")
            throw Invalid.controls
        }
        for dark in [false, true] {
            let isolation = try ChatTabMenuTestIsolation()
            defer { isolation.restore() }
            let items: [ChatTabStrip.Item] = (0..<18).map { id in
                let agent = id % 3 == 1 ? "gemini" : (id % 3 == 0 ? "claude" : "local")
                return .init(id: id, title: "Fixture \(id)", agent: agent, busy: false,
                             modelLabel: agent == "local" ? "fixture:8b" : nil)
            }
            let root = NSView(frame: NSRect(x: 0, y: 0, width: 220, height: 72))
            let container = ChatTabBarContainerView(frame: NSRect(x: 0, y: 18, width: 220, height: 36))
            container.translatesAutoresizingMaskIntoConstraints = true
            root.addSubview(container)
            let window = Window(contentRect: root.frame, styleMask: .borderless, backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false; window.animationBehavior = .none
            window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
            window.setFrameOrigin(NSPoint(x: -30000, y: -30000)); window.contentView = root; window.setIsVisible(true)
            defer { window.orderOut(nil); window.contentView = nil; window.close() }
            var result: Result<Void, Error>!
            window.effectiveAppearance.performAsCurrentDrawingAppearance {
                result = Result {
                    self.apply(container, items: items, level: .vivid, dark: dark)
                    let deadline = ContinuousClock.now.advanced(by: .seconds(2))
                    var vivid: NSMenu?
                    repeat {
                        root.layoutSubtreeIfNeeded(); window.displayIfNeeded()
                        let menu = container.overflowMenuForTesting
                        if container.overflowing, menu.items.contains(where: { ($0.representedObject as? Int).map { $0 % 3 == 1 } ?? false }) {
                            vivid = menu; break
                        }
                        RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.01))
                    } while ContinuousClock.now < deadline
                    guard let vivid, !window.isKeyWindow, !window.isMainWindow else {
                        XCTFail("INSTRUMENT_INVALID: real hidden Gemini menu item must be delivered without focus")
                        throw Invalid.host
                    }
                    let actual = try XCTUnwrap(vivid.items.first { ($0.representedObject as? Int).map { $0 % 3 == 1 } ?? false })
                    let id = try XCTUnwrap(actual.representedObject as? Int)
                    let image = try XCTUnwrap(actual.image)
                    XCTAssertFalse(image.isTemplate, "Vivid must retain original gradient pixels instead of inheriting one tint")
                    XCTAssertEqual(try self.coverage(self.pixels(image)), [true, true, true, true])
                    XCTAssertFalse(image === AgentIconImages.image(for: .gemini))
                    XCTAssertEqual(actual.toolTip, items[id].helpText)
                    XCTAssertNotNil(actual.action)
                    let repeated = try XCTUnwrap(container.overflowMenuForTesting.items.first { ($0.representedObject as? Int) == id })
                    XCTAssertTrue(repeated.image === image, "Normal menu image is prepared once and shared")
                    self.apply(container, items: items, level: .off, dark: dark)
                    root.layoutSubtreeIfNeeded()
                    let off = try XCTUnwrap(container.overflowMenuForTesting.items.first { ($0.representedObject as? Int) == id })
                    let offImage = try XCTUnwrap(off.image)
                    XCTAssertTrue(offImage === AgentIconImages.image(for: .gemini))
                    XCTAssertTrue(offImage.isTemplate, "Off returns to AppKit's normal monochrome template path")
                    XCTAssertEqual(try self.pixels(offImage).compactMap(self.hue).count, 0)
                    // NSMenuItem image ownership/colour is observed. No menu was
                    // popped up, so selected/material-ground contrast is unknown.
                }
            }
            try result.get()
        }
    }
}
