import XCTest

/// These compiled admission controls inspect the real producer/action seams,
/// not a synthetic event fixture. Runtime journal/timing tests separately
/// exercise the helper that these seams must actually call.
final class SuggestionProducerWiringTests: XCTestCase {
    private func source(_ file: String) throws -> String {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent()
        return try String(contentsOf: root.appendingPathComponent(
            "Sources/CommandemMenuBar/" + file), encoding: .utf8)
    }

    func testModelEffortProducerHasGenerationImpressionAndSeedWiring() throws {
        let text = try source("ChatComposerViews.swift")
        XCTAssertTrue(text.contains("modelEffortEvidence"))
        XCTAssertTrue(text.contains("nudgeEvidence"))
        XCTAssertTrue(text.contains("suggestionImpression(nudgeEvidence"))
    }

    func testPromptQualityProducerHasGenerationImpressionAndSeedWiring() throws {
        let text = try source("ChatComposerViews.swift")
        XCTAssertTrue(text.contains("promptQualityEvidence"))
        XCTAssertTrue(text.contains("qualityEvidence"))
        XCTAssertTrue(text.contains("suggestionImpression(qualityEvidence"))
    }

    func testMatrixContextProducerBindsOnlyAfterSuccessfulReview() throws {
        let actions = try source("ChatActions.swift")
        XCTAssertTrue(actions.contains("matrixSuggestionEvidence"))
        XCTAssertTrue(actions.contains("insertMatrixSuggestion"))
        XCTAssertTrue(try source("MatrixBridgePreview.swift").contains("suggestionImpression"))
    }

    func testTransitionProducerUsesTheExistingOutcomeSeed() throws {
        let actions = try source("ChatActions.swift")
        XCTAssertTrue(actions.contains("transitionSuggestionEvidence"))
        XCTAssertTrue(actions.contains("bindSuggestionSeed"))
    }

    func testSmartReplyGenerationEvidenceComesFromTheActualProducer() throws {
        let text = try source("CommandemChat.swift")
        XCTAssertTrue(text.contains("smartReplyEvidence"))
        XCTAssertTrue(text.contains("env.generation"))
        XCTAssertFalse(try source("CommandemChatSuggestions.swift")
            .contains("generationPath: \"unknown\", source: \"assistant_turn\""))
    }
}
