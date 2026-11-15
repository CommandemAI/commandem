#if DEBUG
import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Receiving lead only. Measure actual typed presentation ink composited at
/// the two existing capsule opacity values; no token/fitter treatment guessed.
@MainActor
final class OverviewCapsuleContrastReceivingTests: XCTestCase {
    func testTypedCapsuleInkMeetsTextContrastOnItsActualTintedGround() throws {
        var measured = 0
        for dark in [false, true] {
            let palette = TranscriptPalette(.init(dark: dark, accent: .systemPurple, status: .standard, theme: nil))
            for level in [ChatColourLevel.calm, .balanced, .vivid, .off] {
                let appearance = OverviewAppearance.cached(palette: palette, level: level)
                for (label, tone) in [("neutral", HomeTone.neutral), ("needs-you", .needsYou), ("failed", .failed), ("good", .good)] {
                    let ink = try XCTUnwrap(NSColor(appearance.capsuleInk(tone)).usingColorSpace(.sRGB))
                    let tint = try XCTUnwrap(NSColor(appearance.tone(tone)).usingColorSpace(.sRGB))
                    let opacity: CGFloat = tone == .neutral ? 0.12 : 0.16
                    let ground = TranscriptContrast.blend(tint, over: appearance.card, alpha: opacity)
                    let contrast = TranscriptContrast.ratio(ink, ground)
                    print("OVERVIEW_CAPSULE_CONTRAST dark=\(dark) level=\(level.rawValue) tone=\(label) alpha=\(opacity) ratio=\(contrast) ink=\(TranscriptContrast.rgb(ink)) ground=\(TranscriptContrast.rgb(ground))")
                    XCTAssertGreaterThanOrEqual(contrast, 4.5,
                        "OVERVIEW_CAPSULE_CONTRAST: ink was fitted to card but is painted on an actual tinted capsule")
                    measured += 1
                }
            }
        }
        XCTAssertEqual(measured, 32)
    }
}
#endif
