#if DEBUG
import XCTest
@testable import CommandemMenuBar

/// The final matrix must deliver the named typed value to the real document style.
/// This is fixture-input proof; actual PNG decoding and visual review stay separate.
@MainActor
final class ProviderHueFinalDocumentLevelReceivingTests: XCTestCase {
    func testAllFourTypedLevelsReachTheDocumentStyleForEveryFinalPreset() {
        for preset in [ChatStylePreset.conversation, .page, .console] {
            for level in ChatColourLevel.allCases {
                let look = ProviderHueFinalDocumentFixture.look(preset: preset, level: level)
                XCTAssertEqual(look.colour, level,
                    "FIXTURE_LEVEL_NOT_DELIVERED preset=\(preset.rawValue) requested=\(level.rawValue) actual=\(look.colour.rawValue)")
                var style = TranscriptDoc.Style(bodySize: 14, designName: preset.values.design, agentName: "Claude")
                style.apply(look: look)
                XCTAssertEqual(style.colour, level,
                    "DOCUMENT_STYLE_LEVEL_NOT_DELIVERED preset=\(preset.rawValue) requested=\(level.rawValue) actual=\(style.colour.rawValue)")
            }
        }
    }

    func testTheFixtureChangesOnlyTheTypedColourAndPreservesPresetStructure() {
        for preset in [ChatStylePreset.conversation, .page, .console] {
            for level in ChatColourLevel.allCases {
                let actual = ProviderHueFinalDocumentFixture.look(preset: preset, level: level)
                let values = preset.values
                var expected = TranscriptLookPrefs.Values(
                    familyRaw: "", lineSpacingRaw: values.lineSpacing, wrapCode: false, densityRaw: values.density,
                    userFillRaw: values.userFill, agentFillRaw: values.agentFill, measure: values.measure,
                    columnRaw: values.column, colourRaw: level.rawValue)
                expected.colour = level
                XCTAssertEqual(actual, expected, "preset=\(preset.rawValue) level=\(level.rawValue)")
            }
        }
    }

    func testLegacyTypedOffDoesNotBecomeASelectableOrPersistedChatOption() {
        XCTAssertEqual(ChatColourLevel.selectable, [.calm, .balanced, .vivid])
        XCTAssertEqual(ChatColourLevel.parse("off"), .chatDefault)
        for level in [ChatColourLevel.calm, .balanced, .vivid] {
            XCTAssertEqual(ChatColourLevel.parse(level.rawValue), level)
        }
    }
}
#endif
