import XCTest
@testable import CommandemMenuBar

// Labeled corpus for the auto-continue tail classifier (scored-evals
// doctrine: heuristics ship with labeled cases, not vibes). Each case is a
// realistic agent-reply TAIL -> the continuation kind it must produce.
final class ContinuationPromptTests: XCTestCase {

    private let corpus: [(tail: String, want: ContinuationPrompt.Kind)] = [
        // --- failures ---
        ("I ran the suite and 3 tests fail in the policy package.", .fixFailure),
        ("The build fails with a missing symbol in ChatPrefs.", .fixFailure),
        ("swift build reports the target does not compile yet.", .fixFailure),
        ("Applied the patch but the check is still failing.", .fixFailure),
        // failure words in RESOLVED form must NOT classify as failure
        ("The earlier build failure is fixed and everything now passes.", .verifyDone),
        ("I fixed the failing test; all green. That completes the migration.", .verifyDone),
        // --- completion claims ---
        ("All done -- the feature is shipped and the docs are updated.", .verifyDone),
        ("The task is complete. Nothing pending on my side.", .verifyDone),
        ("That completes phase 2; every suite is green.", .verifyDone),
        // --- plans / next steps ---
        ("Here is my plan:\n1. extract the model\n2. wire the verb\n3. add tests", .nextStep),
        ("Remaining: the settings pane and the snapshot case.", .nextStep),
        ("I'll land the parser first, then I'll wire the enforcement.", .nextStep),
        ("TODO: hook the gate, update docs.", .nextStep),
        // --- generic ---
        ("Looked at the file and refactored the helper for clarity.", .general),
        ("Interesting -- the trace shows the cache warming earlier than expected.", .general),
        ("", .general),
    ]

    func testCorpus() {
        var wrong: [String] = []
        for (tail, want) in corpus {
            let got = ContinuationPrompt.classify(tail: tail)
            if got != want {
                wrong.append("\"\(tail.prefix(50))…\" -> \(got) (want \(want))")
            }
        }
        XCTAssertTrue(wrong.isEmpty, "misclassified:\n" + wrong.joined(separator: "\n"))
    }

    func testComposeCarriesGoalAndClause() {
        let (kind, text) = ContinuationPrompt.compose(
            goal: "make the auto prompts smarter",
            lastAssistant: "Here is my plan:\n1. classifier\n2. tests")
        XCTAssertEqual(kind, .nextStep)
        XCTAssertTrue(text.contains("make the auto prompts smarter"), "must carry the standing goal")
        XCTAssertTrue(text.contains("blocked on a decision"), "must keep the never-fabricate clause")
    }

    func testGoalSkipsAutoMarkers() {
        let msgs = [
            CommandemChat.ChatMessage(role: "user", text: "build the widget"),
            CommandemChat.ChatMessage(role: "assistant", text: "on it"),
            CommandemChat.ChatMessage(role: "user", text: "⟳ auto-continue: continue (3 left)"),
        ]
        XCTAssertEqual(ContinuationPrompt.goalFrom(msgs), "build the widget",
                       "auto-continue markers must not become the goal")
    }
}
