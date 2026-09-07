import XCTest
@testable import CommandemMenuBar

/// Auto-continue kept nudging a FINISHED task, and each nudge spent real quota
/// to be told the same thing -- the agent eventually wrote "If this prompt is
/// firing automatically, it will keep getting this answer" (owner transcript,
/// 2026-09-07). These pin both directions: it must halt when there is nothing
/// to continue, and it must NOT halt mid-work, because a loop that stops early
/// is its own failure.
final class AutoContinueHaltTests: XCTestCase {

    private func halt(_ s: String?) -> CommandemChat.AutoHalt? {
        CommandemChat.autoContinueHaltReason(lastAssistant: s)
    }

    // MARK: must HALT

    /// The verbatim replies from the reported transcript.
    func testHaltsOnTheRealReportedReplies() {
        XCTAssertEqual(halt("Complete. No next action.\n\nVerified last turn with a fresh live run."),
                       .declaredComplete)
        XCTAssertEqual(halt("Complete — no action to take.\n\nVerified fresh two turns ago."),
                       .declaredComplete)
        XCTAssertEqual(halt("Nothing is blocked; nothing is outstanding on this request. Further action would be padding."),
                       .declaredComplete)
        XCTAssertEqual(halt("If this prompt is firing automatically, it will keep getting this answer."),
                       .declaredComplete)
    }

    /// The STRUCTURAL signal: an options fence means the agent asked the user
    /// to choose, per the standing directive. Strongest and least guessy.
    func testHaltsWhenTheAgentAsksForADecision() {
        let msg = """
        I need a decision before continuing.

        ```options
        Balls: static icons + subtle float
        Delete the 2 orphaned vector stores
        Nothing further for now
        ```
        """
        XCTAssertEqual(halt(msg), .awaitingDecision)
    }

    /// awaitingDecision outranks the lexical check when both are present --
    /// the transcript's message had an options block AND completion wording.
    func testDecisionOutranksCompletionWhenBothPresent() {
        let msg = "Complete. No next action.\n\n```options\nDo X\nDo Y\n```"
        XCTAssertEqual(halt(msg), .awaitingDecision)
    }

    // MARK: must NOT halt (the expensive-to-get-wrong direction)

    /// "complete" appears constantly in ordinary progress reports. Halting on
    /// the bare word would stop live work.
    func testDoesNotHaltOnMidWorkProgress() {
        for s in [
            "Completed step 1 of 4. Now running the tests.",
            "The refactor is complete; next I'll wire the new verb into cobra.",
            "Task complete for the parser. Moving on to the writer.",
            "I finished the build and am continuing with the install.",
        ] {
            XCTAssertNil(halt(s), "halted mid-work on: \(s)")
        }
    }

    /// An agent describing a blocker is still working -- it should be nudged,
    /// which is the whole point of auto-continue.
    func testDoesNotHaltOnAnOrdinaryStatusOrError() {
        XCTAssertNil(halt("The test failed with a nil deref; investigating now."))
        XCTAssertNil(halt("Still building."))
        XCTAssertNil(halt(""))
        XCTAssertNil(halt(nil))
        XCTAssertNil(halt("   \n  "))
    }

    /// Inline the word "options" (not a fence) must not trip the structural rule.
    func testProseMentioningOptionsDoesNotHalt() {
        XCTAssertNil(halt("I considered several options and picked the second one; continuing."))
    }
}
