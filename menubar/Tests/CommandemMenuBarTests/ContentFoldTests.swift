import XCTest
@testable import CommandemMenuBar

// Row folding decides the per-row LAYOUT budget, which is the actual hang
// budget: SwiftUI cannot virtualize within a single view, so one unfolded row
// can wedge main regardless of how well the list around it is bounded.
//
// The character threshold alone missed the case that froze the app: a
// visualization (markdown table / ASCII chart / long code block) can be well
// under 6000 chars while laying out hundreds of rows. Captured 2026-08-07:
// 5.6s wedge inside LazyStack.measureEstimates with no render storm.
final class ContentFoldTests: XCTestCase {

    // The regression: many short lines, few characters. Must fold.
    func testManyShortLinesFoldEvenWhenSmall() {
        let table = Array(repeating: "| a | b |", count: 400).joined(separator: "\n")
        XCTAssertLessThan(table.count, ChatMessageRow.contentFoldThreshold,
                          "fixture must be UNDER the char threshold to prove the point")
        XCTAssertTrue(ChatMessageRow.shouldFold(table),
                      "a 400-line table must fold on line count")
    }

    func testLongSingleLineStillFoldsOnCharacters() {
        let blob = String(repeating: "x", count: ChatMessageRow.contentFoldThreshold + 1)
        XCTAssertTrue(ChatMessageRow.shouldFold(blob))
    }

    // Ordinary messages must NOT fold -- over-folding hides content the user
    // wants and would be its own bug.
    func testNormalMessagesDoNotFold() {
        XCTAssertFalse(ChatMessageRow.shouldFold("a short reply"))
        XCTAssertFalse(ChatMessageRow.shouldFold(""))
        let modest = Array(repeating: "a line of prose", count: 20).joined(separator: "\n")
        XCTAssertFalse(ChatMessageRow.shouldFold(modest))
    }

    // The preview must actually be smaller, cut on a line boundary, and never
    // exceed either budget -- a "fold" that returns the whole string fixes
    // nothing.
    func testPreviewIsBoundedByBothLimits() {
        let table = Array(repeating: "| a | b |", count: 400).joined(separator: "\n")
        let preview = ChatMessageRow.foldedPreview(table)
        XCTAssertLessThan(preview.count, table.count, "preview did not shrink the content")
        let lines = preview.filter { $0 == "\n" }.count
        XCTAssertLessThanOrEqual(lines, ChatMessageRow.contentFoldLines + 1,
                                 "preview still lays out too many lines")

        let blob = String(repeating: "x", count: 20_000)
        XCTAssertLessThanOrEqual(ChatMessageRow.foldedPreview(blob).count,
                                 ChatMessageRow.contentFoldThreshold)
    }

    // An unfolded string round-trips untouched.
    func testShortContentIsReturnedVerbatim() {
        let s = "line one\nline two"
        XCTAssertEqual(ChatMessageRow.foldedPreview(s), s)
    }
    // Field wedge 25: layout COST (bytes + 40/line, the transcript budget's
    // own currency) is the third fold axis. The exact field row -- 5,640
    // chars, 35 lines, cost 7050 -- evaded both older axes while pricing a
    // width pass at 32ms unfolded vs 4ms folded (the reproducer's numbers).
    func testWrapHeavyRowFoldsOnCost() {
        let monster = MonsterRowFixture.text
        XCTAssertLessThan(monster.count, ChatMessageRow.contentFoldThreshold,
                          "the field row is UNDER the char threshold -- that is the point")
        XCTAssertLessThan(monster.filter { $0 == "\n" }.count,
                          ChatMessageRow.contentFoldLines,
                          "and under the line threshold")
        XCTAssertGreaterThan(ChatMessageRow.rowFoldCost(monster),
                             ChatMessageRow.contentFoldThreshold)
        XCTAssertTrue(ChatMessageRow.shouldFold(monster),
                      "the cost axis must catch what chars and newlines both missed")
        let preview = ChatMessageRow.foldedPreview(monster)
        XCTAssertLessThan(preview.count, monster.count / 2 + 400,
                          "the cost preview cuts near half the threshold, not a token trim")
        XCTAssertLessThanOrEqual(ChatMessageRow.rowFoldCost(preview),
                                 ChatMessageRow.contentFoldThreshold,
                                 "the preview itself must fit the budget")
    }

    // The cost axis must not over-fold ordinary conversation.
    func testCostAxisLeavesOrdinaryMessagesAlone() {
        let prose = Array(repeating: "a normal sentence of chat prose, maybe eighty characters long in all.",
                          count: 30).joined(separator: "\n")
        XCTAssertFalse(ChatMessageRow.shouldFold(prose),
                       "30 short paragraphs stay unfolded (cost ~3.3k)")
    }

}
