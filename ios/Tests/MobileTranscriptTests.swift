import XCTest
@testable import Commandem

final class MobileTranscriptTests: XCTestCase {
    func testParagraphsAndFencedCodeStayInOrder() {
        let blocks = MobileTranscriptParser.blocks("A **bold** answer.\n```swift\nlet x = 1\n```\nDone.")
        XCTAssertEqual(blocks, [
            .init(kind: .paragraph, text: "A **bold** answer."),
            .init(kind: .code(language: "swift"), text: "let x = 1"),
            .init(kind: .paragraph, text: "Done."),
        ])
    }

    func testInterruptedFencePreservesPartialCode() {
        XCTAssertEqual(MobileTranscriptParser.blocks("before\n```go\nfmt.Println(1)"), [
            .init(kind: .paragraph, text: "before"),
            .init(kind: .code(language: "go"), text: "fmt.Println(1)"),
        ])
    }

    // TestFlight report: "Can we break up the giant blocks of text." -- a
    // real example from the report's screenshot: two paragraphs separated
    // by a blank line, then a bold-labeled paragraph, ran together into one
    // unbroken block with the separator swallowed entirely (no space, no
    // break -- "...validation samples.Agent 2: experiment 3..."). Blank-line
    // separated paragraphs must come back as DISTINCT blocks.
    func testBlankLineSeparatesParagraphs() {
        let blocks = MobileTranscriptParser.blocks(
            "First paragraph here.\n\nSecond paragraph, which is different.\n\n**Agent 2:** a third one.")
        XCTAssertEqual(blocks, [
            .init(kind: .paragraph, text: "First paragraph here."),
            .init(kind: .paragraph, text: "Second paragraph, which is different."),
            .init(kind: .paragraph, text: "**Agent 2:** a third one."),
        ])
    }

    // A single newline within one paragraph (a hard-wrapped source line) is
    // a CommonMark soft break -- it reads as a continuation of the same
    // paragraph, not a new one and not run-together with no space either.
    func testSingleNewlineWithinAParagraphJoinsWithASpace() {
        XCTAssertEqual(MobileTranscriptParser.blocks("line one\nline two"), [
            .init(kind: .paragraph, text: "line one line two"),
        ])
    }

    func testHeadingLevelsParseAndStripTheMarker() {
        let blocks = MobileTranscriptParser.blocks("# Title\n## Subtitle\n###### Tiny\nBody text")
        XCTAssertEqual(blocks, [
            .init(kind: .heading(level: 1), text: "Title"),
            .init(kind: .heading(level: 2), text: "Subtitle"),
            .init(kind: .heading(level: 6), text: "Tiny"),
            .init(kind: .paragraph, text: "Body text"),
        ])
    }

    func testHashtagLikeWordIsNotMistakenForAHeading() {
        XCTAssertEqual(MobileTranscriptParser.blocks("#design is not a heading"), [
            .init(kind: .paragraph, text: "#design is not a heading"),
        ])
    }

    func testBulletListGroupsConsecutiveItemsAcrossMarkerStyles() {
        let blocks = MobileTranscriptParser.blocks("- first\n* second\n+ third\nafter")
        XCTAssertEqual(blocks, [
            .init(kind: .bulletList(["first", "second", "third"]), text: ""),
            .init(kind: .paragraph, text: "after"),
        ])
    }

    func testNumberedListPreservesItsStartingNumber() {
        let blocks = MobileTranscriptParser.blocks("3. third\n4. fourth\n5. fifth")
        XCTAssertEqual(blocks, [
            .init(kind: .numberedList(start: 3, items: ["third", "fourth", "fifth"]), text: ""),
        ])
    }

    func testSimpleTableParsesHeaderAndRows() {
        let blocks = MobileTranscriptParser.blocks(
            "| Name | Status |\n| --- | --- |\n| Agent 1 | red |\n| Agent 2 | green |")
        XCTAssertEqual(blocks, [
            .init(kind: .table(header: ["Name", "Status"],
                               rows: [["Agent 1", "red"], ["Agent 2", "green"]]), text: ""),
        ])
    }

    func testMixedDocumentPreservesBlockOrder() {
        let source = """
        # Summary

        Agent 1 ran the experiment.

        - checked the control
        - checked the treatment

        1. write pre-registration
        2. run the gate

        ```bash
        echo hi
        ```

        Done.
        """
        let blocks = MobileTranscriptParser.blocks(source)
        XCTAssertEqual(blocks.map(\.kind), [
            .heading(level: 1),
            .paragraph,
            .bulletList(["checked the control", "checked the treatment"]),
            .numberedList(start: 1, items: ["write pre-registration", "run the gate"]),
            .code(language: "bash"),
            .paragraph,
        ])
    }

    // TestFlight report follow-up: "Keep it bounded for very long messages
    // (fold beyond a size threshold ... a read cap is not a render cap)."
    // The 2nd block crosses the remaining budget and is a paragraph, so it
    // is now TRUNCATED (not dropped) -- still exactly 2 blocks shown, the
    // 3rd never appears.
    func testFoldStopsAtTheFirstBlockThatCrossesBudget() {
        let blocks = [
            MobileTranscriptBlock(kind: .paragraph, text: String(repeating: "a", count: 40)),
            MobileTranscriptBlock(kind: .paragraph, text: String(repeating: "b", count: 40)),
            MobileTranscriptBlock(kind: .paragraph, text: String(repeating: "c", count: 40)),
        ]
        let folded = MobileTranscriptParser.fold(blocks, budget: 50)
        XCTAssertEqual(folded.count, 2, "stops as soon as the budget is crossed")
        XCTAssertEqual(folded[0], blocks[0], "a block fully within budget is kept whole")
        XCTAssertNotEqual(folded[1], blocks[1], "the block that crosses budget is truncated, not dropped or kept whole")
        XCTAssertTrue(folded[1].text.count < blocks[1].text.count)
    }

    func testFoldNeverSplitsAListOrTableAcrossTheBudgetBoundary() {
        let blocks = [
            MobileTranscriptBlock(kind: .paragraph, text: String(repeating: "a", count: 10)),
            MobileTranscriptBlock(kind: .bulletList(["one", "two", "three"]), text: ""),
        ]
        let folded = MobileTranscriptParser.fold(blocks, budget: 12)
        // The paragraph alone is under budget; the list block is included or
        // excluded WHOLE, never partially (lists/tables/code are exempt from
        // MobileTranscriptBlock.truncated(to:) -- see its doc comment).
        XCTAssertTrue(folded == blocks || folded == Array(blocks.prefix(1)))
        if folded.count == 2 {
            guard case .bulletList(let items) = folded[1].kind else { return XCTFail("expected the whole list") }
            XCTAssertEqual(items, ["one", "two", "three"])
        }
    }

    // A single block (e.g. one giant markdown paragraph with no internal
    // blank line) that alone exceeds the budget is now CUT WITHIN ITSELF
    // rather than passed through whole -- block-boundary folding has no
    // boundary to cut at when there is only one block, which is exactly
    // the "giant block of text" TestFlight report (see
    // testASingleGiantParagraphMessageFoldsAndStaysDistinctFromItsSource
    // below for the full message-level scenario).
    func testFoldTruncatesASingleOverBudgetBlockInsteadOfPassingItThroughWhole() {
        let huge = MobileTranscriptBlock(kind: .paragraph, text: String(repeating: "x", count: 10_000))
        let folded = MobileTranscriptParser.fold([huge], budget: 100)
        XCTAssertEqual(folded.count, 1)
        XCTAssertNotEqual(folded, [huge])
        XCTAssertLessThanOrEqual(folded[0].text.count, 101, "truncated to budget plus the ellipsis marker")
    }

    // The mission-813 acceptance scenario: a single markdown paragraph (no
    // blank lines, so MobileTranscriptParser.blocks parses it as exactly
    // ONE block -- the literal "giant block of text" shape) at phone scale
    // (20k chars, far above MobileTranscriptParser.defaultFoldBudget).
    // Before this fix, fold() only dropped/kept whole BLOCKS, so a
    // single-block message always passed through unbounded regardless of
    // length -- this is what RichText's `folded` flag (visibleBlocks !=
    // blocks) is built on, so a `!=` result here is what drives the
    // "Show full message" expand control in the view.
    func testASingleGiantParagraphMessageFoldsAndStaysDistinctFromItsSource() {
        let text = String(repeating: "word ", count: 4_000) // 20,000 chars, one paragraph
        XCTAssertEqual(text.count, 20_000)
        let blocks = MobileTranscriptParser.blocks(text)
        XCTAssertEqual(blocks.count, 1, "no blank line anywhere -- this must parse as a single block")
        let folded = MobileTranscriptParser.fold(blocks, budget: MobileTranscriptParser.defaultFoldBudget)
        XCTAssertNotEqual(folded, blocks, "a folded single-block message must differ from the full source")
        XCTAssertEqual(folded.count, 1)
        XCTAssertLessThan(folded[0].text.count, blocks[0].text.count)
        XCTAssertLessThanOrEqual(folded[0].text.count, MobileTranscriptParser.defaultFoldBudget + 1)
    }

    func testReducerBuildsThinkingToolAndUsageTurn() throws {
        var turn = MobileTurnAccumulator(provider: "claude")
        for line in [
            #"{"event":"thinking","provider":"codex","text":"Checking context."}"#,
            #"{"event":"tool","provider":"codex","tool":"Read","tool_id":"t1","tool_input":"README.md","file_path":"/repo/README.md"}"#,
            #"{"event":"tool_result","provider":"codex","tool_id":"t1","text":"contents"}"#,
            #"{"event":"delta","provider":"codex","text":"Done "}"#,
            #"{"event":"delta","provider":"codex","text":"now."}"#,
            #"{"event":"result","provider":"codex","usage_reported":true,"prompt_tokens":12,"output_tokens":3,"context_window":1000,"cost_usd":0.002}"#,
        ] {
            turn.consume(try decode(line))
        }
        XCTAssertEqual(turn.provider, "codex")
        XCTAssertEqual(turn.text, "Done now.")
        XCTAssertEqual(turn.details.count, 2)
        XCTAssertEqual(turn.details[0].kind, .thinking)
        XCTAssertEqual(turn.details[1].filePath, "/repo/README.md")
        XCTAssertEqual(turn.details[1].output, "contents")
        XCTAssertEqual(turn.usage?.inputTokens, 12)
        XCTAssertEqual(turn.usage?.outputTokens, 3)
    }

    func testGroupingBundlesConsecutiveToolsAndLeavesSingletonsAlone() throws {
        let thinking = MobileChatDetail(kind: .thinking, correlationID: nil, title: "Thinking",
                                         text: "reasoning", output: nil, filePath: nil, failed: false)
        func tool(_ id: String, _ title: String) -> MobileChatDetail {
            .init(kind: .tool, correlationID: id, title: title, text: "", output: nil,
                  filePath: nil, failed: false)
        }

        // A lone tool call stays ungrouped (today's rendering, unchanged).
        let single = MobileDetailGrouping.group([tool("t1", "Bash")])
        XCTAssertEqual(single.count, 1)
        guard case .single = single[0] else { return XCTFail("expected .single") }

        // thinking, then 3 consecutive tools, then one more lone tool after
        // a gap -- the run groups, the thinking and the trailing lone call
        // don't.
        let mixed = MobileDetailGrouping.group([
            thinking, tool("t1", "Edit"), tool("t2", "Bash"), tool("t3", "Edit"),
        ])
        XCTAssertEqual(mixed.count, 2)
        guard case .single(let first) = mixed[0] else { return XCTFail("expected .single thinking") }
        XCTAssertEqual(first.kind, .thinking)
        guard case .toolRun(let run) = mixed[1] else { return XCTFail("expected .toolRun") }
        XCTAssertEqual(run.count, 3)
        XCTAssertEqual(MobileDetailGrouping.summary(for: run), "Ran 3 tools: 2 Edit, 1 Bash")
    }

    func testEveryProviderIdentitySurvivesWireReduction() throws {
        for provider in ["claude", "codex", "antigravity", "gemini", "local"] {
            var turn = MobileTurnAccumulator(provider: "")
            turn.consume(try decode(#"{"event":"message","role":"assistant","provider":"\#(provider)","text":"ok"}"#))
            XCTAssertEqual(turn.provider, provider)
            XCTAssertEqual(turn.text, "ok")
        }
    }

    private func decode(_ line: String) throws -> ChatEvent {
        try JSONDecoder().decode(ChatEvent.self, from: Data(line.utf8))
    }

    // MARK: one-line previews (squadron chat-format fixture, contract/chat-format-fixture.md)

    private static let leakyMarkup = ["**", "`", "```", "| Client |", "|---|", "](", "# "]

    private func assertNoMarkup(_ text: String, file: StaticString = #filePath, line: UInt = #line) {
        for marker in Self.leakyMarkup {
            XCTAssertFalse(text.contains(marker), "markup \(marker) leaked into \(text)", file: file, line: line)
        }
        XCTAssertFalse(text.contains("\n"), "preview must be one line: \(text)", file: file, line: line)
    }

    func testPreviewStripsInlineMarkup() {
        let out = MobilePreviewText.plain(
            "The build is **green**, the test is *quarantined*, rerun `commandem slot run`; see the [testing guide](https://commandem.ai/guide-testing.html).")
        XCTAssertEqual(out, "The build is green, the test is quarantined, rerun commandem slot run; see the testing guide.")
    }

    func testPreviewStripsBlockMarkupToOneLine() {
        let out = MobilePreviewText.plain("""
        # Release check

        1. Run the focused tests.
        - Web renders tables.

        ```bash
        commandem slot run --label check -- go test ./internal/rules
        ```

        | Client | Tables |
        |---|---|
        | Web | yes |
        """)
        assertNoMarkup(out)
        for word in ["Release check", "Run the focused tests.", "Web renders tables.",
                     "commandem slot run --label check", "Client", "Web"] {
            XCTAssertTrue(out.contains(word), "\(word) missing from \(out)")
        }
    }

    func testPreviewKeepsPlainTextAndLiteralAsterisks() {
        XCTAssertEqual(MobilePreviewText.plain("Fix 2 * 3 and a_b_c"), "Fix 2 * 3 and a_b_c")
        XCTAssertEqual(MobilePreviewText.plain(""), "")
    }

    func testSessionListTitleIsPlainText() {
        let s = ChatSession(id: "abcdef123", provider: "claude", title: "**Fix** the `slot run` flake", lastActivity: nil, messages: 3)
        XCTAssertEqual(s.listTitle, "Fix the slot run flake")
        XCTAssertEqual(ChatSession(id: "abcdef123", provider: nil, title: nil, lastActivity: nil, messages: 0).listTitle, "Session abcdef")
    }

    func testNeedsYouWhyIsPlainTextForEverySource() {
        let p = Project(name: "a", workingDir: nil, bucket: "attention", summary: "s", tags: nil,
                        suggest: "**Review** the `diff` in [PR 42](https://x.test/42)", gitBranch: nil, gitDirty: nil, gitAhead: nil, gitBehind: nil)
        XCTAssertEqual(NeedsYouRow(source: .project(p), urgency: 1).why, "Review the diff in PR 42")
        let q = Project(name: "a", workingDir: nil, bucket: "attention", summary: "## Stalled\n- **2** runs", tags: nil,
                        suggest: nil, gitBranch: nil, gitDirty: nil, gitAhead: nil, gitBehind: nil)
        assertNoMarkup(NeedsYouRow(source: .project(q), urgency: 1).why)
        let item = RemoteInboxItem(kind: "plan", urgency: 70, project: "a", title: "Add **export** `receipts`", detail: nil,
                                   ref: "r", action: "x", url: nil, age: nil, created: nil, node: nil, risk: nil, riskWhy: nil)
        XCTAssertEqual(NeedsYouRow(source: .inbox(item), urgency: 70).why, "Add export receipts")
    }

    func testBridgeCardRowTitleAndMetaArePlainText() {
        let card = BridgeCard(project: "a", waiting: 1, running: 0, queued: 0, failed: 0,
                              rows: [BridgeRow(kind: "waiting", itemKind: nil, title: "Run `go test` and **report**",
                                               detail: "see [log](https://x.test/l)", age: "5m", runID: "r1", node: nil)],
                              rowsTotal: 1)
        let row = MobileBridgeScreen.cardView(card).rows[0]
        XCTAssertEqual(row.title, "Run go test and report")
        XCTAssertEqual(row.meta, "see log \u{00B7} 5m")
    }

    func testOptionsFenceIsRecognizedAndSplitIntoOptions() {
        let blocks = MobileTranscriptParser.blocks("```options\nLand the batch now\nRerun the tests first\n```")
        guard case .code(let language) = blocks[0].kind else { return XCTFail("expected a fence block") }
        XCTAssertTrue(MobileTranscriptParser.isOptionsFence(language))
        XCTAssertTrue(MobileTranscriptParser.isOptionsFence("options-multi"))
        XCTAssertFalse(MobileTranscriptParser.isOptionsFence("bash"))
        XCTAssertEqual(MobileTranscriptParser.optionLines(blocks[0].text), ["Land the batch now", "Rerun the tests first"])
    }
}
