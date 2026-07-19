import XCTest
@testable import CommandemMenuBar

// Labeled corpus for the auto-continue tail classifier (scored-evals
// doctrine: heuristics ship with labeled cases, not vibes). Each case is a
// realistic agent-reply TAIL -> the continuation kind it must produce.
final class ContinuationPromptTests: XCTestCase {

    // THE SHARED CONTRACT: contract/continuation_corpus.json is asserted by
    // this test AND the Go twin (internal/continuation) -- the two classifier
    // implementations cannot drift apart (the vocab.json lockstep pattern).
    private struct CorpusCase: Decodable { let tail: String; let kind: String }
    private func loadCorpus() throws -> [CorpusCase] {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()  // CommandemMenuBarTests
            .deletingLastPathComponent()  // Tests
            .deletingLastPathComponent()  // menubar
            .deletingLastPathComponent()  // repo root
            .appendingPathComponent("contract/continuation_corpus.json")
        struct Envelope: Decodable { let cases: [CorpusCase] }
        return try JSONDecoder().decode(Envelope.self, from: Data(contentsOf: url)).cases
    }
    private func kind(fromContract s: String) -> ContinuationPrompt.Kind? {
        switch s {
        case "fix_failure": return .fixFailure
        case "next_step": return .nextStep
        case "verify_done": return .verifyDone
        case "general": return .general
        default: return nil
        }
    }

    func testSharedCorpus() throws {
        let cases = try loadCorpus()
        XCTAssertGreaterThan(cases.count, 9, "corpus suspiciously small")
        var wrong: [String] = []
        for c in cases {
            guard let want = kind(fromContract: c.kind) else {
                wrong.append("unknown corpus kind \(c.kind)"); continue
            }
            let got = ContinuationPrompt.classify(tail: c.tail)
            if got != want {
                wrong.append("\"\(c.tail.prefix(50))…\" -> \(got) (want \(want))")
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
