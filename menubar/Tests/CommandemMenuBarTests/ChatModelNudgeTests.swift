import XCTest
@testable import CommandemMenuBar

// Tests for ChatModelNudge -- the pure, storm-safe decision seam behind the
// composer's cheaper-model nudge. The debounce/subprocess path needs no test
// (it's plain transport); the POLICY (weights, couldNudge, decide, and the
// "default is never heavier" rule) is what must never drift.
final class ChatModelNudgeTests: XCTestCase {

    // MARK: - weight ordering

    func testModelWeightOrdering() {
        XCTAssertLessThan(ChatModelNudge.modelWeight("haiku"),
                          ChatModelNudge.modelWeight("sonnet"))
        XCTAssertLessThan(ChatModelNudge.modelWeight("sonnet"),
                          ChatModelNudge.modelWeight("opus"))
        XCTAssertLessThan(ChatModelNudge.modelWeight("opus"),
                          ChatModelNudge.modelWeight("claude-fable-5"))
    }

    func testModelWeightDefaultAndUnknownAreZero() {
        // "default" (claude picks) and any unknown value must weigh 0 so they
        // are never treated as heavier than a concrete hint -> no nudge.
        XCTAssertEqual(ChatModelNudge.modelWeight("default"), 0)
        XCTAssertEqual(ChatModelNudge.modelWeight("gpt-99"), 0)
    }

    func testEffortWeightOrdering() {
        let order = ["low", "medium", "high", "xhigh", "max"]
        for i in 1..<order.count {
            XCTAssertLessThan(ChatModelNudge.effortWeight(order[i - 1]),
                              ChatModelNudge.effortWeight(order[i]),
                              "\(order[i - 1]) must weigh less than \(order[i])")
        }
    }

    func testEffortWeightDefaultAndUnknownAreZero() {
        XCTAssertEqual(ChatModelNudge.effortWeight("default"), 0)
        XCTAssertEqual(ChatModelNudge.effortWeight("turbo"), 0)
    }

    // MARK: - couldNudge (the cheap pre-gate)

    func testCouldNudgeTrueWhenModelHasRoom() {
        XCTAssertTrue(ChatModelNudge.couldNudge(currentModel: "opus", currentEffort: "default"))
        XCTAssertTrue(ChatModelNudge.couldNudge(currentModel: "sonnet", currentEffort: "default"))
    }

    func testCouldNudgeTrueWhenEffortHasRoom() {
        XCTAssertTrue(ChatModelNudge.couldNudge(currentModel: "default", currentEffort: "high"))
        XCTAssertTrue(ChatModelNudge.couldNudge(currentModel: "haiku", currentEffort: "medium"))
    }

    func testCouldNudgeFalseWhenAlreadyCheapest() {
        // Nothing cheaper than default/haiku on the model axis AND default/low
        // on the effort axis -> skip the subprocess.
        XCTAssertFalse(ChatModelNudge.couldNudge(currentModel: "default", currentEffort: "default"))
        XCTAssertFalse(ChatModelNudge.couldNudge(currentModel: "haiku", currentEffort: "low"))
        XCTAssertFalse(ChatModelNudge.couldNudge(currentModel: "haiku", currentEffort: "default"))
        XCTAssertFalse(ChatModelNudge.couldNudge(currentModel: "default", currentEffort: "low"))
    }

    // MARK: - decide (the whole policy)

    private func est(_ tier: String, _ model: String, _ effort: String) -> ComplexityEstimate {
        ComplexityEstimate(tier: tier, score: 0, reason: "", modelHint: model, effortHint: effort)
    }

    func testDecideSuggestsBothAxesWhenHeavier() {
        let s = ChatModelNudge.decide(estimate: est("trivial", "haiku", "low"),
                                      currentModel: "opus", currentEffort: "high")
        XCTAssertEqual(s?.model, "haiku")
        XCTAssertEqual(s?.effort, "low")
        XCTAssertEqual(s?.tier, "trivial")
    }

    func testDecideNilWhenAlreadyAtHint() {
        // Current already == the hint on both axes -> nothing strictly cheaper.
        XCTAssertNil(ChatModelNudge.decide(estimate: est("trivial", "haiku", "low"),
                                           currentModel: "haiku", currentEffort: "low"))
    }

    func testDecideModelOnlyWhenEffortNotHeavier() {
        // Effort hint (low) is not cheaper than current low -> only the model
        // axis nudges.
        let s = ChatModelNudge.decide(estimate: est("trivial", "haiku", "low"),
                                      currentModel: "opus", currentEffort: "low")
        XCTAssertEqual(s?.model, "haiku")
        XCTAssertNil(s?.effort)
    }

    func testDecideEffortOnlyWhenModelNotHeavier() {
        // Model hint (haiku) is not cheaper than current haiku -> only effort.
        let s = ChatModelNudge.decide(estimate: est("trivial", "haiku", "low"),
                                      currentModel: "haiku", currentEffort: "high")
        XCTAssertNil(s?.model)
        XCTAssertEqual(s?.effort, "low")
    }

    func testDecideNeverNudgesUp() {
        // A sonnet hint must NOT nudge a haiku user "up" to sonnet.
        XCTAssertNil(ChatModelNudge.decide(estimate: est("moderate", "sonnet", "medium"),
                                           currentModel: "haiku", currentEffort: "low"))
    }

    func testDecideHardTierEmptyHintsNeverNudges() {
        // Hard tasks carry empty hints -> no nudge even from the heaviest setting.
        XCTAssertNil(ChatModelNudge.decide(estimate: est("hard", "", ""),
                                           currentModel: "claude-fable-5", currentEffort: "max"))
    }

    func testDecideDefaultModelIsNeverHeavier() {
        // The load-bearing "default is not heavier" rule: a user on `default`
        // model + `default` effort is never second-guessed, even for a trivial
        // draft.
        XCTAssertNil(ChatModelNudge.decide(estimate: est("trivial", "haiku", "low"),
                                           currentModel: "default", currentEffort: "default"))
    }

    func testDecideDefaultModelButExplicitHeavyEffortNudgesEffortOnly() {
        // default model (not heavier) but an EXPLICIT high effort -> nudge the
        // effort axis alone.
        let s = ChatModelNudge.decide(estimate: est("trivial", "haiku", "low"),
                                      currentModel: "default", currentEffort: "high")
        XCTAssertNil(s?.model)
        XCTAssertEqual(s?.effort, "low")
    }

    func testDecideModerateSonnetHintOnOpus() {
        let s = ChatModelNudge.decide(estimate: est("moderate", "sonnet", "medium"),
                                      currentModel: "opus", currentEffort: "high")
        XCTAssertEqual(s?.model, "sonnet")
        XCTAssertEqual(s?.effort, "medium")
    }

    // MARK: - wordCount fire gate

    func testWordCountBelowMinimum() {
        XCTAssertLessThan(ChatModelNudge.wordCount("rename foo"), ChatModelNudge.minWords)
    }

    func testWordCountAtOrAboveMinimum() {
        XCTAssertGreaterThanOrEqual(ChatModelNudge.wordCount("please rename the foo function"),
                                    ChatModelNudge.minWords)
    }

    func testWordCountHandlesExtraWhitespaceAndNewlines() {
        XCTAssertEqual(ChatModelNudge.wordCount("  add   a\n comment  "), 3)
    }

    // MARK: - JSON decode (the real verb wire shape)

    func testComplexityEstimateDecodesSnakeCaseKeys() throws {
        let json = """
        {"effort_hint":"low","model_hint":"haiku","reason":"trivial",
         "score":-2,"tier":"trivial"}
        """
        let est = try JSONDecoder().decode(ComplexityEstimate.self, from: Data(json.utf8))
        XCTAssertEqual(est.tier, "trivial")
        XCTAssertEqual(est.modelHint, "haiku")
        XCTAssertEqual(est.effortHint, "low")
        XCTAssertEqual(est.score, -2)
    }

    func testComplexityEstimateDecodesHardEmptyHints() throws {
        let json = #"{"effort_hint":"","model_hint":"","reason":"hard","score":9,"tier":"hard"}"#
        let est = try JSONDecoder().decode(ComplexityEstimate.self, from: Data(json.utf8))
        XCTAssertEqual(est.tier, "hard")
        XCTAssertTrue(est.modelHint.isEmpty)
        XCTAssertTrue(est.effortHint.isEmpty)
        // And it produces no nudge from the heaviest setting.
        XCTAssertNil(ChatModelNudge.decide(estimate: est,
                                           currentModel: "opus", currentEffort: "max"))
    }

    // MARK: - Suggestion presentation

    @MainActor func testSuggestionMessageAndButtonForBothAxes() {
        let catalogue = ClaudeModelCatalog.shared, saved = ClaudeModelCatalog.shared.snapshotForTesting()
        catalogue.resetForTesting(directory: nil)
        defer { catalogue.restoreForTesting(saved) }
        let s = ChatModelNudge.Suggestion(model: "haiku", effort: "low", tier: "trivial")
        // With no observed target, the owner-approved alias contract says latest.
        XCTAssertEqual(s.message, "This looks trivial. Haiku (Latest) at low effort would be faster.")
        XCTAssertEqual(s.buttonTitle, "Use Haiku (Latest) · low")
        XCTAssertTrue(catalogue.accept(Data(#"{"alias_targets":{"haiku":{"id":"owned-haiku-current","name":"Owned Haiku"}}}"#.utf8)))
        XCTAssertEqual(s.message, "This looks trivial. Owned Haiku at low effort would be faster.")
        XCTAssertEqual(s.buttonTitle, "Use Owned Haiku · low")
    }

    @MainActor func testSuggestionMessageAndButtonForModelOnly() {
        let catalogue = ClaudeModelCatalog.shared, saved = ClaudeModelCatalog.shared.snapshotForTesting()
        catalogue.resetForTesting(directory: nil)
        defer { catalogue.restoreForTesting(saved) }
        let s = ChatModelNudge.Suggestion(model: "sonnet", effort: nil, tier: "moderate")
        XCTAssertEqual(s.message, "This looks routine. Sonnet (Latest) would be faster.")
        XCTAssertEqual(s.buttonTitle, "Use Sonnet (Latest)")
        XCTAssertTrue(catalogue.accept(Data(#"{"alias_targets":{"sonnet":{"id":"owned-sonnet-current","name":"Owned Sonnet"}}}"#.utf8)))
        XCTAssertEqual(s.message, "This looks routine. Owned Sonnet would be faster.")
        XCTAssertEqual(s.buttonTitle, "Use Owned Sonnet")
    }

    func testSuggestionMessageAndButtonForEffortOnly() {
        let s = ChatModelNudge.Suggestion(model: nil, effort: "low", tier: "simple")
        XCTAssertEqual(s.message, "This looks simple. The low effort setting would be enough.")
        XCTAssertEqual(s.buttonTitle, "Use low effort")
    }
}
