import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SavedToolGroupBoundaryTests: XCTestCase {
    private func activity(_ kind: String, _ index: Int) -> CommandemChat.ChatMessage {
        var message = CommandemChat.ChatMessage(role: "history_activity", text: kind == "thinking" ? "Owned reasoning" : "", historical: true)
        message.historyActivityKind = kind; message.historyPartial = true
        message.sourceID = "owned-record-\(index)"; message.recordRevision = "revision-\(index)"
        message.toolName = "owned_tool"
        return message
    }
    func testSavedThinkingStaysVisibleBetweenOneCollapsedCallOutputPair() {
        let rows = [activity("tool_call", 0), activity("thinking", 1), activity("tool_output", 2)]
        let built = TranscriptDoc.buildWithRanges(rows, style: .init(bodySize: 13, designName: "System"), newMarker: nil)
        XCTAssertEqual(built.ranges[rows[0].id], built.ranges[rows[2].id])
        XCTAssertNotEqual(built.ranges[rows[0].id], built.ranges[rows[1].id])
        XCTAssertTrue(built.text.string.contains("Owned reasoning"))
        XCTAssertTrue(built.text.string.contains("1 saved step"))
        XCTAssertEqual(built.sourceProjection.allSourceIDs, rows.map(\.id))
    }
    func testShortSavedConversationIsNeverHiddenInsideToolGroup() {
        for role in ["user", "assistant"] {
            let rows = [activity("tool_call", 0), activity("tool_output", 1),
                CommandemChat.ChatMessage(role: role, text: "OWNED REAL CONVERSATION", historical: true),
                activity("tool_call", 3), activity("tool_output", 4)]
            let heads = TranscriptDoc.toolRunHeads(rows)
            XCTAssertNotEqual(heads[0], heads[3], "SAVED_CONVERSATION_SWALLOWED_\(role)")
            XCTAssertNil(heads[2])
            let built = TranscriptDoc.buildWithRanges(rows, style: .init(bodySize: 13, designName: "System"), newMarker: nil)
            XCTAssertTrue(built.text.string.contains("OWNED REAL CONVERSATION"))
            XCTAssertEqual(Set(built.ranges.keys), Set(rows.map(\.id)))
        }
    }
    func testLegacyHistoricalToolMembersRetainExistingLiveFoldPolicy() {
        let rows = (0..<2).map { index in
            var message = CommandemChat.ChatMessage(role: "tool", text: "Owned legacy result", historical: true)
            message.toolID = "owned-\(index)"; message.toolName = "owned_tool"; message.toolInput = "owned input"
            return message
        }
        let heads = TranscriptDoc.toolRunHeads(rows)
        XCTAssertEqual(heads[0], rows[0].id)
        XCTAssertEqual(heads[1], rows[0].id)
        let text = TranscriptDoc.build(rows, style: .init(bodySize: 13, designName: "System"), newMarker: nil).string
        XCTAssertTrue(text.contains("2 steps"))
        XCTAssertFalse(text.contains("saved steps"), "Legacy live-shaped rows do not gain a synthetic source claim")
    }
    func testSharedFourHundredBoundariesStopCrossFoldAliasBridges() {
        let rows = (0..<800).map { activity($0.isMultiple(of: 2) ? "tool_call" : "thinking", $0) }
        let tools = TranscriptDoc.toolRunHeads(rows), reasoning = TranscriptDoc.thinkingRunHeads(rows)
        for heads in [tools, reasoning] {
            for head in Set(heads.values) {
                let indices = heads.keys.filter { heads[$0] == head }
                XCTAssertLessThanOrEqual((indices.max() ?? 0) - (indices.min() ?? 0) + 1, 400,
                    "SAVED_GROUP_ALIAS_EXCEEDS_SOURCE_FRAGMENT")
            }
        }
        XCTAssertNotEqual(tools[398], tools[400])
        XCTAssertNotEqual(reasoning[399], reasoning[401])
        let before = CommandemChat.ChatMessage(role: "user", text: "Owned boundary", historical: true)
        let prepended = [before] + rows
        let extendedTools = TranscriptDoc.toolRunHeads(prepended)
        XCTAssertEqual(extendedTools[401], tools[400], "Prepending a conversation does not rekey complete newer parts")
    }
}
