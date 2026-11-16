#if DEBUG
import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProviderGlyphRasterTests: XCTestCase {
    private func monochrome(_ bitmap: NSBitmapImageRep) -> Bool? {
        guard bitmap.pixelsWide <= 256, bitmap.pixelsHigh <= 256 else { return nil }
        var visible = 0
        var neutral = true
        for y in 0..<bitmap.pixelsHigh { for x in 0..<bitmap.pixelsWide {
            guard let pixel = bitmap.colorAt(x: x, y: y)?.usingColorSpace(.sRGB), pixel.alphaComponent > 0.95 else { continue }
            visible += 1
            let c = TranscriptContrast.rgb(pixel)
            if max(abs(c.r - c.g), max(abs(c.g - c.b), abs(c.b - c.r))) > 0.015 { neutral = false }
        } }
        return visible >= 4 ? neutral : nil
    }
    private func reference(_ color: NSColor) throws -> NSBitmapImageRep {
        let rep = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 2, pixelsHigh: 2,
            bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
            colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0))
        for y in 0..<2 { for x in 0..<2 { rep.setColor(color, atX: x, y: y) } }
        return rep
    }
    func testCachedProviderPaintIsOneFixedBitmapAndRepeatedDrawingDoesNotCreateRasters() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let palette = TranscriptPalette(.init(dark: false, accent: .systemPurple, status: .standard, theme: nil))
        let before = AgentIconImages.rasterCreationCountForTesting
        let image = ProviderGlyphPaint.image(for: .gemini, palette: palette, level: .vivid,
                                             background: palette.background)
        XCTAssertFalse(image.isTemplate)
        XCTAssertEqual(image.representations.count, 1)
        let bitmap = try XCTUnwrap(image.representations.first as? NSBitmapImageRep,
                                   "A cached drawing-handler object is not a cached raster")
        XCTAssertEqual(bitmap.pixelsWide, 64)
        XCTAssertEqual(bitmap.pixelsHigh, 64)
        let prepared = AgentIconImages.rasterCreationCountForTesting
        XCTAssertGreaterThanOrEqual(prepared, before)
        for _ in 0..<8 {
            XCTAssertTrue(ProviderGlyphPaint.image(for: .gemini, palette: palette, level: .vivid,
                                                   background: palette.background) === image)
            let target = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 32, pixelsHigh: 32,
                bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0))
            let context = try XCTUnwrap(NSGraphicsContext(bitmapImageRep: target))
            NSGraphicsContext.saveGraphicsState()
            NSGraphicsContext.current = context
            image.draw(in: NSRect(x: 0, y: 0, width: 32, height: 32))
            NSGraphicsContext.restoreGraphicsState()
        }
        XCTAssertEqual(AgentIconImages.rasterCreationCountForTesting, prepared)
        let off = ProviderGlyphPaint.image(for: .gemini, palette: palette, level: .off,
                                           background: palette.background)
        let offBitmap = try XCTUnwrap(off.representations.first as? NSBitmapImageRep)
        XCTAssertTrue(try XCTUnwrap(monochrome(reference(NSColor(white: 0.4, alpha: 1)))))
        XCTAssertFalse(try XCTUnwrap(monochrome(reference(NSColor(srgbRed: 1, green: 0, blue: 0, alpha: 1)))))
        XCTAssertTrue(try XCTUnwrap(monochrome(offBitmap)), "Off must be neutral pixels, regardless of prepared-image representation")
        XCTAssertFalse(off === image, "Off never reuses a provider gradient")
        XCTAssertTrue(off === ProviderGlyphPaint.image(for: .gemini, palette: palette, level: .off,
                                                      background: palette.background))
    }
}
#endif
