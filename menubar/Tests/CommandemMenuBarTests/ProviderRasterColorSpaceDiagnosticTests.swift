#if DEBUG
import AppKit
import XCTest
@testable import CommandemMenuBar

/// Test-only diagnosis. CGImage -> explicit sRGB CGContext bytes is independent
/// of NSBitmapImageRep.colorAt's interpretation of its broad space-name tag.
@MainActor
final class ProviderRasterColorSpaceDiagnosticTests: XCTestCase {
    private enum Invalid: Error { case image, controls }
    private struct Raster {
        let width: Int
        let height: Int
        let bytes: [UInt8]
        func rgba(_ x: Int, _ y: Int) -> [CGFloat] {
            let i = (y * width + x) * 4
            let a = CGFloat(bytes[i + 3]) / 255
            guard a > 0 else { return [0, 0, 0, 0] }
            return [min(1, CGFloat(bytes[i]) / 255 / a), min(1, CGFloat(bytes[i + 1]) / 255 / a),
                    min(1, CGFloat(bytes[i + 2]) / 255 / a), a]
        }
    }
    private func normalized(_ image: CGImage) throws -> Raster {
        let width = image.width, height = image.height
        guard width > 0, height > 0, width <= 256, height <= 256 else { throw Invalid.image }
        var bytes = [UInt8](repeating: 0, count: width * height * 4)
        try bytes.withUnsafeMutableBytes { raw in
            let space = try XCTUnwrap(CGColorSpace(name: CGColorSpace.sRGB))
            let context = try XCTUnwrap(CGContext(data: raw.baseAddress, width: width, height: height,
                bitsPerComponent: 8, bytesPerRow: width * 4, space: space,
                bitmapInfo: CGBitmapInfo.byteOrder32Big.rawValue | CGImageAlphaInfo.premultipliedLast.rawValue))
            context.draw(image, in: CGRect(x: 0, y: 0, width: width, height: height))
        }
        return Raster(width: width, height: height, bytes: bytes)
    }
    private func reference(spaceName: CFString, rgba: [UInt8], side: Int = 2) throws -> CGImage {
        guard rgba.count == 4, side > 0, side <= 64 else { throw Invalid.image }
        let bytes = Array(repeating: rgba, count: side * side).flatMap { $0 }
        let provider = try XCTUnwrap(CGDataProvider(data: Data(bytes) as CFData))
        return try XCTUnwrap(CGImage(width: side, height: side, bitsPerComponent: 8, bitsPerPixel: 32,
            bytesPerRow: side * 4, space: try XCTUnwrap(CGColorSpace(name: spaceName)),
            bitmapInfo: CGBitmapInfo(rawValue: CGBitmapInfo.byteOrder32Big.rawValue | CGImageAlphaInfo.premultipliedLast.rawValue),
            provider: provider, decode: nil, shouldInterpolate: false, intent: .defaultIntent))
    }
    private func directGradient(mask: CGImage, stops: [NSColor]) throws -> CGImage {
        let space = try XCTUnwrap(CGColorSpace(name: CGColorSpace.sRGB))
        let context = try XCTUnwrap(CGContext(data: nil, width: 64, height: 64, bitsPerComponent: 8,
            bytesPerRow: 64 * 4, space: space,
            bitmapInfo: CGBitmapInfo.byteOrder32Big.rawValue | CGImageAlphaInfo.premultipliedLast.rawValue))
        let gradient = try XCTUnwrap(CGGradient(colorsSpace: space, colors: stops.map(\.cgColor) as CFArray, locations: nil))
        context.clip(to: CGRect(x: 0, y: 0, width: 64, height: 64), mask: mask)
        // The shared template fits its path into14/16points: at64pixels,
        // the same horizontal endpoints are4 and60. Reuse actual alpha mask.
        context.drawLinearGradient(gradient, start: CGPoint(x: 4, y: 32), end: CGPoint(x: 60, y: 32),
            options: [.drawsBeforeStartLocation, .drawsAfterEndLocation])
        return try XCTUnwrap(context.makeImage())
    }
    private func emitDirect(_ name: String, image: CGImage, ground: NSColor) throws -> CGFloat {
        let raw = try normalized(image)
        var ratios: [CGFloat] = []
        for y in 0..<raw.height { for x in 0..<raw.width {
            let value = raw.rgba(x, y)
            if value[3] > 0.995 { ratios.append(TranscriptContrast.ratio(color(value), ground)) }
        } }
        let minimum = try XCTUnwrap(ratios.min())
        print("RASTER_DIRECT_DIAGNOSTIC name=\(name) cg_space=\(String(describing: image.colorSpace?.name)) opaque=\(ratios.count) bad=\(ratios.filter { !$0.isFinite || $0 < 3 }.count) min=\(minimum)")
        return minimum
    }
    private func color(_ rgba: [CGFloat]) -> NSColor {
        NSColor(srgbRed: rgba[0], green: rgba[1], blue: rgba[2], alpha: rgba[3])
    }
    private func rgba(_ color: NSColor?) -> [CGFloat] {
        guard let color else { return [] }
        switch color.colorSpace.colorSpaceModel {
        case .rgb: return [color.redComponent, color.greenComponent, color.blueComponent, color.alphaComponent]
        case .gray: return [color.whiteComponent, color.whiteComponent, color.whiteComponent, color.alphaComponent]
        default: return []
        }
    }
    private func pixel(_ bitmap: NSBitmapImageRep, x: Int, y: Int) -> [UInt] {
        guard bitmap.samplesPerPixel > 0, bitmap.samplesPerPixel <= 8 else { return [] }
        var values = [UInt](repeating: 0, count: bitmap.samplesPerPixel)
        values.withUnsafeMutableBufferPointer { value in bitmap.getPixel(value.baseAddress!, atX: x, y: y) }
        return values
    }
    private func emit(_ name: String, bitmap: NSBitmapImageRep, ground: NSColor) throws -> CGFloat {
        let cg = try XCTUnwrap(bitmap.cgImage)
        let raw = try normalized(cg)
        var worst: (ratio: CGFloat, x: Int, y: Int, rgba: [CGFloat])?
        var count = 0, bad = 0
        for y in 0..<raw.height { for x in 0..<raw.width {
            let value = raw.rgba(x, y)
            guard value[3] > 0.995 else { continue }
            let ratio = TranscriptContrast.ratio(color(value), ground)
            guard ratio.isFinite else { throw Invalid.image }
            count += 1
            if ratio < 3 { bad += 1 }
            if worst == nil || ratio < worst!.ratio { worst = (ratio, x, y, value) }
        } }
        let found = worst ?? (ratio: CGFloat.nan, x: 0, y: 0, rgba: raw.rgba(0, 0))
        let at = bitmap.colorAt(x: found.x, y: found.y)
        let before = rgba(at), after = rgba(at?.usingColorSpace(.sRGB))
        let bytes = bitmap.bitmapData.map { Array(UnsafeBufferPointer(start: $0, count: min(24, bitmap.bytesPerRow * bitmap.pixelsHigh))) } ?? []
        let record: [String: Any] = ["name": name, "width": bitmap.pixelsWide, "height": bitmap.pixelsHigh,
            "space_name": bitmap.colorSpaceName.rawValue, "icc_bytes": bitmap.colorSpace.iccProfileData?.count ?? 0,
            "localized_space": bitmap.colorSpace.localizedName ?? "unknown",
            "rep_cg_space": String(describing: cg.colorSpace?.name),
            "bits_per_sample": bitmap.bitsPerSample, "samples_per_pixel": bitmap.samplesPerPixel,
            "bits_per_pixel": bitmap.bitsPerPixel, "bytes_per_row": bitmap.bytesPerRow,
            "bitmap_format": bitmap.bitmapFormat.rawValue, "has_alpha": bitmap.hasAlpha,
            "raw_prefix": bytes, "opaque": count, "bad_normalized": bad,
            "min_normalized": found.ratio.isFinite ? Double(found.ratio) as Any : NSNull(), "worst_xy": [found.x, found.y],
            "worst_normalized_rgba": found.rgba.map(Double.init),
            "same_xy_getPixel": pixel(bitmap, x: found.x, y: found.y),
            "mirror_y_getPixel": pixel(bitmap, x: found.x, y: bitmap.pixelsHigh - 1 - found.y),
            "colorAt_space": at?.colorSpace.localizedName ?? "nil",
            "colorAt_before": before.map(Double.init), "colorAt_srgb": after.map(Double.init),
            "ground_srgb": rgba(ground.usingColorSpace(.sRGB)).map(Double.init)]
        print("RASTER_SPACE_DIAGNOSTIC " + String(decoding: try JSONSerialization.data(withJSONObject: record, options: [.sortedKeys]), as: UTF8.self))
        return found.ratio
    }
    private func admitInstrument() throws {
        let good = try normalized(reference(spaceName: CGColorSpace.sRGB, rgba: [128, 128, 128, 255]))
        let bad = try normalized(reference(spaceName: CGColorSpace.linearSRGB, rgba: [128, 128, 128, 255]))
        let expected = CGFloat(128) / 255
        let a = good.rgba(0, 0), b = bad.rgba(0, 0)
        guard abs(a[0] - expected) <= 1.0 / 255, a[3] == 1, b[0] - a[0] > 0.1 else {
            XCTFail("INSTRUMENT_INVALID: known sRGB bytes must remain fixed; same bytes with wrong linear tag must differ")
            throw Invalid.controls
        }
        print("RASTER_REFERENCE_ADMITTED srgb=\(a) wrong_linear_tag=\(b)")
    }
    func testKnownSrgbVersusDeliberatelyWrongTagDiscriminatesAndReports2x2Layout() throws {
        try admitInstrument()
        for (name, values) in [("gray", [UInt8(102), 102, 102, 255]), ("red", [255, 0, 0, 255])] {
            let good = NSBitmapImageRep(cgImage: try reference(spaceName: CGColorSpace.sRGB, rgba: values))
            _ = try emit("reference-cg-srgb-" + name, bitmap: good, ground: .white)
            let old = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 2, pixelsHigh: 2,
                bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0))
            let source = name == "gray" ? NSColor(white: 0.4, alpha: 1) : NSColor(srgbRed: 1, green: 0, blue: 0, alpha: 1)
            for y in 0..<2 { for x in 0..<2 { old.setColor(source, atX: x, y: y) } }
            _ = try emit("reference-old-setColor-" + name, bitmap: old, ground: .white)
        }
    }
    private func theme(dark: Bool) -> LoadedTheme {
        let background = dark ? "242832" : "F7F5EF", foreground = dark ? "EEEEEE" : "222222"
        let syntax = SyntaxColors(comment: foreground, string: foreground, keyword: foreground,
            number: foreground, function: foreground, type: foreground, variable: foreground, constant: foreground)
        return LoadedTheme(name: "Raster space fixture", appearance: dark ? "dark" : "light", background: background,
            foreground: foreground, accent: dark ? "80B9ED" : "245B98", editorBackground: background,
            editorForeground: foreground, terminalBackground: background, terminalForeground: foreground,
            ansi: Array(repeating: foreground, count: 16), status: nil, syntax: syntax,
            surfaces: ThemeSurfaces(base: background, surface: background, elevated: background, sidebar: background, inset: background), chrome: nil)
    }
    func testActualCachedGradientFirstRepAndTiffRoundtripHaveStrictNormalizedContrast() throws {
        try admitInstrument()
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        for dark in [false, true] {
            let authored = theme(dark: dark)
            ThemeStore.verificationOverride = authored
            let appearance = try XCTUnwrap(NSAppearance(named: dark ? .darkAqua : .aqua))
            var result: Result<Void, Error>!
            appearance.performAsCurrentDrawingAppearance {
                result = Result {
                    let ground = try XCTUnwrap(NSColor(hex: authored.background)), accent = try XCTUnwrap(NSColor(hex: authored.accent))
                    let table = AgentIconColours.resolve(level: .balanced, style: .glass, dark: dark, accent: accent)
                    for selected in [false, true] {
                        let fill = ToolbarChromeChip.fill(selected: selected, style: .glass, accent: accent)
                        let actualGround = TranscriptContrast.blend(fill, over: ground, alpha: fill.alphaComponent)
                        let image = try XCTUnwrap(table.gradientImage(for: .gemini, selected: selected))
                        let first = try XCTUnwrap(image.representations.first as? NSBitmapImageRep)
                        let tiff = try XCTUnwrap(NSBitmapImageRep(data: try XCTUnwrap(image.tiffRepresentation)))
                        let label = "gradient-dark-\(dark)-selected-\(selected)"
                        let stops = try ["4285F4", "EA4335", "FBBC04", "34A853"].map { try XCTUnwrap(NSColor(hex: $0)) }
                            .map { legible($0, on: actualGround, min: 3) }
                        for (index, stop) in stops.enumerated() {
                            print("RASTER_STOP_DIAGNOSTIC \(label) index=\(index) ns_srgb=\(self.rgba(stop.usingColorSpace(.sRGB))) cg_space=\(String(describing: stop.cgColor.colorSpace?.name)) cg_components=\(stop.cgColor.components ?? [])")
                        }
                        let cgDirect = try self.directGradient(mask: try XCTUnwrap(first.cgImage), stops: stops)
                        let directRaw = try self.emitDirect(label + "-direct-cg", image: cgDirect, ground: actualGround)
                        let wrapped = NSBitmapImageRep(cgImage: cgDirect)
                        _ = try self.emit(label + "-direct-cg-wrapped", bitmap: wrapped, ground: actualGround)
                        let directImage = NSImage(size: NSSize(width: 16, height: 16))
                        directImage.addRepresentation(wrapped)
                        let directTiff = try XCTUnwrap(NSBitmapImageRep(data: try XCTUnwrap(directImage.tiffRepresentation)))
                        _ = try self.emit(label + "-direct-cg-tiff", bitmap: directTiff, ground: actualGround)
                        if dark && selected {
                            XCTAssertLessThan(directRaw, 3, "Unfitted direct CGContext reproduces the selected-dark interpolation hole")
                        } else {
                            XCTAssertGreaterThanOrEqual(directRaw, 3, "Unfitted direct CGContext healthy opposite")
                        }
                        let direct = try self.emit(label + "-first", bitmap: first, ground: actualGround)
                        let encoded = try self.emit(label + "-tiff", bitmap: tiff, ground: actualGround)
                        XCTAssertGreaterThanOrEqual(direct, 3, "Strict normalized first-rep floor")
                        XCTAssertGreaterThanOrEqual(encoded, 3, "Strict normalized TIFF floor")
                    }
                    let palette = TranscriptPalette(.init(dark: dark, accent: accent, status: .standard, theme: nil))
                    let off = ProviderGlyphPaint.image(for: .gemini, palette: palette, level: .off, background: palette.background)
                    let first = try XCTUnwrap(off.representations.first as? NSBitmapImageRep)
                    let semantic = NSColor.secondaryLabelColor
                    let composited = TranscriptContrast.blend(semantic, over: palette.background, alpha: semantic.alphaComponent)
                    let expectedInk = legible(composited, on: palette.background, min: 3)
                    print("RASTER_OFF_POLICY dark=\(dark) semantic=\(self.rgba(semantic.usingColorSpace(.sRGB))) ground=\(self.rgba(palette.background.usingColorSpace(.sRGB))) expected_opaque_neutral=\(self.rgba(expectedInk))")
                    _ = try self.emit("off-dark-\(dark)-first", bitmap: first, ground: palette.background)
                    let tiff = try XCTUnwrap(NSBitmapImageRep(data: try XCTUnwrap(off.tiffRepresentation)))
                    _ = try self.emit("off-dark-\(dark)-tiff", bitmap: tiff, ground: palette.background)
                }
            }
            try result.get()
        }
    }
}
#endif
