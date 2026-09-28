import XCTest
@testable import CommandemMenuBar

final class ChatSuggestionProvenanceTests: XCTestCase {
    func testHistorySuggestionDecodesProviderProfileSessionProvenance() throws {
        let data = Data(#"""
        {
          "text":"Add provider-neutral history tests",
          "source":"history",
          "reason":"recent · codex@work",
          "provider":"codex",
          "profile":"work",
          "session_id":"session-123"
        }
        """#.utf8)
        let suggestion = try JSONDecoder().decode(ChatSuggestion.self, from: data)
        XCTAssertEqual(suggestion.provider, "codex")
        XCTAssertEqual(suggestion.profile, "work")
        XCTAssertEqual(suggestion.sessionId, "session-123")
    }

    func testGeneratedSuggestionRemainsBackwardCompatibleWithoutProvenance() throws {
        let data = Data(#"{"text":"Run the tests","source":"generated"}"#.utf8)
        let suggestion = try JSONDecoder().decode(ChatSuggestion.self, from: data)
        XCTAssertNil(suggestion.provider)
        XCTAssertNil(suggestion.profile)
        XCTAssertNil(suggestion.sessionId)
    }

    func testIdenticalDisplayTextGetsDistinctContentFreeMetricIdentity() throws {
        let data = Data(#"{"text":"Run the tests","source":"history"}"#.utf8)
        let first = try JSONDecoder().decode(ChatSuggestion.self, from: data)
        let second = try JSONDecoder().decode(ChatSuggestion.self, from: data)
        XCTAssertNotEqual(first.metricID, second.metricID)
        XCTAssertFalse(first.metricID.contains(first.text))
    }
}
