import XCTest
@testable import CommandemMenuBar

final class ChatPromptQualityTests: XCTestCase {
    func testVagueEstimateBecomesAReasonedWarning() throws {
        let data = #"{"vague":true,"specificity_score":2,"specificity_reason":"coding ask with no file path"}"#.data(using: .utf8)!
        let estimate = try JSONDecoder().decode(SpecificityEstimate.self, from: data)
        let warning = try XCTUnwrap(ChatPromptQuality.warning(for: estimate))
        XCTAssertEqual(warning.score, 2)
        XCTAssertEqual(warning.message,
                       "Add a little more detail — coding ask with no file path")
    }

    func testSpecificEstimateDoesNotWarn() {
        XCTAssertNil(ChatPromptQuality.warning(for: .init(vague: false, score: 0, reason: "")))
    }

    func testAnalysisWaitsForTwoWords() {
        XCTAssertLessThan(ChatPromptQuality.wordCount("fix"), ChatPromptQuality.minimumWords)
        XCTAssertGreaterThanOrEqual(ChatPromptQuality.wordCount("fix it"),
                                    ChatPromptQuality.minimumWords)
    }
}
