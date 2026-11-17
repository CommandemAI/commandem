#if DEBUG
import AppKit
import DesignTokens
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProviderSeedContextTests: XCTestCase {
    func testPreviewChangesOnlyGeminiSolidAndProductionStaysGenerated() {
        for dark in [false, true] {
            XCTAssertEqual(ProviderIdentityPalette.solidHex(.gemini, dark: dark),
                           dark ? DesignTokens.Provider.Gemini.darkHex : DesignTokens.Provider.Gemini.lightHex)
            XCTAssertEqual(ProviderIdentityPalette.solidHex(.gemini, dark: dark, context: .geminiBluePreview), "4285F4")
            XCTAssertEqual(ProviderIdentityPalette.solidHex(.gemini, dark: dark, context: .geminiVioletPreview), "9476C5")
            for identity in ProviderIdentityPalette.Identity.allCases where identity != .gemini {
                let production = ProviderIdentityPalette.solidHex(identity, dark: dark)
                XCTAssertEqual(ProviderIdentityPalette.solidHex(identity, dark: dark, context: .geminiBluePreview), production)
                XCTAssertEqual(ProviderIdentityPalette.solidHex(identity, dark: dark, context: .geminiVioletPreview), production)
            }
        }
    }
    func testPaletteAndDocumentCacheKeysSeparateBothPreviewsWithoutChangingStatus() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let contexts: [ProviderSeedContext] = [.production, .geminiBluePreview, .geminiVioletPreview]
        let palettes = contexts.map { TranscriptPalette(.init(dark: false, accent: .systemPurple, status: .standard,
                                                             theme: nil, providerSeeds: $0)) }
        XCTAssertEqual(Set(palettes.map(\.key)).count, 3)
        for token: TranscriptPalette.Token in [.good, .bad, .warn, .info, .ink, .you] {
            for palette in palettes.dropFirst() { XCTAssertEqual(palette.color(token), palettes[0].color(token)) }
        }
        let look = ProviderIdentityPalette.look(level: .vivid)
        let styles = contexts.map { TranscriptDoc.Style.chat(fontSizeName: "100", designName: "System", bubbleName: "Blue",
            agentName: "Gemini", look: look, dark: false, accentName: "system", providerSeeds: $0) }
        XCTAssertEqual(Set(styles).count, 3)
        XCTAssertEqual(Set(styles.map(\.paletteKey)).count, 3)
    }
    func testFillPolicyKeepsGradientInBothPreviewsAndOffUnknownNeutral() {
        for context: ProviderSeedContext in [.production, .geminiBluePreview, .geminiVioletPreview] {
            for level in ChatColourLevel.allCases {
                let fill = ProviderIdentityPalette.fill("gemini", dark: false, level: level, context: context)
                if level == .off {
                    guard case .neutral = fill else { return XCTFail("Off must be neutral") }
                } else {
                    guard case let .gradient(gradient) = fill else { return XCTFail("Gemini must keep gradient fill") }
                    XCTAssertEqual(gradient.stops.count, 4)
                }
                for name in ["other", "local", "grok", "Gemini CLI", "custom"] {
                    guard case .neutral = ProviderIdentityPalette.fill(name, dark: false, level: level, context: context)
                    else { return XCTFail("Unknown exact series must remain untinted") }
                }
            }
        }
    }
}
#endif
