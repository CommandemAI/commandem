#if DEBUG
import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Existing production APIs only. ImageRenderer never creates a window or
/// starts services; the independent decoder honors the actual raster ICC.
@MainActor
final class GeminiGradientSurfaceReceivingTests: XCTestCase {
    private enum Invalid: Error { case controls, delivery, image }
    private struct RGB: Hashable { let r: Int; let g: Int; let b: Int }
    private let sourceHex = ["4285F4", "EA4335", "FBBC04", "34A853"]
    private func key(_ c: NSColor) -> RGB {
        let x = TranscriptContrast.rgb(c)
        return RGB(r: Int((x.r * 255).rounded()), g: Int((x.g * 255).rounded()), b: Int((x.b * 255).rounded()))
    }
    private func hue(_ c: NSColor) -> CGFloat? {
        let c = TranscriptContrast.rgb(c), high = max(c.r, max(c.g, c.b)), low = min(c.r, min(c.g, c.b))
        let d = high - low
        guard d > 0.05 else { return nil }
        let n: CGFloat
        if high == c.r { n = (c.g - c.b) / d }
        else if high == c.g { n = (c.b - c.r) / d + 2 }
        else { n = (c.r - c.g) / d + 4 }
        let h = n * 60
        return h < 0 ? h + 360 : h
    }
    private func families(_ colors: [NSColor]) -> Set<Int> {
        Set(colors.compactMap { c in
            guard let h = hue(c) else { return nil }
            if h >= 180 && h < 280 { return 0 } // blue
            if h >= 330 || h < 35 { return 1 } // red
            if h >= 35 && h < 80 { return 2 } // yellow
            if h >= 80 && h < 180 { return 3 } // green
            return nil
        })
    }
    private func palette(_ dark: Bool) throws -> TranscriptPalette {
        TranscriptPalette(.init(dark: dark, accent: try XCTUnwrap(NSColor(hex: dark ? "80B9ED" : "245B98")),
                                status: .standard, theme: nil))
    }
    private func ground(_ dark: Bool, selected: Bool) throws -> NSColor {
        let base = try XCTUnwrap(NSColor(hex: dark ? "242832" : "F7F5EF"))
        let accent = try XCTUnwrap(NSColor(hex: dark ? "80B9ED" : "245B98"))
        let fill = ToolbarChromeChip.fill(selected: selected, style: .glass, accent: accent)
        return TranscriptContrast.blend(fill, over: base, alpha: fill.alphaComponent)
    }
    private func render<V: View>(_ view: V, dark: Bool, level: ChatColourLevel,
                                 ground: NSColor, width: CGFloat, height: CGFloat,
                                 scale: CGFloat = 2) throws -> ProviderRasterReceivingPixels.Pixels {
        var look = TranscriptLookPrefs.Values.neutral; look.colour = level
        let content = view.environment(\.colorScheme, dark ? .dark : .light)
            .environment(\.transcriptLook, look).environment(\.transcriptPalette, try palette(dark))
            .environment(\.providerFillGround, ground)
            .frame(width: width, height: height, alignment: .leading)
        let renderer = ImageRenderer(content: content)
        renderer.scale = scale; renderer.isOpaque = false
        let pixels = try ProviderRasterReceivingPixels.decode(XCTUnwrap(renderer.cgImage))
        guard pixels.width == Int(width * scale), pixels.height == Int(height * scale) else { throw Invalid.image }
        return pixels
    }
    private func colors(_ pixels: ProviderRasterReceivingPixels.Pixels, minimumX: Int = 0,
                        alpha: CGFloat = 0.995) -> [NSColor] {
        var result: [NSColor] = []
        for y in 0..<pixels.height { for x in minimumX..<pixels.width {
            let c = pixels.rgba(x, y)
            if c.a > alpha { result.append(NSColor(srgbRed: c.r, green: c.g, blue: c.b, alpha: c.a)) }
        } }
        return result
    }
    private func strip(_ pixels: ProviderRasterReceivingPixels.Pixels) -> [NSColor] {
        (0..<pixels.width).map { x in
            let c = pixels.rgba(x, pixels.height / 2)
            return NSColor(srgbRed: c.r, green: c.g, blue: c.b, alpha: c.a)
        }
    }
    private func smooth(_ colors: [NSColor]) -> Bool { Set(colors.map(key)).count >= 24 }

    func testExistingFillIsSmoothAtNormalSizeAndMulticolourAtSixAndEightPoints() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        for dark in [false, true] { for selected in [false, true] {
            let bg = try ground(dark, selected: selected)
            let stops = try sourceHex.map { Color(nsColor: try XCTUnwrap(NSColor(hex: $0))) }
            let control = LinearGradient(colors: stops, startPoint: .leading, endPoint: .trailing)
            let bands = HStack(spacing: 0) { ForEach(0..<4) { i in Rectangle().fill(stops[i]) } }
            let known = try render(control, dark: dark, level: .vivid, ground: bg, width: 120, height: 8)
            let wrong = try render(bands, dark: dark, level: .vivid, ground: bg, width: 120, height: 8)
            guard smooth(strip(known)), !smooth(strip(wrong)), families(strip(known)).count == 4 else {
                XCTFail("INSTRUMENT_INVALID: continuous and four-hard-band controls must discriminate")
                throw Invalid.controls
            }
            let fill = ProviderIdentityPalette.fill("gemini", dark: dark, level: .vivid, background: bg)
            let actual = try render(Rectangle().fill(fill.style), dark: dark, level: .vivid,
                                    ground: bg, width: 120, height: 8)
            XCTAssertTrue(smooth(strip(actual)), "Actual provider fill must blend continuously, not four bands")
            XCTAssertEqual(families(strip(actual)).count, 4)
            let day = UsageChartDay(key: "2026-11-16", label: "Nov 16", perAgent: ["gemini": 1000], cacheRead: 0)
            let canvas = try render(UsageBarChart(days: [day], agents: ["gemini"]), dark: dark,
                level: .vivid, ground: bg, width: 320, height: 180)
            var actualBar: [NSColor] = []
            for y in 0..<canvas.height {
                var row: [NSColor] = []
                for x in 0..<canvas.width {
                    let v = canvas.rgba(x, y)
                    let c = NSColor(srgbRed: v.r, green: v.g, blue: v.b, alpha: v.a)
                    if v.a > 0.995, hue(c) != nil { row.append(c) }
                }
                if row.count > actualBar.count { actualBar = row }
            }
            guard actualBar.count >= 24, actualBar.count <= 64 else {
                XCTFail("INSTRUMENT_INVALID: actual one-series Canvas bar was not delivered")
                throw Invalid.delivery
            }
            XCTAssertTrue(smooth(actualBar), "The actual Canvas must not turn the shared gradient into hard bands")
            XCTAssertEqual(families(actualBar).count, 4)
            for c in actualBar { XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(c, bg), 3) }
            for side: CGFloat in [6, 8] { for scale: CGFloat in [1, 2] {
                let small = try render(Rectangle().fill(fill.style), dark: dark, level: .vivid,
                    ground: bg, width: side, height: side, scale: scale)
                XCTAssertGreaterThanOrEqual(families(strip(small)).count, 3, "Under8pt must remain multicolour")
                XCTAssertGreaterThanOrEqual(Set(strip(small).map(key)).count, min(4, small.width))
            } }
            let off = ProviderIdentityPalette.fill("gemini", dark: dark, level: .off, background: bg)
            let normal = try render(Rectangle().fill(off.style), dark: dark, level: .off,
                                    ground: bg, width: 120, height: 8)
            XCTAssertFalse(smooth(strip(normal))); XCTAssertLessThan(families(strip(normal)).count, 3)
        } }
    }

    func testActualLegendAndGraphSwiftUITextUseGradientInsteadOfOneInk() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        for dark in [false, true] { for selected in [false, true] {
            let bg = try ground(dark, selected: selected)
            let leaves: [(String, AnyView, Int)] = [
                ("legend", AnyView(UsageLegend(agents: ["gemini"])), 30), // exclude actual10pt swatch+5pt gap at2x
                ("graph", AnyView(SessionGraphSourceBadge(source: "gemini", account: "fixture")), 0)
            ]
            for (name, leaf, start) in leaves {
                let title = name == "legend" ? "Gemini CLI" : "gemini · fixture"
                let font: Font = name == "legend" ? HomeType.secondary : .caption2
                // Independent high-contrast four-hue text and solid opposite
                // validate coverage at these real fonts before grading a leaf.
                let safe = try sourceHex.map { hex -> NSColor in
                    let seed = try XCTUnwrap(NSColor(hex: hex))
                    return TranscriptContrast.blend(seed, over: dark ? .white : .black, alpha: dark ? 0.18 : 0.22)
                }
                let control = Text(title).font(font).foregroundStyle(LinearGradient(
                    colors: safe.map { Color(nsColor: $0) }, startPoint: .leading, endPoint: .trailing))
                let solid = Text(title).font(font).foregroundStyle(Color(nsColor: safe[0]))
                let good = colors(try render(control, dark: dark, level: .vivid, ground: bg, width: 180, height: 32))
                let bad = colors(try render(solid, dark: dark, level: .vivid, ground: bg, width: 180, height: 32))
                guard good.count >= 6, families(good).count == 4, families(bad).count != 4,
                      good.allSatisfy({ TranscriptContrast.ratio($0, bg) >= 4.6 }) else {
                    XCTFail("INSTRUMENT_INVALID: known gradient text/solid opposite did not discriminate at \(name) font")
                    throw Invalid.controls
                }
                let p = try render(leaf, dark: dark, level: .vivid, ground: bg, width: 180, height: 32)
                let visible = colors(p, minimumX: start, alpha: 0.1)
                guard visible.count >= 12 else {
                    XCTFail("INSTRUMENT_INVALID: actual \(name) text leaf did not paint")
                    throw Invalid.delivery
                }
                let ink = colors(p, minimumX: start)
                XCTAssertGreaterThanOrEqual(ink.count, 6, "Gradient text needs actual opaque interior samples: \(name)")
                XCTAssertEqual(families(ink).count, 4, "Actual gradient-capable SwiftUI text remained one ink: \(name)")
                if name == "legend" {
                    // No backplate is painted by this leaf. Graph's translucent
                    // gradient capsule needs its own worst-ground API control.
                    for c in ink { XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(c, bg), 4.6) }
                }
                let neutral = try render(leaf, dark: dark, level: .off, ground: bg, width: 180, height: 32)
                XCTAssertLessThan(families(colors(neutral, minimumX: start)).count, 3,
                                  "Off cannot retain gradient text: \(name)")
            }
        } }
    }

    func testActualNoteAvatarRingIsCachedGradientAndOffRetainsNeutralDisc() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        func ring(_ image: NSImage) throws -> [NSColor] {
            let bitmap = try XCTUnwrap(NSBitmapImageRep(data: XCTUnwrap(image.tiffRepresentation)))
            let p = try ProviderRasterReceivingPixels.decode(XCTUnwrap(bitmap.cgImage))
            var result: [NSColor] = []
            for y in 0..<p.height { for x in 0..<p.width {
                let nx = (CGFloat(x) + 0.5) * 30 / CGFloat(p.width) - 15
                let ny = (CGFloat(y) + 0.5) * 30 / CGFloat(p.height) - 15
                let radius = (nx * nx + ny * ny).squareRoot(), c = p.rgba(x, y)
                if (12...13.4).contains(radius), c.a > 0.995 {
                    result.append(NSColor(srgbRed: c.r, green: c.g, blue: c.b, alpha: c.a))
                }
            } }
            guard result.count >= 12 else { throw Invalid.delivery }
            return result
        }
        let sender = OperatorNoteSender(provider: "gemini")
        for dark in [false, true] {
            let image = OperatorNoteAvatar.image(for: sender, px: 30, dark: dark, level: .vivid)
            XCTAssertNotNil(image.representations.first as? NSBitmapImageRep,
                            "Gradient avatar must cache an actual bitmap; draw-time gradient handlers are insufficient")
            XCTAssertEqual(families(try ring(image)).count, 4, "Outer ring stayed neutral while only the central glyph changed")
            let before = OperatorNoteAvatar.drawCountForTesting
            for _ in 0..<8 {
                XCTAssertTrue(OperatorNoteAvatar.image(for: sender, px: 30, dark: dark, level: .vivid) === image)
            }
            XCTAssertEqual(OperatorNoteAvatar.drawCountForTesting, before)
            let off = OperatorNoteAvatar.image(for: sender, px: 30, dark: dark, level: .off)
            let other = OperatorNoteAvatar.image(for: OperatorNoteSender(provider: "local"), px: 30, dark: dark, level: .off)
            XCTAssertEqual(Set(try ring(off).map(key)), Set(try ring(other).map(key)))
            XCTAssertLessThan(families(try ring(off)).count, 3)
        }
    }

    func testExistingFillNeverCrossesItsImportedMidtoneGroundBetweenFittedStops() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let bg = try XCTUnwrap(NSColor(hex: "777777"))
        let healthy = LinearGradient(colors: [.black, Color(nsColor: try XCTUnwrap(NSColor(hex: "1C1C1C")))],
            startPoint: .leading, endPoint: .trailing)
        let crossing = LinearGradient(colors: [.black, .white], startPoint: .leading, endPoint: .trailing)
        let good = strip(try render(healthy, dark: false, level: .vivid, ground: bg, width: 120, height: 8))
        let bad = strip(try render(crossing, dark: false, level: .vivid, ground: bg, width: 120, height: 8))
        guard good.allSatisfy({ TranscriptContrast.ratio($0, bg) >= 3 }),
              bad.contains(where: { TranscriptContrast.ratio($0, bg) < 3 }) else {
            XCTFail("INSTRUMENT_INVALID: same-side and crossing ramps must discriminate on the imported midtone")
            throw Invalid.controls
        }
        let fill = ProviderIdentityPalette.fill("gemini", dark: false, level: .vivid, background: bg)
        let actual = strip(try render(Rectangle().fill(fill.style), dark: false, level: .vivid,
            ground: bg, width: 120, height: 8))
        let minimum = actual.map { TranscriptContrast.ratio($0, bg) }.min() ?? 0
        XCTAssertGreaterThanOrEqual(minimum, 3,
            "A seed on the opposite contrast side must not survive and cross the imported ground between stops")
    }

    func testExistingSingleInkFallbackIsGoogleBlueOnBothThemes() {
        XCTAssertEqual(ProviderIdentityPalette.solidHex(.gemini, dark: false), "4285F4")
        XCTAssertEqual(ProviderIdentityPalette.solidHex(.gemini, dark: true), "4285F4")
    }
}
#endif
