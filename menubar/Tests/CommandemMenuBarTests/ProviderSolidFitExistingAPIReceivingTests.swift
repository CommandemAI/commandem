#if DEBUG
import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Supplement receiver. On uncorrected v4 the source-coloured ground is a
/// discriminating counterexample: each raw solid has contrast exactly one.
@MainActor
final class ProviderSolidFitExistingAPIReceivingTests: XCTestCase {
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
}
#endif
