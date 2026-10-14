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
    func testFoldStopsAtTheFirstBlockThatCrossesBudget() {
        let blocks = [
            MobileTranscriptBlock(kind: .paragraph, text: String(repeating: "a", count: 40)),
            MobileTranscriptBlock(kind: .paragraph, text: String(repeating: "b", count: 40)),
            MobileTranscriptBlock(kind: .paragraph, text: String(repeating: "c", count: 40)),
        ]
        let folded = MobileTranscriptParser.fold(blocks, budget: 50)
        XCTAssertEqual(folded.count, 2, "stops as soon as the budget is crossed, never mid-block")
    }

    func testFoldNeverSplitsAListOrTableAcrossTheBudgetBoundary() {
        let blocks = [
            MobileTranscriptBlock(kind: .paragraph, text: String(repeating: "a", count: 10)),
            MobileTranscriptBlock(kind: .bulletList(["one", "two", "three"]), text: ""),
        ]
        let folded = MobileTranscriptParser.fold(blocks, budget: 12)
        // The paragraph alone is under budget; the list block is included or
        // excluded WHOLE, never partially.
        XCTAssertTrue(folded == blocks || folded == Array(blocks.prefix(1)))
        if folded.count == 2 {
            guard case .bulletList(let items) = folded[1].kind else { return XCTFail("expected the whole list") }
            XCTAssertEqual(items, ["one", "two", "three"])
        }
    }

    func testFoldAlwaysReturnsAtLeastOneBlockEvenOverBudget() {
        let huge = MobileTranscriptBlock(kind: .paragraph, text: String(repeating: "x", count: 10_000))
        XCTAssertEqual(MobileTranscriptParser.fold([huge], budget: 100), [huge])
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
}
