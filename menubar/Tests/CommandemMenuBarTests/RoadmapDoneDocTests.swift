import XCTest
@testable import CommandemMenuBar

/// Contracts for the roadmap's settled-vs-live split (phase 146): done
/// phases render as ONE document line each, interactive phases keep rows,
/// and the stored 1-based number survives so CLI addressing still works.
final class RoadmapDoneDocTests: XCTestCase {

    private func phase(_ t: String, _ s: String) -> RoadmapPhase {
        RoadmapPhase(title: t, status: s, note: nil, milestone: nil, tasks: nil)
    }

    func testWorkflowSplitSeparatesDoneFromInteractive() {
        let phases = [phase("a", "done"), phase("b", "now"), phase("c", "later"),
                      phase("d", "done"), phase("e", "next")]
        let split = RoadmapView.workflowSplit(phases)
        XCTAssertEqual(split.done, [0, 3], "done keeps stored order")
        XCTAssertEqual(split.interactive, [1, 4, 2],
                       "interactive sorts now -> next -> later, stored indices preserved")
    }

    func testDoneDocNumbersUseStoredIndices() {
        let phases = [phase("first", "done"), phase("active", "now"), phase("third", "done")]
        let doc = RoadmapView.doneDocText(phases, order: [0, 2])
        let s = String(doc.text.characters)
        XCTAssertTrue(s.contains("#1  first"))
        XCTAssertTrue(s.contains("#3  third"),
                      "the stored number survives (roadmap --set N addressing)")
        XCTAssertFalse(s.contains("active"))
        XCTAssertEqual(s.filter { $0 == "\n" }.count, 1, "one line per done phase")
        XCTAssertEqual(doc.hidden, 0)
    }

    func testDoneDocCapsTitlesAndCount() {
        let fat = String(repeating: "t", count: 3000)
        let phases = (0..<400).map { _ in phase(fat, "done") }
        let doc = RoadmapView.doneDocText(phases, order: Array(phases.indices))
        XCTAssertEqual(doc.hidden, 400 - RoadmapView.doneDocCap)
        let firstLine = String(doc.text.characters).split(separator: "\n")[0]
        XCTAssertLessThan(firstLine.count, 300,
                          "a fat title typesets at most the 280-char slice per line")
        XCTAssertTrue(firstLine.contains("\u{2026}"), "truncation visible, never silent")
    }

    func testDoneDocGlyphCarriesStatusColor() {
        let doc = RoadmapView.doneDocText([phase("x", "done")], order: [0])
        XCTAssertTrue(doc.text.runs.contains { $0.foregroundColor == StatusPalette.good },
                      "the checkmark carries the done color as an attribute run")
    }
}
