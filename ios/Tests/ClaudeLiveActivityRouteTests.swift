import Foundation
import XCTest
@testable import Commandem

/// Synthetic readable activity through the public HTTP stream seam. These
/// tests neither contact a provider nor claim a mounted ChatView observation.
@MainActor
final class ClaudeLiveActivityRouteTests: XCTestCase {
    private struct Corpus: Decodable {
        let cases: [Scenario]
    }

    private struct Scenario: Decodable {
        let id: String
        let messages: [Message]
    }

    private struct Message: Decodable {
        let details: [Detail]
    }

    private struct Detail: Decodable {
        let id: String
        let kind: String
        let text: String
        let title: String?
        let output: String?
    }

    private let narration = "Synthetic narration before shared activity"
    private let answer = "Synthetic final answer after shared activity"
    private let sessionID = "synthetic-claude-shared-17"
    private let bearer = "synthetic-live-route-token"

    func testClaudeLiveAnswerOnlyPreservesSharedActivity() async throws {
        let turn = try await receiveSharedActivity(includeNarration: false)
        XCTAssertEqual(turn.text, answer, "A single completed answer must remain exact")
        XCTAssertEqual(MobileTranscriptParser.blocks(turn.text).map(\.text), [answer])
    }

    func testClaudeLiveNarrationAndAnswerBothRemainVisible() async throws {
        let turn = try await receiveSharedActivity(includeNarration: true)
        let visible = MobileTranscriptParser.blocks(turn.text).map(\.text).joined(separator: "\n")
        XCTAssertTrue(visible.contains(answer), "The later answer must survive")
        // The current accumulator replaces text on each completed assistant
        // message. Only this preservation assertion is the predicted RED;
        // the actual route, decoder, activity and tool assertions run first.
        XCTAssertTrue(visible.contains(narration),
                      "Earlier completed narration must remain visible alongside the later answer")
        if let first = visible.range(of: narration), let last = visible.range(of: answer) {
            XCTAssertLessThan(first.lowerBound, last.lowerBound,
                              "Narration must remain before the final answer")
        }
    }

    func testClaudeLiveNarrationThenDeltasAndMatchingFinalPreserveBoth() async throws {
        let turn = try await receiveSharedActivity(includeNarration: true, answerEvents: [
            ["event": "delta", "text": "Synthetic final "],
            ["event": "delta", "text": "answer after shared activity"],
            ["event": "message", "role": "assistant", "text": answer],
        ], reportUsage: true)
        assertVisibleSourceTexts(turn, expected: [narration, answer])
    }

    func testClaudeLiveTwoCompletedTextsRemainOnceInSourceOrder() async throws {
        let turn = try await receiveSharedActivity(includeNarration: true, reportUsage: true)
        assertVisibleSourceTexts(turn, expected: [narration, answer])
    }

    func testClaudeLiveDeltasAndMatchingFinalDoNotDuplicateAnswer() async throws {
        let turn = try await receiveSharedActivity(includeNarration: false, answerEvents: [
            ["event": "delta", "text": "Synthetic final "],
            ["event": "delta", "text": "answer after shared activity"],
            ["event": "message", "role": "assistant", "text": answer],
        ], reportUsage: true)
        XCTAssertEqual(turn.text, answer)
        assertVisibleSourceTexts(turn, expected: [answer])
    }

    func testClaudeLiveRepeatedMatchingCompletedAnswerRemainsOnce() async throws {
        let turn = try await receiveSharedActivity(includeNarration: false, answerEvents: [
            ["event": "message", "role": "assistant", "text": answer],
            ["event": "message", "role": "assistant", "text": answer],
        ], reportUsage: true)
        XCTAssertEqual(turn.text, answer, "Repeated matching final snapshots remain idempotent")
        assertVisibleSourceTexts(turn, expected: [answer])
    }

    // Producer-shaped compatibility inputs, not provider canaries: these
    // still use the same synthetic Claude request and owned HTTP transport.
    func testLiveLocalShapedCumulativeTrimmedFinalDoesNotDuplicateCrossRoundDeltas() async throws {
        let first = "  Synthetic first round "
        let second = "and second round  "
        let wholeReply = (first + second).trimmingCharacters(in: .whitespacesAndNewlines)
        let turn = try await receiveSharedActivity(includeNarration: false, openingTextEvents: [
            ["event": "delta", "text": first],
        ], answerEvents: [
            ["event": "delta", "text": second],
            ["event": "message", "role": "assistant", "text": wholeReply],
        ], reportUsage: true)
        XCTAssertEqual(turn.text, wholeReply,
                       "One cumulative completed reply replaces its cross-round delta rendering")
        assertVisibleSourceTexts(turn, expected: [wholeReply])
    }

    func testLiveACPShapedDeltaOnlyResultRetainsEveryTextByte() async throws {
        let first = "  Synthetic delta-only first "
        let second = "and second part  "
        let turn = try await receiveSharedActivity(includeNarration: false, openingTextEvents: [
            ["event": "delta", "text": first],
        ], answerEvents: [
            ["event": "delta", "text": second],
        ], reportUsage: true)
        XCTAssertEqual(turn.text, first + second,
                       "A result without a completed message must retain every delta byte")
    }

    func testLiveAGYShapedCorrectedFinalReplacesDifferentPartialDelta() async throws {
        let corrected = "Synthetic corrected final answer"
        let turn = try await receiveSharedActivity(includeNarration: false, openingTextEvents: [
            ["event": "delta", "text": "Synthetic partial reply"],
        ], answerEvents: [
            ["event": "message", "role": "assistant", "text": corrected],
        ], reportUsage: true)
        XCTAssertEqual(turn.text, corrected,
                       "A corrected completed reply supersedes its different partial delta")
        assertVisibleSourceTexts(turn, expected: [corrected])
    }

    private func assertVisibleSourceTexts(_ turn: MobileTurnAccumulator, expected: [String],
                                          file: StaticString = #filePath, line: UInt = #line) {
        let visible = MobileTranscriptParser.blocks(turn.text).map(\.text).joined(separator: "\n")
        for text in Set(expected) {
            XCTAssertEqual(visible.components(separatedBy: text).count - 1,
                           expected.filter { $0 == text }.count,
                           "Expected completed texts survive once; matching deltas and repeated same finals are not extra text",
                           file: file, line: line)
        }
        var remaining = visible[...]
        for text in expected {
            guard let range = remaining.range(of: text) else {
                XCTFail("Completed source texts must remain visible in source order", file: file, line: line)
                return
            }
            remaining = remaining[range.upperBound...]
        }
    }

    private func receiveSharedActivity(includeNarration: Bool,
                                       openingTextEvents: [[String: Any]] = [],
                                       answerEvents: [[String: Any]]? = nil,
                                       reportUsage: Bool = false) async throws -> MobileTurnAccumulator {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let corpus = try JSONDecoder().decode(Corpus.self, from: Data(contentsOf:
            root.appendingPathComponent("contract/fixtures/transcript_presentation/v1.json")))
        let scenario = try XCTUnwrap(corpus.cases.first {
            $0.id == "real_http_17_detail_kind_sequence"
        })
        XCTAssertEqual(scenario.messages.count, 1)
        let details = try XCTUnwrap(scenario.messages.first).details
        let thoughts = details.filter { $0.kind == "thinking" }
        let tools = details.filter { $0.kind == "tool" }
        XCTAssertEqual(details.count, 17, "The shared corpus must actually be delivered")
        XCTAssertEqual(thoughts.count, 10)
        XCTAssertTrue(thoughts.allSatisfy { !$0.text.isEmpty })
        XCTAssertEqual(tools.count, 7)

        var wire: [[String: Any]] = [
            ["event": "hello", "provider": "claude"],
            ["event": "ready"],
            ["event": "session", "session_id": sessionID],
        ]
        if includeNarration {
            wire.append(["event": "message", "role": "assistant", "text": narration])
        }
        wire.append(contentsOf: openingTextEvents)
        for detail in details {
            switch detail.kind {
            case "thinking":
                wire.append(["event": "thinking", "text": detail.text])
            case "tool":
                let input = try JSONSerialization.data(withJSONObject: ["synthetic_input": detail.text],
                                                       options: [.sortedKeys])
                wire.append(["event": "tool", "tool_id": "synthetic-call-" + detail.id,
                             "tool": try XCTUnwrap(detail.title),
                             "tool_input": try XCTUnwrap(String(data: input, encoding: .utf8))])
            default:
                XCTFail("This finite readable fixture does not cover other detail kinds")
            }
        }
        for tool in tools {
            wire.append(["event": "tool_result", "tool_id": "synthetic-call-" + tool.id,
                         "text": try XCTUnwrap(tool.output), "tool_error": false])
        }
        if let answerEvents {
            wire.append(contentsOf: answerEvents)
        } else {
            wire.append(["event": "message", "role": "assistant", "text": answer])
        }
        wire.append(["event": "result", "session_id": sessionID, "cost_usd": 0])
        if reportUsage {
            let terminal = wire.count - 1
            wire[terminal]["prompt_tokens"] = 11
            wire[terminal]["output_tokens"] = 7
            wire[terminal]["context_window"] = 128
            wire[terminal]["cost_usd"] = 0.125
            wire[terminal]["usage_reported"] = true
        }
        for index in wire.indices {
            wire[index]["ts"] = "2026-11-01T00:00:00Z"
        }
        let lines = try wire.map { event -> String in
            let bytes = try JSONSerialization.data(withJSONObject: event, options: [.sortedKeys])
            return try XCTUnwrap(String(data: bytes, encoding: .utf8))
        }
        StubURLProtocol.reset(body: lines.joined(separator: "\n") + "\n",
                              headers: ["Content-Type": "application/x-ndjson"])
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [StubURLProtocol.self]
        configuration.timeoutIntervalForRequest = 30
        configuration.timeoutIntervalForResource = 30
        let ownedSession = URLSession(configuration: configuration)
        defer { ownedSession.invalidateAndCancel() }
        // Explicit configuration avoids persisted connections, Keychain and
        // interaction uploads. The protocol belongs only to this session.
        let api = CommandemAPI(baseURL: "https://stub.test", token: bearer, demo: false)
        var events: [ChatEvent] = []
        var turn = MobileTurnAccumulator(provider: "")
        for try await event in api.chatStream(
            project: "synthetic-shared-live", resume: "", message: "Synthetic request",
            agent: "claude", idempotencyKey: "synthetic-ios-shared-live-17", session: ownedSession) {
            events.append(event)
            turn.consume(event)
        }

        XCTAssertEqual(StubURLProtocol.captured.count, 1,
                       "Exactly one owned POST must traverse the actual API stream")
        let captured = try XCTUnwrap(StubURLProtocol.captured.first)
        XCTAssertEqual(captured.request.url?.host, "stub.test")
        XCTAssertEqual(captured.request.url?.path, "/api/chat")
        XCTAssertEqual(captured.request.httpMethod, "POST")
        XCTAssertEqual(captured.request.value(forHTTPHeaderField: "Authorization"), "Bearer " + bearer)
        XCTAssertEqual(captured.request.value(forHTTPHeaderField: "Content-Type"), "application/json")
        let body = try XCTUnwrap(JSONSerialization.jsonObject(with: captured.body) as? [String: Any])
        XCTAssertEqual(body["agent"] as? String, "claude")
        XCTAssertEqual(body["project"] as? String, "synthetic-shared-live")
        XCTAssertEqual(body["message"] as? String, "Synthetic request")
        XCTAssertEqual(body["idempotency_key"] as? String, "synthetic-ios-shared-live-17")

        // These are events emitted by the actual NDJSON decoder, not a
        // test-local decoder or direct initializer bypassing the transport.
        XCTAssertEqual(events.map(\.event), try wire.map { try XCTUnwrap($0["event"] as? String) })
        XCTAssertEqual(events.filter { $0.event == "thinking" }.compactMap(\.text), thoughts.map(\.text))
        XCTAssertEqual(events.filter { $0.event == "tool" }.compactMap(\.toolId),
                       tools.map { "synthetic-call-" + $0.id })
        XCTAssertEqual(events.filter { $0.event == "tool_result" }.compactMap(\.toolId),
                       tools.map { "synthetic-call-" + $0.id })
        if answerEvents == nil {
        XCTAssertEqual(events.filter { $0.event == "message" }.compactMap(\.text),
                       includeNarration ? [narration, answer] : [answer])
        } else {
            XCTAssertEqual(events.filter { $0.event == "message" }.compactMap(\.text),
                           try wire.filter { $0["event"] as? String == "message" }
                               .map { try XCTUnwrap($0["text"] as? String) })
        }
        XCTAssertEqual(events.filter { $0.event == "delta" }.compactMap(\.text),
                       try wire.filter { $0["event"] as? String == "delta" }
                           .map { try XCTUnwrap($0["text"] as? String) })
        XCTAssertEqual(events.filter { $0.event == "session" }.compactMap(\.sessionId), [sessionID])
        XCTAssertEqual(events.filter { $0.event == "result" }.compactMap(\.sessionId), [sessionID])
        XCTAssertEqual(events.last?.event, "result")
        XCTAssertFalse(events.contains { $0.event == "error" })
        XCTAssertEqual(turn.provider, "claude")
        if reportUsage {
            let terminal = try XCTUnwrap(events.last)
            XCTAssertEqual(terminal.promptTokens, 11)
            XCTAssertEqual(terminal.outputTokens, 7)
            XCTAssertEqual(terminal.contextWindow, 128)
            XCTAssertEqual(terminal.costUSD, 0.125)
            XCTAssertEqual(terminal.usageReported, true)
            let usage = try XCTUnwrap(turn.usage)
            XCTAssertEqual(usage.inputTokens, 11)
            XCTAssertEqual(usage.outputTokens, 7)
            XCTAssertEqual(usage.contextWindow, 128)
            XCTAssertEqual(usage.costUSD, 0.125)
            XCTAssertTrue(usage.reported)
        }

        let retainedTools = turn.details.filter { $0.kind == .tool }
        let retainedThoughts = turn.details.filter { $0.kind == .thinking }
        XCTAssertEqual(retainedTools.count, 7)
        XCTAssertEqual(retainedTools.compactMap(\.correlationID), tools.map { "synthetic-call-" + $0.id })
        XCTAssertEqual(retainedThoughts.map(\.text).joined(), thoughts.map(\.text).joined(),
                       "All ten readable thought strings must survive adjacent chunk coalescing")
        for (retained, source) in zip(retainedTools, tools) {
            XCTAssertEqual(retained.title, source.title)
            XCTAssertTrue(retained.text.contains(source.text))
            XCTAssertEqual(retained.output, source.output)
            XCTAssertFalse(retained.failed)
        }
        let groups = MobileDetailGrouping.group(turn.details)
        XCTAssertEqual(groups.count, 2, "Tools and reasoning fold independently")
        let toolRuns = groups.compactMap { group -> [MobileChatDetail]? in
            guard case .toolRun(let members) = group else { return nil }
            return members
        }
        let thoughtRuns = groups.compactMap { group -> [MobileChatDetail]? in
            guard case .thinkingRun(let members) = group else { return nil }
            return members
        }
        XCTAssertEqual(toolRuns.count, 1)
        XCTAssertEqual(toolRuns.first?.count, 7)
        XCTAssertEqual(thoughtRuns.count, 1)
        XCTAssertEqual(groups.flatMap(\.members).count, turn.details.count)
        print("CLAUDE_IOS_LIVE_OBSERVED reasoningSteps=\(MobileDetailGrouping.thinkingStepCount(for: retainedThoughts)) residentReasoning=\(retainedThoughts.count) tools=\(retainedTools.count)")
        return turn
    }
}
