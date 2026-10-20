import XCTest
@testable import CommandemMenuBar

final class LocalModelTryGradeTests: XCTestCase {
    // Mirrors internal/llm.TryResult's real JSON shape (cmd/commandem/model.go
    // --try): the decoder must read the Go field names, strip nothing, and
    // compute a tokens/sec caption only when throughput was actually reported.
    func testTryResultDecodesTheGoWireShapeAndCaption() throws {
        let data = Data(#"{"server":"http://localhost:11434/v1","model":"qwen2.5-coder:7b","prompt":"say hi","reply":"hello back","latency_secs":1.5,"prompt_tokens":5,"completion_tokens":3,"tokens_per_sec":2.0,"when":"2026-10-13T00:00:00Z"}"#.utf8)
        let result = try JSONDecoder().decode(LocalModelTryGrade.TryResult.self, from: data)
        XCTAssertEqual(result.model, "qwen2.5-coder:7b")
        XCTAssertEqual(result.reply, "hello back")
        XCTAssertEqual(result.promptTokens, 5)
        XCTAssertEqual(result.completionTokens, 3)
        XCTAssertEqual(result.caption, "1.5s · 2.0 tok/s")
    }

    func testTryResultCaptionOmitsThroughputWhenUnreported() throws {
        let data = Data(#"{"server":"s","model":"m","prompt":"p","reply":"r","latency_secs":0.8,"when":"2026-10-13T00:00:00Z"}"#.utf8)
        let result = try JSONDecoder().decode(LocalModelTryGrade.TryResult.self, from: data)
        XCTAssertNil(result.tokensPerSec)
        XCTAssertEqual(result.caption, "0.8s")
    }

    // Mirrors internal/llm.Grade's real JSON shape (cmd/commandem/model.go
    // --grade --json): omitempty fields (chat_score etc.) are genuinely
    // absent on a 0 score, and the decoder must not choke on that.
    func testGradeResultDecodesTheGoWireShapeIncludingOmittedZeroFields() throws {
        let data = Data(#"{"server":"s","model":"scripted","score":8,"total":13,"chat_score":8,"chat_total":8,"class":"chat-grade","tier":"medium","secs_per_item":1.2,"when":"2026-10-13T00:00:00Z","items":[{"name":"instruction-follow","kind":"chat","pass":true,"secs":1},{"name":"tool-read","kind":"tool","pass":false,"secs":2}]}"#.utf8)
        let result = try JSONDecoder().decode(LocalModelTryGrade.GradeResult.self, from: data)
        XCTAssertEqual(result.score, 8)
        XCTAssertEqual(result.total, 13)
        XCTAssertEqual(result.tier, "medium")
        XCTAssertEqual(result.class, "chat-grade")
        // tool_score/tool_total were omitted (0, omitempty on the Go side):
        // genuinely absent, not a zero the decoder must fabricate.
        XCTAssertNil(result.toolScore)
        XCTAssertNil(result.toolTotal)
        XCTAssertEqual(result.items.count, 2)
        XCTAssertTrue(result.items[0].pass)
        XCTAssertFalse(result.items[1].pass)
    }
}
