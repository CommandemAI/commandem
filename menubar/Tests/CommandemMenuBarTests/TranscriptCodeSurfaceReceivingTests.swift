import AppKit
import XCTest
@testable import CommandemMenuBar

/// Residual C controls: measure the actual block painter, not only its palette or clipping helpers.
@MainActor
final class TranscriptCodeSurfaceReceivingTests: XCTestCase {
    private var previous: UserDefaults?
    private var suite = ""
    override func setUp() {
        super.setUp()
        previous = TestPrefsOverride.active
        suite = "code-surface-receiving-" + UUID().uuidString
        TestPrefsOverride.active = ScratchDefaults(suiteName: suite)
        XCTAssertNotNil(TestPrefsOverride.active)
    }
    override func tearDown() {
        TestPrefsOverride.active?.removePersistentDomain(forName: suite)
        TestPrefsOverride.active = previous
        super.tearDown()
    }

    private struct Painted {
        let view: NSTextView
        let storage: NSTextStorage
        let layout: BubbleLayoutManager
        let container: NSTextContainer
        // Retain the actual sRGB bitmap context that owns the sampled RGBA bytes.
        let context: CGContext
        let appearance: NSAppearance
        let reflectContextY: Bool
        static func rawPixel(_ context: CGContext, x: Int, y: Int) throws -> NSColor {
            guard x >= 0, x < context.width, y >= 0, y < context.height,
                  context.bitsPerComponent == 8, context.bitsPerPixel == 32,
                  context.alphaInfo == .premultipliedLast,
                  context.bitmapInfo.contains(.byteOrder32Big), context.colorSpace?.model == .rgb else {
                throw NSError(domain: "INSTRUMENT_INVALID: explicit sRGB RGBA context format", code: 2)
            }
            let bytes = try XCTUnwrap(context.data).assumingMemoryBound(to: UInt8.self)
            let offset = y * context.bytesPerRow + x * 4
            guard bytes[offset + 3] == 255 else {
                throw NSError(domain: "INSTRUMENT_INVALID: expected opaque painter sample", code: 3)
            }
            return NSColor(srgbRed: CGFloat(bytes[offset]) / 255, green: CGFloat(bytes[offset + 1]) / 255,
                           blue: CGFloat(bytes[offset + 2]) / 255, alpha: 1)
        }
        func pixel(_ point: NSPoint) throws -> NSColor {
            let y = reflectContextY ? context.height - 1 - Int(point.y) : Int(point.y)
            return try Self.rawPixel(context, x: Int(point.x), y: y)
        }
    }
    private func style(_ preset: ChatStylePreset, dark: Bool) -> TranscriptDoc.Style {
        var s = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        s.apply(look: Snapshot.chatLook(for: preset, colour: .vivid))
        s.colour = .vivid; s.dark = dark
        return s
    }
    private func paint(_ source: String, style s: TranscriptDoc.Style) throws -> Painted {
        let text = TranscriptDoc.buildWithRanges([CommandemChat.ChatMessage(role: "assistant", text: source)],
                                                 style: s, newMarker: nil).text
        let view = TranscriptFragmentHost.makeTextView()
        let appearance = try XCTUnwrap(NSAppearance(named: s.dark ? .darkAqua : .aqua))
        view.appearance = appearance
        view.frame = NSRect(x: 0, y: 0, width: 900, height: 800)
        let storage = try XCTUnwrap(view.textStorage)
        let container = try XCTUnwrap(view.textContainer)
        let layout = try XCTUnwrap(view.layoutManager as? BubbleLayoutManager)
        (container as? TranscriptBubbleTextContainer)?.lane = s.rowLook.lane
        storage.setAttributedString(text)
        container.size = NSSize(width: 900, height: CGFloat.greatestFiniteMagnitude)
        layout.ensureLayout(for: container)
        let context = try XCTUnwrap(CGContext(data: nil, width: 900, height: 800,
            bitsPerComponent: 8, bytesPerRow: 900 * 4, space: CGColorSpace(name: CGColorSpace.sRGB)!,
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue | CGBitmapInfo.byteOrder32Big.rawValue))
        context.translateBy(x: 0, y: 800)
        context.scaleBy(x: 1, y: -1)
        let graphics = NSGraphicsContext(cgContext: context, flipped: true)
        appearance.performAsCurrentDrawingAppearance {
            NSGraphicsContext.saveGraphicsState()
            defer { NSGraphicsContext.restoreGraphicsState() }
            NSGraphicsContext.current = graphics
            (s.dark ? NSColor(srgbRed: 0.137, green: 0.141, blue: 0.157, alpha: 1) : .white).setFill()
            NSBezierPath(rect: NSRect(x: 0, y: 0, width: 900, height: 800)).fill()
            // Calibration is outside every transcript lane and independent of product paint.
            NSColor(srgbRed: 1, green: 0, blue: 0, alpha: 1).setFill()
            NSBezierPath(rect: NSRect(x: 1, y: 1, width: 4, height: 4)).fill()
            layout.drawBackground(forGlyphRange: NSRange(location: 0, length: layout.numberOfGlyphs), at: .zero)
        }
        let image = try XCTUnwrap(context.makeImage())
        let pixels = NSBitmapImageRep(cgImage: image)
        let decodedDirect = TranscriptContrast.rgb(try XCTUnwrap(pixels.colorAt(x: 2, y: 2)?.usingColorSpace(.sRGB)))
        let decodedReflected = TranscriptContrast.rgb(try XCTUnwrap(pixels.colorAt(x: 2, y: pixels.pixelsHigh - 3)?.usingColorSpace(.sRGB)))
        let direct = TranscriptContrast.rgb(try Painted.rawPixel(context, x: 2, y: 2))
        let reflected = TranscriptContrast.rgb(try Painted.rawPixel(context, x: 2, y: context.height - 3))
        let backdrop = s.dark ? (CGFloat(0.137), CGFloat(0.141), CGFloat(0.157)) : (1, 1, 1)
        func isMarker(_ rgb: (r: CGFloat, g: CGFloat, b: CGFloat)) -> Bool {
            abs(rgb.r - 1) <= 2 / 255.0 && rgb.g <= 2 / 255.0 && rgb.b <= 2 / 255.0
        }
        func isUnmarked(_ rgb: (r: CGFloat, g: CGFloat, b: CGFloat)) -> Bool {
            abs(rgb.r - backdrop.0) <= 2 / 255.0 && abs(rgb.g - backdrop.1) <= 2 / 255.0
                && abs(rgb.b - backdrop.2) <= 2 / 255.0
        }
        // Raw bitmap rows must be witnessed, not assumed from the flipped drawing
        // context. Exactly one mapping must find the known marker;
        // its opposed point must still be untouched backing. No image-wide search.
        let directMapping = isMarker(direct) && isUnmarked(reflected)
        let reflectedMapping = isMarker(reflected) && isUnmarked(direct)
        print("CODE-PAINT-CALIBRATION rawDirect=\(direct) rawReflected=\(reflected) decodedDirect=\(decodedDirect) decodedReflected=\(decodedReflected) contextSpace=\(String(describing: context.colorSpace?.name)) imageSpace=\(String(describing: image.colorSpace?.name)) bitmapSpace=\(pixels.colorSpaceName) directMapping=\(directMapping) reflectedMapping=\(reflectedMapping)")
        guard directMapping != reflectedMapping else {
            throw NSError(domain: "INSTRUMENT_INVALID: positive/opposed native painter coordinates", code: 1)
        }
        return .init(view: view, storage: storage, layout: layout, container: container, context: context,
                     appearance: appearance, reflectContextY: reflectedMapping)
    }
    private func card(at index: Int, in p: Painted) throws -> NSRect {
        let block = try XCTUnwrap(p.storage.attribute(TranscriptDoc.blockAttr, at: index, effectiveRange: nil) as? BlockDecoration)
        XCTAssertTrue(block.kind == .code)
        let range = fullAttributeRange(p.storage, TranscriptDoc.blockAttr, NSRange(location: index, length: 1))
        return try XCTUnwrap(p.layout.blockRect(for: range, deco: block, in: p.container, origin: .zero))
    }

    func testBothDiffRowsPaintTheFullWidthInsideTheirActualCodeCard() throws {
        let source = "The change:\n\n```diff\n- let oldLimit = 260\n+ let budget = 640\n```"
        for preset in [ChatStylePreset.conversation, .console, .page] {
            for dark in [true, false] {
                let p = try paint(source, style: style(preset, dark: dark))
                for (needle, added) in [("- let oldLimit", false), ("+ let budget", true)] {
                    let index = (p.storage.string as NSString).range(of: needle).location
                    guard index != NSNotFound else { return XCTFail("INSTRUMENT: actual diff row absent") }
                    let decoration = try XCTUnwrap(p.storage.attribute(TranscriptDoc.bandAttr, at: index, effectiveRange: nil) as? BandDecoration)
                    let range = fullAttributeRange(p.storage, TranscriptDoc.bandAttr, NSRange(location: index, length: 1))
                    let card = try card(at: index, in: p)
                    let band = try XCTUnwrap(p.layout.lineBandRect(for: range, deco: decoration, in: p.container, origin: .zero))
                    XCTAssertEqual(band.minX, card.minX + 3, accuracy: 0.5, "\(preset)/\(dark): full row starts after accent bar")
                    XCTAssertEqual(band.maxX, card.maxX, accuracy: 0.5, "\(preset)/\(dark): both kinds reach the same card edge")
                    let rgb = TranscriptContrast.rgb(try p.pixel(NSPoint(x: card.maxX - 8, y: band.midY)))
                    if added { XCTAssertGreaterThan(rgb.g, rgb.r, "actual add paint reaches right-hand card whitespace") }
                    else { XCTAssertGreaterThan(rgb.r, rgb.g, "actual delete paint reaches right-hand card whitespace") }
                }
            }
        }
    }

    func testLightVividNativeCodeSurfaceMatchesItsSolverAndKeepsSyntaxReadable() throws {
        let source = "Owned code:\n\n```swift\nfunc probe(_ launched: Date) -> Bool {\n    // owned comment\n    return true\n}\n```"
        for preset in [ChatStylePreset.conversation, .console, .page] {
            let s = style(preset, dark: false), p = try paint(source, style: s)
            let index = (p.storage.string as NSString).range(of: "func probe").location
            guard index != NSNotFound else { return XCTFail("INSTRUMENT: code absent") }
            let card = try card(at: index, in: p)
            let glyph = p.layout.glyphIndexForCharacter(at: index)
            let line = p.layout.lineFragmentRect(forGlyphAt: glyph, effectiveRange: nil)
            let actual = try p.pixel(NSPoint(x: card.maxX - 20, y: line.midY))
            let a = TranscriptContrast.rgb(actual), expected = TranscriptContrast.rgb(s.palette.codeCardFill(.vivid))
            print("CODE-CARD-NATIVE preset=\(preset) actual=\(a) solver=\(expected)")
            XCTAssertEqual(a.r, expected.r, accuracy: 2.0 / 255, "\(preset): paint the surface used to solve syntax")
            XCTAssertEqual(a.g, expected.g, accuracy: 2.0 / 255, "\(preset): paint the surface used to solve syntax")
            XCTAssertEqual(a.b, expected.b, accuracy: 2.0 / 255, "\(preset): paint the surface used to solve syntax")
            for needle in ["func", "Date", "// owned comment", "true"] {
                let location = (p.storage.string as NSString).range(of: needle).location
                guard location != NSNotFound else { return XCTFail("INSTRUMENT: syntax run absent") }
                let ink = try XCTUnwrap(p.storage.attribute(.foregroundColor, at: location, effectiveRange: nil) as? NSColor)
                var resolved: NSColor?
                p.appearance.performAsCurrentDrawingAppearance { resolved = ink.usingColorSpace(.sRGB) }
                XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(try XCTUnwrap(resolved), actual), 4.5,
                    "\(preset)/\(needle): attributed syntax ink on actual native paint")
            }
        }
    }
}
