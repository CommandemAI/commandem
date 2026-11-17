#if DEBUG
import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Supplement receiver. On uncorrected v4 the source-coloured ground is a
/// discriminating counterexample: each raw solid has contrast exactly one.
@MainActor
final class ProviderFillGroundReceivingTests: XCTestCase {
    private func solid(_ fill: ProviderIdentityPalette.Fill) throws -> NSColor {
        guard case let .solid(color) = fill else {
            XCTFail("Known non-Gemini provider must deliver a solid fill")
            throw Invalid.fill
        }
        return NSColor(color)
    }
    private enum Invalid: Error { case fill }
    private func same(_ a: NSColor, _ b: NSColor, file: StaticString = #filePath, line: UInt = #line) {
        let x = TranscriptContrast.rgb(a), y = TranscriptContrast.rgb(b)
        XCTAssertEqual(x.r, y.r, accuracy: 0.002, file: file, line: line)
        XCTAssertEqual(x.g, y.g, accuracy: 0.002, file: file, line: line)
        XCTAssertEqual(x.b, y.b, accuracy: 0.002, file: file, line: line)
    }
    func testSourceColouredGroundRefusesRawSolidsAndFitsAllFourKnownProviders() throws {
        for dark in [false, true] {
            let appearance = try XCTUnwrap(NSAppearance(named: dark ? .darkAqua : .aqua))
            var result: Result<Void, Error>!
            appearance.performAsCurrentDrawingAppearance {
                result = Result {
                    for id in [ProviderIdentityPalette.Identity.claude, .codex, .antigravity, .copilot] {
                        let seed = try XCTUnwrap(ProviderIdentityPalette.solidSeed(id, dark: dark))
                        XCTAssertEqual(TranscriptContrast.ratio(seed, seed), 1, accuracy: 0.001,
                            "Independent raw-colour counterexample must discriminate")
                        for level in [ChatColourLevel.calm, .balanced, .vivid] {
                            let actual = try self.solid(ProviderIdentityPalette.fill(id.rawValue, dark: dark,
                                level: level, background: seed))
                            XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(actual, seed), 3,
                                "Every known solid must fit its supplied ground: \(id) \(level) \(dark)")
                        }
                    }
                }
            }
            try result.get()
        }
    }
    private func theme(dark: Bool) -> LoadedTheme {
        let foreground = dark ? "EEEEEE" : "222222"
        let syntax = SyntaxColors(comment: foreground, string: foreground, keyword: foreground,
            number: foreground, function: foreground, type: foreground, variable: foreground, constant: foreground)
        return LoadedTheme(name: "Provider ground receiving fixture", appearance: dark ? "dark" : "light",
            background: "64625F", foreground: foreground, accent: "8534F3",
            editorBackground: "64625F", editorForeground: foreground,
            terminalBackground: "64625F", terminalForeground: foreground,
            ansi: Array(repeating: foreground, count: 16), status: nil, syntax: syntax,
            surfaces: ThemeSurfaces(base: "64625F", surface: "686968", elevated: "6C7081", sidebar: "64625F", inset: "64625F"), chrome: nil)
    }
    func testNilPaletteUsesCurrentWindowGroundAndElevatedHostUsesItsActualThemeSurface() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        for dark in [false, true] {
            ThemeStore.verificationOverride = theme(dark: dark)
            let base = try XCTUnwrap(NSColor(hex: "64625F")), elevated = try XCTUnwrap(NSColor(hex: "6C7081"))
            same(ProviderIdentityPalette.windowGround(dark: dark), base)
            same(ProviderIdentityPalette.elevatedGround(dark: dark, fallbackOpacity: 0.07), elevated)
            same(ProviderIdentityPalette.elevatedGround(dark: dark, fallbackOpacity: 0.06), elevated)
            for name in ["claude", "codex", "antigravity", "copilot"] {
                let inferred = try solid(UsagePalette.fill(name, dark: dark, level: .vivid, palette: nil))
                XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(inferred, base), 3)
                let host = try solid(UsagePalette.fill(name, dark: dark, level: .vivid, palette: nil, background: elevated))
                XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(host, elevated), 3)
            }
        }
    }
    func testOffAndUnknownRemainNeutralAndGeminiStillHasOrderedFourStopFill() throws {
        let anchors = try ["4285F4", "EA4335", "FBBC04", "34A853"].map { try XCTUnwrap(NSColor(hex: $0)) }
        let interpolate: (NSColor, NSColor, CGFloat) -> NSColor = { left, right, amount in
            let a = TranscriptContrast.rgb(left), b = TranscriptContrast.rgb(right)
            return NSColor(srgbRed: a.r + (b.r - a.r) * amount,
                           green: a.g + (b.g - a.g) * amount,
                           blue: a.b + (b.b - a.b) * amount, alpha: 1)
        }
        let reference: (Int) -> NSColor = { index in
            let position = CGFloat(index) * 3 / 64
            let segment = min(2, Int(position))
            return interpolate(anchors[segment], anchors[segment + 1], position - CGFloat(segment))
        }
        // A common black/white contrast fit preserves this chromatic direction.
        // Compare independent owner-anchor interpolation, not fitted brightness.
        let chromatic: (NSColor) -> [CGFloat] = { color in
            let rgb = TranscriptContrast.rgb(color), values = [rgb.r, rgb.g, rgb.b]
            let low = values.min()!, span = values.max()! - low
            XCTAssertGreaterThan(span, 0.01, "A neutral ramp cannot satisfy provider hue order")
            return values.map { ($0 - low) / max(span, 0.0001) }
        }
        let sameHue: (NSColor, NSColor) -> Bool = { left, right in
            zip(chromatic(left), chromatic(right)).allSatisfy { pair in abs(pair.0 - pair.1) <= 0.002 }
        }
        XCTAssertTrue(sameHue(anchors[0], reference(0)), "Known ordered anchor must be admitted")
        XCTAssertFalse(sameHue(anchors[3], reference(0)), "Reversed anchors must be refused")
        XCTAssertFalse(sameHue(anchors[0], reference(10)), "A held blue band must not pass an interpolated sample")
        for dark in [false, true] {
            for name in ["claude", "codex", "antigravity", "copilot", "gemini", "other"] {
                guard case .neutral = ProviderIdentityPalette.fill(name, dark: dark, level: .off, background: .white)
                else { return XCTFail("Off must remain neutral") }
            }
            for name in ["local", "grok", "custom", "Gemini CLI"] {
                guard case .neutral = ProviderIdentityPalette.fill(name, dark: dark, level: .vivid, background: .white)
                else { return XCTFail("Unknown exact series stays neutral") }
            }
            guard case let .gradient(raw) = ProviderIdentityPalette.fill("gemini", dark: dark, level: .vivid)
            else { return XCTFail("Gemini retains its four owner-specified source anchors") }
            XCTAssertEqual(raw.stops.count, 4)
            for (index, pair) in zip(raw.stops, anchors).enumerated() {
                XCTAssertEqual(pair.0.location, CGFloat(index) / 3, accuracy: 0.0001)
                same(NSColor(pair.0.color), pair.1)
            }
            guard case let .gradient(value) = ProviderIdentityPalette.fill("gemini", dark: dark, level: .vivid, background: .white)
            else { return XCTFail("Gemini retains gradient rather than preview solid") }
            XCTAssertEqual(value.stops.count, 65, "Contrast fitting samples the smooth four-anchor source ramp")
            guard value.stops.count == 65 else { continue }
            for (index, stop) in value.stops.enumerated() {
                XCTAssertEqual(stop.location, CGFloat(index) / 64, accuracy: 0.0001)
                XCTAssertTrue(sameHue(NSColor(stop.color), reference(index)),
                              "Fitted sample \(index) must retain blue-red-yellow-green interpolation order")
                XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(NSColor(stop.color), .white), 3)
            }
            for index in 0..<(value.stops.count - 1) {
                for amount: CGFloat in [0.25, 0.5, 0.75] {
                    let between = interpolate(NSColor(value.stops[index].color), NSColor(value.stops[index + 1].color), amount)
                    XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(between, .white), 3,
                                               "Interpolation between fitted stops must retain fill contrast")
                }
            }
        }
    }
}
#endif
