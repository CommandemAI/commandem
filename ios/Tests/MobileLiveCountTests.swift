import XCTest
@testable import Commandem

final class MobileLiveCountTests: XCTestCase {
    private func decode(_ raw: String) throws -> ChatEvent {
        try JSONDecoder().decode(ChatEvent.self, from: Data(raw.utf8))
    }

    func testLegacyEmptyLiveThinkingRemainsIgnoredAndCountKeysAbsent() throws {
        let event = try decode(#"{"event":"thinking","ts":"2026-11-02T00:00:00Z","text":""}"#)
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(event)) as? [String: Any])
        XCTAssertNil(object["stepCount"])
        XCTAssertNil(object["earlierSteps"])
        var turn = MobileTurnAccumulator(provider: "codex")
        turn.consume(event)
        turn.consume(try decode(#"{"event":"thinking","ts":"2026-11-02T00:00:00Z","text":"","stepCount":0,"earlierSteps":0}"#))
        XCTAssertTrue(turn.details.isEmpty)
        XCTAssertEqual(turn.text, "")
    }

    func testExplicitLiveCountSurvivesDecoderAccumulatorAndNeutralGrouping() throws {
        let event = try decode(#"{"event":"thinking","ts":"2026-11-02T00:00:00Z","provider":"codex","text":"","stepCount":3,"earlierSteps":9}"#)
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(event)) as? [String: Any])
        XCTAssertEqual(object["stepCount"] as? Int, 3)
        XCTAssertEqual(object["earlierSteps"] as? Int, 9)
        var turn = MobileTurnAccumulator(provider: "codex")
        turn.consume(event)
        turn.consume(try decode(#"{"event":"tool","ts":"2026-11-02T00:00:00Z","tool":"Read","tool_id":"synthetic-retained-call","tool_input":"Synthetic retained input"}"#))
        turn.consume(try decode(#"{"event":"tool_result","ts":"2026-11-02T00:00:00Z","tool_id":"synthetic-retained-call","text":"Synthetic retained output"}"#))
        XCTAssertEqual(turn.details.count, 2)
        XCTAssertEqual(turn.details.last?.correlationID, "synthetic-retained-call")
        XCTAssertEqual(turn.details.last?.output, "Synthetic retained output")
        guard let detail = turn.details.first, detail.kind == .thinking else { return }
        XCTAssertEqual(detail.text, "")
        XCTAssertEqual(detail.logicalReasoningSteps, 3)
        let groups = MobileDetailGrouping.group(turn.details)
        XCTAssertEqual(groups.count, 2)
        guard case .thinkingRun(let members) = groups[0] else {
            return XCTFail("Explicit count requires a neutral reasoning group")
        }
        XCTAssertEqual(members.count, 1)
        XCTAssertFalse(groups[0].isExpandable)
        XCTAssertEqual(MobileDetailGrouping.thinkingSummary(for: members), "3 reasoning steps")
    }

    func testExplicitSummariesStayResidentAndLegacyChunksStillCoalesce() throws {
        var turn = MobileTurnAccumulator(provider: "codex")
        turn.consume(try decode(#"{"event":"thinking","text":"Legacy "}"#))
        turn.consume(try decode(#"{"event":"thinking","text":"chunks"}"#))
        XCTAssertEqual(turn.details.count, 1)
        XCTAssertEqual(turn.details.first?.text, "Legacy chunks")
        XCTAssertNil(turn.details.first?.stepCount)
        turn.consume(try decode(#"{"event":"thinking","text":"Summary","stepCount":3}"#))
        turn.consume(try decode(#"{"event":"thinking","text":" tail"}"#))
        turn.consume(try decode(#"{"event":"thinking","text":"","stepCount":2}"#))
        XCTAssertEqual(turn.details.count, 3)
        XCTAssertEqual(turn.details[1].text, "Summary tail")
        XCTAssertEqual(turn.details[1].stepCount, 3)
        XCTAssertEqual(turn.details[2].stepCount, 2)
        XCTAssertEqual(MobileDetailGrouping.thinkingSummary(for: turn.details), "6 reasoning steps")
        turn.consume(try decode(#"{"event":"tool","tool":"Read","tool_id":"count-control","stepCount":99}"#))
        XCTAssertNil(turn.details.last?.stepCount)
        XCTAssertEqual(turn.details.last?.correlationID, "count-control")
    }

    func testOmissionTotalsFromMessageAndResultReplaceWithoutReplaying() throws {
        var turn = MobileTurnAccumulator(provider: "claude")
        XCTAssertNil(turn.earlierSteps)
        turn.consume(try decode(#"{"event":"message","role":"assistant","text":"Narration","earlierSteps":9}"#))
        XCTAssertEqual(turn.earlierSteps, 9)
        turn.consume(try decode(#"{"event":"delta","text":"Answer"}"#))
        turn.consume(try decode(#"{"event":"message","role":"assistant","text":"Answer","earlierSteps":4}"#))
        turn.consume(try decode(#"{"event":"result","earlierSteps":4,"usage_reported":true,"prompt_tokens":12,"output_tokens":7}"#))
        XCTAssertEqual(turn.earlierSteps, 4)
        XCTAssertEqual(turn.text, "Narration\n\nAnswer")
        XCTAssertEqual(turn.usage?.inputTokens, 12)
        XCTAssertEqual(turn.usage?.outputTokens, 7)
        XCTAssertTrue(turn.usage?.reported == true)
        turn.consume(try decode(#"{"event":"thinking","text":"","earlierSteps":0}"#))
        XCTAssertEqual(turn.earlierSteps, 4)
        XCTAssertTrue(turn.details.isEmpty)
        let message = ChatMessage(role: "assistant", text: turn.text, ts: nil,
                                  provider: turn.provider, details: turn.details,
                                  usage: turn.usage, earlierSteps: turn.earlierSteps)
        XCTAssertEqual(message.earlierStepsNotice, "4 earlier steps not shown")
    }
}
