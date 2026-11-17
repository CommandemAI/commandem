#if DEBUG
import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProviderGlyphRasterTests: XCTestCase {
    private func singleInk(_ bitmap: NSBitmapImageRep) throws -> [CGFloat]? {
        guard bitmap.pixelsWide <= 256, bitmap.pixelsHigh <= 256 else { return nil }
        let pixels = try ProviderRasterReceivingPixels.colors(bitmap, alpha: 0.995)
        guard pixels.count >= 4, let first = pixels.first else { return nil }
        let target = TranscriptContrast.rgb(first)
        guard pixels.allSatisfy({
            let actual = TranscriptContrast.rgb($0)
            return max(abs(actual.r - target.r), max(abs(actual.g - target.g), abs(actual.b - target.b))) <= 2.0 / 255
        }) else { return nil }
        return [target.r, target.g, target.b]
    }
    private func reference(_ rgba: [UInt8]) throws -> NSBitmapImageRep {
        NSBitmapImageRep(cgImage: try ProviderRasterReceivingPixels.reference(rgba))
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
        let fitted = AgentIconImages.gradientFitOperationCountForTesting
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
        XCTAssertEqual(AgentIconImages.gradientFitOperationCountForTesting, fitted, "Repeated cached drawing must perform no pixel fitting")
        let off = ProviderGlyphPaint.image(for: .gemini, palette: palette, level: .off,
                                           background: palette.background)
        XCTAssertTrue(off === ProviderGlyphPaint.image(for: .gemini, palette: palette, level: .off,
                                                      background: palette.background),
                      "An immediate lookup with the same inputs reuses the cached bitmap")
        let offBitmap = try XCTUnwrap(off.representations.first as? NSBitmapImageRep)
        XCTAssertNotNil(try singleInk(reference([102, 102, 102, 255])), "Known gray single ink is admitted")
        XCTAssertNotNil(try singleInk(reference([255, 0, 0, 255])), "Single ink is independent of hue")
        let twoColour = try ProviderRasterReceivingPixels.referencePixels(
            [255, 0, 0, 255, 0, 0, 255, 255, 255, 0, 0, 255, 0, 0, 255, 255], width: 2, height: 2)
        XCTAssertNil(try singleInk(NSBitmapImageRep(cgImage: twoColour)), "Two-colour control cannot count as single ink")
        XCTAssertNil(try singleInk(bitmap), "Actual vivid Gemini remains multicolour")
        let normal = ProviderGlyphPaint.image(for: .local, palette: palette, level: .off, background: palette.background)
        let normalInk = try XCTUnwrap(singleInk(try XCTUnwrap(normal.representations.first as? NSBitmapImageRep)))
        for kind in [AgentIconKind.claude, .codex, .antigravity, .copilot, .gemini] {
            let neutral = ProviderGlyphPaint.image(for: kind, palette: palette, level: .off, background: palette.background)
            let received = try XCTUnwrap(singleInk(try XCTUnwrap(neutral.representations.first as? NSBitmapImageRep)),
                                         "Off is one neutral ink, not a gradient")
            for (actual, expected) in zip(received, normalInk) {
                XCTAssertEqual(actual, expected, accuracy: 2.0 / 255, "Off uses the same normal ink as untinted Local")
            }
        }
        XCTAssertNotNil(try singleInk(offBitmap))
        XCTAssertFalse(off === image, "Off never reuses a provider gradient")

        // Cache lifetime is bounded, not process-long identity. Explicit sRGB
        // neutral/grounds remove dynamic appearance from this eviction control.
        let fixedNeutral = NSColor(srgbRed: 0.4, green: 0.4, blue: 0.4, alpha: 1)
        let retained = ProviderGlyphPaint.image(for: .gemini, palette: palette, level: .off,
            background: .white, neutral: fixedNeutral)
        XCTAssertTrue(retained === ProviderGlyphPaint.image(for: .gemini, palette: palette, level: .off,
            background: .white, neutral: fixedNeutral), "Healthy immediate identity control")
        var groundKeys = Set<[CGFloat]>()
        for index in 0..<65 {
            let ground = NSColor(srgbRed: CGFloat(index + 16) / 255,
                green: 64.0 / 255, blue: 160.0 / 255, alpha: 1)
            // Match the actual cache's rgba conversion; fitted Off ink can
            // coincide, but the supplied background remains part of its key.
            let rgb = TranscriptContrast.rgb(ground)
            groundKeys.insert([rgb.r, rgb.g, rgb.b, ground.alphaComponent])
            _ = ProviderGlyphPaint.image(for: .local, palette: palette, level: .off,
                background: ground, neutral: fixedNeutral)
            XCTAssertLessThanOrEqual(ProviderGlyphPaint.cacheCountForTesting, 64)
        }
        XCTAssertEqual(groundKeys.count, 65, "All 65 actual background key tuples must differ")
        let beforeReload = ProviderGlyphPaint.creationCountForTesting
        let reloaded = ProviderGlyphPaint.image(for: .gemini, palette: palette, level: .off,
            background: .white, neutral: fixedNeutral)
        XCTAssertFalse(retained === reloaded, "65 distinct other keys must evict the retained entry")
        XCTAssertEqual(ProviderGlyphPaint.creationCountForTesting, beforeReload + 1)
        let retainedBitmap = try XCTUnwrap(retained.representations.first as? NSBitmapImageRep)
        let reloadedBitmap = try XCTUnwrap(reloaded.representations.first as? NSBitmapImageRep)
        XCTAssertEqual(try ProviderRasterReceivingPixels.decode(XCTUnwrap(retainedBitmap.cgImage)).bytes,
                       try ProviderRasterReceivingPixels.decode(XCTUnwrap(reloadedBitmap.cgImage)).bytes,
                       "A regenerated Off bitmap remains byte-for-byte the same neutral provider mark")
        let hotRepeat = ProviderGlyphPaint.image(for: .gemini, palette: palette, level: .off,
            background: .white, neutral: fixedNeutral)
        XCTAssertTrue(reloaded === hotRepeat, "Identity is stable again after cache reload")
        XCTAssertEqual(ProviderGlyphPaint.creationCountForTesting, beforeReload + 1,
                       "The immediate repeat after eviction performs no additional raster creation")
        print("PROVIDER_GLYPH_EVICTION distinct_ground_keys=\(groundKeys.count) cache_count=\(ProviderGlyphPaint.cacheCountForTesting) identity_changed=\(retained !== reloaded) hot_repeat=\(hotRepeat === reloaded)")
    }
    func testReceivingDecoderPreservesKnownSrgbAndDiscriminatesWrongTagAndColour() throws {
        let good = try ProviderRasterReceivingPixels.decode(ProviderRasterReceivingPixels.reference([102, 102, 102, 255]))
        XCTAssertEqual(good.bytes, Array(repeating: [UInt8(102), 102, 102, 255], count: 4).flatMap { $0 })
        let wrongTag = try ProviderRasterReceivingPixels.decode(ProviderRasterReceivingPixels.reference(
            [102, 102, 102, 255], spaceName: CGColorSpace.linearSRGB))
        XCTAssertGreaterThan(wrongTag.rgba(0, 0).r - good.rgba(0, 0).r, 0.1,
                             "The same channels with a deliberately wrong ICC tag must not pass as sRGB")
        let red = try ProviderRasterReceivingPixels.decode(ProviderRasterReceivingPixels.reference([255, 0, 0, 255]))
        XCTAssertEqual(red.rgba(0, 0).r, 1)
        XCTAssertEqual(red.rgba(0, 0).g, 0)
        XCTAssertEqual(red.rgba(0, 0).a, 1)
    }

    func testCacheMissFitChangesOnlyBadOpaquePixelsAndLeavesHealthyLightUnchanged() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        for dark in [false, true] {
            let appearance = try XCTUnwrap(NSAppearance(named: dark ? .darkAqua : .aqua))
            var result: Result<Void, Error>!
            appearance.performAsCurrentDrawingAppearance {
                result = Result {
                    let base = try XCTUnwrap(NSColor(hex: dark ? "242832" : "F7F5EF"))
                    let accent = try XCTUnwrap(NSColor(hex: dark ? "80B9ED" : "245B98"))
                    let fill = ToolbarChromeChip.fill(selected: true, style: .glass, accent: accent)
                    let ground = TranscriptContrast.blend(fill, over: base, alpha: fill.alphaComponent)
                    let stops = try ["4285F4", "EA4335", "FBBC04", "34A853"].map {
                        legible(try XCTUnwrap(NSColor(hex: $0)), on: ground, min: 3)
                    }
                    let beforeImage = try XCTUnwrap(AgentIconImages.gradientImage(for: .gemini, stops: stops))
                    let correctedImage = try XCTUnwrap(AgentIconImages.gradientImage(for: .gemini, stops: stops, background: ground))
                    let before = try ProviderRasterReceivingPixels.decode(XCTUnwrap((beforeImage.representations.first as? NSBitmapImageRep)?.cgImage))
                    let after = try ProviderRasterReceivingPixels.decode(XCTUnwrap((correctedImage.representations.first as? NSBitmapImageRep)?.cgImage))
                    XCTAssertEqual(before.width, 64); XCTAssertEqual(after.height, 64)
                    var badBefore = 0, modified = 0, visible = 0
                    for y in 0..<64 { for x in 0..<64 {
                        let i = (y * 64 + x) * 4, a = before.rgba(x, y), b = after.rgba(x, y)
                        XCTAssertEqual(before.bytes[i + 3], after.bytes[i + 3], "The identity alpha mask cannot change")
                        let changed = Array(before.bytes[i..<i + 4]) != Array(after.bytes[i..<i + 4])
                        if a.a > 0.995 {
                            visible += 1
                            let old = NSColor(srgbRed: a.r, green: a.g, blue: a.b, alpha: a.a)
                            let new = NSColor(srgbRed: b.r, green: b.g, blue: b.b, alpha: b.a)
                            let bad = TranscriptContrast.ratio(old, ground) < 3
                            if bad { badBefore += 1 }
                            if changed { modified += 1; XCTAssertTrue(bad, "Passing bytes must remain exact") }
                            XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(new, ground), 3)
                        } else {
                            XCTAssertFalse(changed, "Antialiased mask-edge bytes remain exact")
                        }
                    } }
                    XCTAssertGreaterThan(visible, 4)
                    let sample = try XCTUnwrap(AgentIconImages.gradientFitSamplesForTesting.last)
                    XCTAssertTrue(sample.succeeded)
                    XCTAssertEqual(sample.modified, modified)
                    if dark {
                        XCTAssertGreaterThan(badBefore, 0, "Independent unfitted selected-dark control must convict interpolation")
                        XCTAssertEqual(modified, badBefore)
                    } else {
                        XCTAssertEqual(badBefore, 0, "Healthy light raster is the no-treatment opposite")
                        XCTAssertEqual(before.bytes, after.bytes, "Healthy light raster remains byte-for-byte unchanged")
                    }
                    print("PROVIDER_CACHE_MISS_FIT dark=\(dark) elapsed_ns=\(sample.elapsedNS) examined=\(sample.examined) modified=\(sample.modified) succeeded=\(sample.succeeded)")
                }
            }
            try result.get()
        }
    }

}
#endif
