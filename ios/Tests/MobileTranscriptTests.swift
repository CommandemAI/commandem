import XCTest
@testable import Commandem

final class MobileTranscriptTests: XCTestCase {
    func testMarkdownAndFencedCodeStayInOrder() {
        let blocks = MobileTranscriptParser.blocks("A **bold** answer.\n```swift\nlet x = 1\n```\nDone.")
        XCTAssertEqual(blocks, [
            .init(kind: .markdown, text: "A **bold** answer."),
            .init(kind: .code(language: "swift"), text: "let x = 1"),
            .init(kind: .markdown, text: "Done."),
        ])
    }

    func testInterruptedFencePreservesPartialCode() {
        XCTAssertEqual(MobileTranscriptParser.blocks("before\n```go\nfmt.Println(1)"), [
            .init(kind: .markdown, text: "before"),
            .init(kind: .code(language: "go"), text: "fmt.Println(1)"),
        ])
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
