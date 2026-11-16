import AppKit
import DesignTokens
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Finite ImageRenderer receiving comparison of existing pure SwiftUI leaves.
/// No NSWindow, owner preferences, provider, screenshot or native-parity claim.
@MainActor
final class ProviderOwnerFillReceivingTests: XCTestCase {
    private enum Invalid: Error { case dimensions, gradientControl, solidControl, actualSegment, vividOpposite }
    private struct Pixel {
        let r: CGFloat
        let g: CGFloat
        let b: CGFloat
        var chroma: CGFloat { max(r, max(g, b)) - min(r, min(g, b)) }
    }
    private let expectedStops = ["4285F4", "EA4335", "FBBC04", "34A853"]
    private var days: [UsageChartDay] {
        [.init(key: "2026-11-16", label: "Nov 16", perAgent: ["gemini": 1000], cacheRead: 0)]
    }

    private func render<V: View>(_ content: V, level: ChatColourLevel,
                                  width: CGFloat = 320, height: CGFloat = 180) throws -> [Pixel] {
        // Existing typed environment: set colour directly so legacy Off is not
        // reparsed into chatDefault. All other look values stay identical.
        var look = TranscriptLookPrefs.Values.neutral
        look.colour = level
        let palette = TranscriptPalette(.init(dark: false, accent: .systemPurple, status: .standard, theme: nil))
        let view = content
            .environment(\.transcriptLook, look)
            .environment(\.transcriptPalette, palette)
            .environment(\.colorScheme, .light)
            .frame(width: width, height: height, alignment: .topLeading)
            .background(Color.white)
        let renderer = ImageRenderer(content: view)
        renderer.scale = 2
        renderer.isOpaque = true
        let image = try XCTUnwrap(renderer.cgImage, "INSTRUMENT_INVALID: actual leaf produced no image")
        let bitmap = NSBitmapImageRep(cgImage: image)
        guard bitmap.pixelsWide == Int(width * 2), bitmap.pixelsHigh == Int(height * 2) else {
            XCTFail("INSTRUMENT_INVALID: actual ImageRenderer dimensions differ")
            throw Invalid.dimensions
        }
        var pixels: [Pixel] = []
        for y in 0..<bitmap.pixelsHigh {
            for x in 0..<bitmap.pixelsWide {
                let colour = try XCTUnwrap(bitmap.colorAt(x: x, y: y)?.usingColorSpace(.sRGB))
                pixels.append(.init(r: colour.redComponent, g: colour.greenComponent, b: colour.blueComponent))
            }
        }
        return pixels
    }

    private func hue(_ pixel: Pixel) -> CGFloat? {
        let highest = max(pixel.r, max(pixel.g, pixel.b))
        let lowest = min(pixel.r, min(pixel.g, pixel.b))
        let delta = highest - lowest
        guard delta > 0.08 else { return nil } // exclude neutral text, grid and background
        var value: CGFloat
        if highest == pixel.r { value = (pixel.g - pixel.b) / delta }
        else if highest == pixel.g { value = (pixel.b - pixel.r) / delta + 2 }
        else { value = (pixel.r - pixel.g) / delta + 4 }
        value *= 60
        if value < 0 { value += 360 }
        return value
    }

    private func hueFamilyCoverage(_ pixels: [Pixel]) throws -> [Bool] {
        let actual = pixels.compactMap(hue)
        return try expectedStops.map { hex in
            let colour = try XCTUnwrap(NSColor(hex: hex))
            let rgb = TranscriptContrast.rgb(colour)
            let expected = try XCTUnwrap(hue(.init(r: rgb.r, g: rgb.g, b: rgb.b)))
            return actual.contains { candidate in
                let distance = abs(candidate - expected)
                return min(distance, 360 - distance) <= 12
            }
        }
    }

    private func chromaticPixels(_ pixels: [Pixel]) -> Int {
        // The chart's existing warm-neutral axes stay below this floor. The
        // actual 0.18 provider capsule and solid/gradient bars exceed it.
        pixels.filter { $0.chroma > 0.05 }.count
    }

    func testGeminiActualCanvasFillContainsAllFourHueFamiliesAfterFitting() throws {
        XCTAssertEqual(DesignTokens.ProviderGradient.Gemini.stopHexes, expectedStops)
        // Independently authored opposite controls use the same renderer and
        // pixel detector. A detector that always says gradient must fail here.
        // Fit references through the actual existing production fitter on the
        // delivered palette ground. Hue survives its lightness adjustment;
        // rendered pixels are not required to equal the raw token RGB bytes.
        let ground = TranscriptPalette.lightBackground
        let fitted = try expectedStops.map { hex -> NSColor in
            legible(try XCTUnwrap(NSColor(hex: hex)), on: ground)
        }
        let gradient = LinearGradient(colors: fitted.map { Color(nsColor: $0) },
            startPoint: .leading, endPoint: .trailing).frame(width: 120, height: 24)
        guard try hueFamilyCoverage(render(gradient, level: .vivid)) == [true, true, true, true] else {
            XCTFail("INSTRUMENT_INVALID: known four-stop reference was not discriminated")
            throw Invalid.gradientControl
        }
        let solid = Rectangle().fill(Color(nsColor: fitted[3])).frame(width: 120, height: 24)
        guard try hueFamilyCoverage(render(solid, level: .vivid)) != [true, true, true, true] else {
            XCTFail("INSTRUMENT_INVALID: single solid was mistaken for four stops")
            throw Invalid.solidControl
        }

        let actual = try render(UsageBarChart(days: days, agents: ["gemini"]), level: .vivid)
        guard chromaticPixels(actual) > 50 else {
            XCTFail("INSTRUMENT_INVALID: actual baseline Canvas delivered no coloured segment")
            throw Invalid.actualSegment
        }
        print("OWNER_PROVIDER_FILL actualCanvasHueFamilyCoverage=\(try hueFamilyCoverage(actual)) fittedReferenceGradient=true fittedSolidOpposite=false")
        XCTAssertEqual(try hueFamilyCoverage(actual), [true, true, true, true],
                       "Actual Gemini Canvas segment must receive all four declared hue families after surface fitting")
    }

    func testExistingTypedOffRemovesUsageAndGraphProviderChromaWithVividOpposite() throws {
        let leaves: [(String, AnyView)] = [
            ("Usage Canvas", AnyView(UsageBarChart(days: days, agents: ["gemini"]))),
            ("Session Graph badge", AnyView(SessionGraphSourceBadge(source: "gemini", account: "fixture"))),
        ]
        for (name, leaf) in leaves {
            let vivid = try render(leaf, level: .vivid)
            let off = try render(leaf, level: .off)
            guard chromaticPixels(vivid) > 50 else {
                XCTFail("INSTRUMENT_INVALID: \(name) Vivid opposite delivered no provider colour")
                throw Invalid.vividOpposite
            }
            print("OWNER_PROVIDER_OFF leaf=\(name) vividChromaticPixels=\(chromaticPixels(vivid)) offChromaticPixels=\(chromaticPixels(off))")
            XCTAssertEqual(chromaticPixels(off), 0,
                           "\(name) ignored the delivered typed Off policy")
        }
    }
}
