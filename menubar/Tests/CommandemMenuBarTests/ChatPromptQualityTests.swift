import XCTest
@testable import CommandemMenuBar

final class ChatPromptQualityTests: XCTestCase {
    private func defaults() -> UserDefaults {
        let suite = "ChatPromptQualityTests.\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suite)!
        defaults.removePersistentDomain(forName: suite)
        return defaults
    }

    func testVagueEstimateBecomesAReasonedWarning() throws {
        let data = #"{"vague":true,"specificity_score":2,"specificity_reason":"coding ask with no file path"}"#.data(using: .utf8)!
        let estimate = try JSONDecoder().decode(SpecificityEstimate.self, from: data)
        let warning = try XCTUnwrap(ChatPromptQuality.warning(for: estimate))
        XCTAssertEqual(warning.score, 2)
        XCTAssertEqual(warning.message,
                       "Add a little more detail — coding ask with no file path")
        XCTAssertEqual(warning.accessibilityLabel,
                       "Review before sending: coding ask with no file path. Add details or dismiss this suggestion.")
    }

    func testSpecificEstimateDoesNotWarn() {
        XCTAssertNil(ChatPromptQuality.warning(for: .init(vague: false, score: 0, reason: "")))
    }

    func testAnalysisWaitsForTwoWords() {
        XCTAssertLessThan(ChatPromptQuality.wordCount("fix"), ChatPromptQuality.minimumWords)
        XCTAssertGreaterThanOrEqual(ChatPromptQuality.wordCount("fix it"),
                                    ChatPromptQuality.minimumWords)
    }

    func testCodingImprovementKeepsDraftAndAddsEditableContextFields() {
        let warning = ChatPromptQuality.Warning(
            score: 1, reason: "coding ask with no file path, code block, or quoted error text")
        let improved = ChatPromptQuality.improvedDraft("please fix the bug", warning: warning)
        XCTAssertTrue(improved.hasPrefix("please fix the bug\n\n"))
        XCTAssertTrue(improved.contains("File or component:"))
        XCTAssertTrue(improved.contains("Exact error or observed behavior:"))
        XCTAssertTrue(improved.contains("Expected behavior:"))
    }

    func testResearchAndAntecedentWarningsGetDifferentScaffolds() {
        let research = ChatPromptQuality.improvedDraft(
            "research this",
            warning: .init(score: 1, reason: "research ask with no defined question or scoped topic"))
        XCTAssertTrue(research.contains("Research question:"))
        XCTAssertTrue(research.contains("Decision this should support:"))

        let antecedent = ChatPromptQuality.improvedDraft(
            "fix this",
            warning: .init(score: 1, reason: "refers to this with no antecedent"))
        XCTAssertTrue(antecedent.contains("What “this” refers to:"))
        XCTAssertFalse(antecedent.contains("Research question:"))
    }

    func testPromptReviewDefaultsOnAndInheritsAppSetting() {
        let defaults = defaults()
        XCTAssertTrue(ChatPromptQualityPrefs.effective(
            agent: "codex", account: "work", project: "Commandem", defaults: defaults))

        defaults.set(false, forKey: ChatPromptQualityPrefs.globalKey)
        XCTAssertFalse(ChatPromptQualityPrefs.effective(
            agent: "codex", account: "work", project: "Commandem", defaults: defaults))
    }

    func testProjectOverrideBeatsProfileOverride() {
        let defaults = defaults()
        ChatPromptQualityPrefs.setProfile(
            false, agent: "codex", account: "work", defaults: defaults)
        XCTAssertFalse(ChatPromptQualityPrefs.effective(
            agent: "codex", account: "work", project: "Commandem", defaults: defaults))

        ChatPromptQualityPrefs.setProject(true, project: "Commandem", defaults: defaults)
        XCTAssertTrue(ChatPromptQualityPrefs.effective(
            agent: "codex", account: "work", project: "Commandem", defaults: defaults))
    }

    func testClearingProjectAndProfileOverridesRestoresInheritance() {
        let defaults = defaults()
        defaults.set(false, forKey: ChatPromptQualityPrefs.globalKey)
        ChatPromptQualityPrefs.setProfile(
            true, agent: "claude", account: "max", defaults: defaults)
        ChatPromptQualityPrefs.setProject(true, project: "Commandem", defaults: defaults)

        ChatPromptQualityPrefs.setProject(nil, project: "Commandem", defaults: defaults)
        XCTAssertTrue(ChatPromptQualityPrefs.effective(
            agent: "claude", account: "max", project: "Commandem", defaults: defaults))
        ChatPromptQualityPrefs.setProfile(
            nil, agent: "claude", account: "max", defaults: defaults)
        XCTAssertFalse(ChatPromptQualityPrefs.effective(
            agent: "claude", account: "max", project: "Commandem", defaults: defaults))
    }

    func testProfileKeyDoesNotAliasPunctuatedNames() {
        let defaults = defaults()
        ChatPromptQualityPrefs.setProfile(
            false, agent: "a.b", account: "c", defaults: defaults)
        XCTAssertFalse(ChatPromptQualityPrefs.effective(
            agent: "a.b", account: "c", project: "One", defaults: defaults))
        XCTAssertTrue(ChatPromptQualityPrefs.effective(
            agent: "a", account: "b.c", project: "Two", defaults: defaults))
    }
}
