#if DEBUG
import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Supplemental treatment-only proof. Keep separate from the existing-API
/// receiver that must first demonstrate the untouched product's semantic RED.
@MainActor
final class GeminiGradientContrastTreatmentTests: XCTestCase {
    private func samples(_ colors: [NSColor]) -> [NSColor] {
        guard let last = colors.last else { return [] }
        var result: [NSColor] = []
        for i in 0..<max(0, colors.count - 1) {
            let a = TranscriptContrast.rgb(colors[i]), b = TranscriptContrast.rgb(colors[i + 1])
            for j: CGFloat in [0, 0.25, 0.5, 0.75] {
                result.append(NSColor(srgbRed: a.r + (b.r - a.r) * j,
                    green: a.g + (b.g - a.g) * j, blue: a.b + (b.b - a.b) * j, alpha: 1))
            }
        }
        result.append(last)
        return result
    }
    // Independent WCAG calculation, on explicit sRGB output samples.
    private func luminance(_ color: NSColor) -> Double {
        let x = TranscriptContrast.rgb(color)
        func linear(_ c: CGFloat) -> Double {
            let d = Double(c)
            return d <= 0.04045 ? d / 12.92 : pow((d + 0.055) / 1.055, 2.4)
        }
        return 0.2126 * linear(x.r) + 0.7152 * linear(x.g) + 0.0722 * linear(x.b)
    }
    private func minimumRatio(inks: [NSColor], grounds: [NSColor]) -> Double {
        let fg = inks.map(luminance), bg = grounds.map(luminance)
        var result = Double.infinity
        for a in fg { for b in bg { result = min(result, (max(a, b) + 0.05) / (min(a, b) + 0.05)) } }
        return result
    }
    func testEveryDenseRampAndInterpolationSampleMeetsTextAndFillContrastOnActualBackplates() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        guard minimumRatio(inks: [.black], grounds: [.white]) >= 20.99,
              minimumRatio(inks: [.white], grounds: [.white]) < 4.6 else {
            XCTFail("INSTRUMENT_INVALID: independent contrast routine did not distinguish black/white and white/white")
            return
        }
        for dark in [false, true] { for selected in [false, true] {
            let base = try XCTUnwrap(NSColor(hex: dark ? "242832" : "F7F5EF"))
            let accent = try XCTUnwrap(NSColor(hex: dark ? "80B9ED" : "245B98"))
            let chip = ToolbarChromeChip.fill(selected: selected, style: .glass, accent: accent)
            let glassGround = TranscriptContrast.blend(chip, over: base, alpha: chip.alphaComponent)
            // Imported midtone convicts the bare-pane direction assumption:
            // the .18 dark fill changes which extreme can satisfy text4.6.
            for ground in [glassGround, try XCTUnwrap(NSColor(hex: "777777"))] {
            let fill = ProviderIdentityPalette.gradientPaint(on: ground, minimum: 3)
            XCTAssertEqual(fill.colors.count, 65, "Dense cached ramp is the actual continuous treatment")
            let fillSamples = samples(fill.colors)
            XCTAssertGreaterThanOrEqual(minimumRatio(inks: fillSamples, grounds: [ground]), 3,
                "Every fill stop and intermediate sample must fit its actual selected/theme ground")
            for opacity: CGFloat in [0, 0.18] {
                let actualGrounds = opacity == 0 ? [ground] : fillSamples.map {
                    TranscriptContrast.blend($0, over: ground, alpha: opacity)
                }
                let text = ProviderIdentityPalette.gradientPaint(on: ground, minimum: 4.6, fillOpacity: opacity)
                XCTAssertEqual(text.colors.count, 65)
                XCTAssertGreaterThanOrEqual(minimumRatio(inks: samples(text.colors), grounds: actualGrounds), 4.6,
                    "Every text ramp sample must fit every actual .18 capsule composite, including selected-dark")
                let same = ProviderIdentityPalette.gradientPaint(on: ground, minimum: 4.6, fillOpacity: opacity)
                XCTAssertTrue(text === same, "A repeated identical text-ramp request must reuse the cached paint")
            }
            }
        } }
    }
}
#endif
