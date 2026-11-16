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
        for dark in [false, true] {
            for name in ["claude", "codex", "antigravity", "copilot", "gemini", "other"] {
                guard case .neutral = ProviderIdentityPalette.fill(name, dark: dark, level: .off, background: .white)
                else { return XCTFail("Off must remain neutral") }
            }
            for name in ["local", "grok", "custom", "Gemini CLI"] {
                guard case .neutral = ProviderIdentityPalette.fill(name, dark: dark, level: .vivid, background: .white)
                else { return XCTFail("Unknown exact series stays neutral") }
            }
            guard case let .gradient(value) = ProviderIdentityPalette.fill("gemini", dark: dark, level: .vivid, background: .white)
            else { return XCTFail("Gemini retains gradient rather than preview solid") }
            XCTAssertEqual(value.stops.count, 4)
            for (index, stop) in value.stops.enumerated() {
                XCTAssertEqual(stop.location, CGFloat(index) / 3, accuracy: 0.0001)
                XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(NSColor(stop.color), .white), 3)
            }
        }
    }
}
#endif
