import AppKit
import XCTest
@testable import CommandemMenuBar

/// A small LABELLED corpus for the Vivid detectors (status words, figures,
/// the trailing-question callout). Each line states what the detector SHOULD
/// colour; look-alikes that must stay ink are included. The precision is
/// REPORTED (printed), not gated: the detectors are unscored heuristics that
/// are on at the default Vivid level by owner decision (2026-11-12).
@MainActor
final class ChatColourCorpusTests: XCTestCase {

    private struct Line { let text: String; let ctx: StatusWords.Context; let want: [String] }

    private let status: [Line] = [
        // true hits
        .init(text: "Build PASSED in CI", ctx: .prose, want: ["PASSED"]),
        .init(text: "Lint FAILED on two files", ctx: .prose, want: ["FAILED"]),
        .init(text: "TODO write the migration", ctx: .prose, want: ["TODO"]),
        .init(text: "Status: passed", ctx: .prose, want: ["passed"]),
        .init(text: "Result: failed", ctx: .prose, want: ["failed"]),
        .init(text: "Tests: skipped", ctx: .prose, want: ["skipped"]),
        .init(text: "\u{2713} unit tests", ctx: .prose, want: ["\u{2713}"]),
        .init(text: "\u{2715} integration tests", ctx: .prose, want: ["\u{2715}"]),
        .init(text: "\u{26A0} deprecated flag", ctx: .prose, want: ["\u{26A0}"]),
        .init(text: "passed", ctx: .tableCell, want: ["passed"]),
        .init(text: "failed", ctx: .tableCell, want: ["failed"]),
        .init(text: "blocked", ctx: .tableCell, want: ["blocked"]),
        .init(text: "done with the release notes", ctx: .listItem, want: ["done"]),
        .init(text: "ERROR: disk full", ctx: .prose, want: ["ERROR"]),
        .init(text: "WARNING the cache is stale", ctx: .prose, want: ["WARNING"]),
        // look-alikes that must NOT tint
        .init(text: "He passed the ball to Sam", ctx: .prose, want: []),
        .init(text: "The error handler returns early", ctx: .prose, want: []),
        .init(text: "We failed to notice the typo", ctx: .prose, want: []),
        .init(text: "Todo lists are optional", ctx: .prose, want: []),
        .init(text: "It is done by hand", ctx: .prose, want: []),
        .init(text: "passed twice in a row", ctx: .tableCell, want: []),
        .init(text: "Retry blocked requests later", ctx: .prose, want: []),
        .init(text: "an ok result overall", ctx: .prose, want: []),
        .init(text: "The warning label peels", ctx: .prose, want: []),
        .init(text: "skipped lines are ignored by the parser", ctx: .prose, want: []),
        // known weak spot, labelled honestly: a list item starting with the word
        .init(text: "Passed the review quickly", ctx: .listItem, want: []),
        .init(text: "Failed attempts are logged", ctx: .listItem, want: []),
    ]

    private let figures: [(String, [String])] = [
        ("Took 12ms to render", ["12ms"]),
        ("Used 3.5GB of memory", ["3.5GB"]),
        ("Cache hit rate is 50%", ["50%"]),
        ("A 10x speed-up", ["10x"]),
        ("Waited 5s for the lock", ["5s"]),
        ("Read /Users/dev/app/main.go first", ["/Users/dev/app/main.go"]),
        ("Open ~/Code/app/README.md", ["~/Code/app/README.md"]),
        // look-alikes
        ("Release v1.2.3 shipped", []),
        ("On 2026-11-12 at 10:30", []),
        ("A 3x3 grid", []),
        ("See https://example.com/a/b/c", []),
        ("The 5 files changed", []),
        ("Chapter 12 starts here", []),
        ("Use src/main.go as the entry", []),
        ("Section 4.2 covers it", []),
        ("The ID is 12ab", []),
    ]

    private let questions: [(String, Bool)] = [
        ("Shall we continue?", true), ("Which one do you prefer?", true), ("Is that right?  ", true),
        ("Done.", false), ("Here is the plan:", false), ("What follows is a list?\n\n- a", false),
        ("Why? Because it is faster.", false), ("See https://x.dev/a?b=1", false),
    ]

    func testStatusWordCorpus() {
        var tp = 0, fp = 0, fn = 0
        for l in status {
            let ns = l.text as NSString
            let got = StatusWords.runs(in: l.text, context: l.ctx).map { ns.substring(with: $0.range) }
            for g in got { if l.want.contains(g) { tp += 1 } else { fp += 1; print("corpus FP status: \(l.text) -> \(g)") } }
            for w in l.want where !got.contains(w) { fn += 1; print("corpus FN status: \(l.text) missed \(w)") }
        }
        let p = tp + fp == 0 ? 1 : Double(tp) / Double(tp + fp)
        print("colour-corpus: status words lines=\(status.count) tp=\(tp) fp=\(fp) fn=\(fn) precision=\(String(format: "%.2f", p))")
        XCTAssertGreaterThanOrEqual(status.count, 20)
    }

    func testFigureAndPathCorpus() {
        let palette = TranscriptPalette(.init(dark: true, accent: TranscriptPalette.defaultAccent(dark: true)))
        var tp = 0, fp = 0, fn = 0
        for (text, want) in figures {
            let a = NSMutableAttributedString(string: text, attributes: [.foregroundColor: NSColor.labelColor])
            TranscriptDoc.tintFigures(a, palette: palette)
            var got: [String] = []
            a.enumerateAttribute(.foregroundColor, in: NSRange(location: 0, length: a.length)) { v, r, _ in
                if (v as? NSColor) != NSColor.labelColor { got.append((text as NSString).substring(with: r)) }
            }
            for g in got { if want.contains(g) { tp += 1 } else { fp += 1; print("corpus FP figure: \(text) -> \(g)") } }
            for w in want where !got.contains(w) { fn += 1; print("corpus FN figure: \(text) missed \(w)") }
        }
        let p = tp + fp == 0 ? 1 : Double(tp) / Double(tp + fp)
        print("colour-corpus: figures+paths lines=\(figures.count) tp=\(tp) fp=\(fp) fn=\(fn) precision=\(String(format: "%.2f", p))")
        XCTAssertGreaterThanOrEqual(figures.count, 15)
    }

    func testQuestionCorpus() {
        var correct = 0
        for (t, want) in questions {
            if Callout.endsWithQuestion(t) == want { correct += 1 } else { print("corpus miss question: \(t)") }
        }
        print("colour-corpus: ends-with-question lines=\(questions.count) correct=\(correct) accuracy=\(String(format: "%.2f", Double(correct) / Double(questions.count)))")
        XCTAssertGreaterThanOrEqual(questions.count, 8)
        XCTAssertGreaterThanOrEqual(status.count + figures.count + questions.count, 40)
    }
}
