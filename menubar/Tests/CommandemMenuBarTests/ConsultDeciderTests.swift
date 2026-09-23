import XCTest
@testable import CommandemMenuBar

// Slice 3's gate. The consult may PICK a continuation; it may never WRITE one
// (LF-2x2: on Sonnet the completion wording flips false claims 14/15 -> 0/15,
// so generated wording on the nudge path is unmeasured risk). These tests pin
// both halves: the strict parse, and the byte equality of what gets sent.
final class ConsultDeciderTests: XCTestCase {

    func testContinueNamesATemplate() {
        XCTAssertEqual(AutoContinueConsult.parse("CONTINUE next_step"),
                       .cont(.nextStep))
        XCTAssertEqual(AutoContinueConsult.parse("CONTINUE fix_failure"),
                       .cont(.fixFailure))
    }

    func testContinueNextStepSendsExactlyTheNextStepTemplate() {
        guard case .cont(let k) = AutoContinueConsult.parse("CONTINUE next_step") else {
            return XCTFail("expected a continue decision")
        }
        let goal = "ship mission 547"
        // Byte equality with the deterministic composer: the consult picked the
        // template, the composer wrote it.
        XCTAssertEqual(AutoContinueConsult.composeFor(kind: k, goal: goal),
                       ContinuationPrompt.compose(
                        goal: goal,
                        lastAssistant: "Next step: wire the log.").text)
    }

    func testHaltVerbs() {
        XCTAssertEqual(AutoContinueConsult.parse("HALT done"), .haltDone)
        XCTAssertEqual(AutoContinueConsult.parse("HALT waiting"), .haltWaiting)
        XCTAssertEqual(AutoContinueConsult.parse("HALT sideways").logName, "fallback")
    }

    func testEscalateYieldsTappableOptions() {
        guard case .escalate(let opts) =
                AutoContinueConsult.parse("ESCALATE rerun the suite | ask the owner") else {
            return XCTFail("expected an escalation")
        }
        XCTAssertEqual(opts, ["rerun the suite", "ask the owner"])
        let block = AutoContinueConsult.escalateBlock(opts)
        XCTAssertTrue(block.hasPrefix("```options\n"))
        XCTAssertTrue(block.contains("rerun the suite\nask the owner"))
    }

    func testEscalateNeedsAtLeastTwoOptions() {
        XCTAssertEqual(AutoContinueConsult.parse("ESCALATE just one").logName, "fallback")
    }

    func testProseFallsBackAndRecordsLengthOnly() {
        let reply = "I think you should probably continue with the next step here."
        let d = AutoContinueConsult.parse(reply)
        XCTAssertEqual(d, .fallback(replyLength: reply.count))
        XCTAssertEqual(d.logName, "fallback")
    }

    func testAnExplainedAnswerIsNotParsed() {
        // Strict by design: a permissive parser lets generated wording leak
        // into the decision surface, and the fallback costs one compose.
        XCTAssertEqual(AutoContinueConsult.parse("CONTINUE next_step\nBecause the plan says so.").logName,
                       "fallback")
    }

    func testDryTwiceHaltsAfterTwoZeroToolTurns() {
        XCTAssertFalse(AutoContinueConsult.dryTwice(recentNextTurnToolUses: [0]))
        XCTAssertFalse(AutoContinueConsult.dryTwice(recentNextTurnToolUses: [0, 2]))
        XCTAssertTrue(AutoContinueConsult.dryTwice(recentNextTurnToolUses: [2, 0, 0]))
    }

    func testThePromptCarriesTheClosedVocabularyAndBoundsTheTail() {
        let p = AutoContinueConsult.prompt(goal: "g", tail: String(repeating: "x", count: 2000),
                                           turnDidWorkBefore: false, lastOutcome: nil)
        XCTAssertTrue(p.contains("CONTINUE fix_failure|next_step|verify_done|general"))
        XCTAssertTrue(p.contains("ESCALATE"))
        XCTAssertLessThan(p.count, 1600, "the tail is clipped to the classifier window")
    }
}
