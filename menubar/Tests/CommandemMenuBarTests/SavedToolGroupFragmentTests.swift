import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SavedToolGroupFragmentTests: XCTestCase {
    private func source(_ kind: String, _ id: String, text: String = "", input: String = "") throws -> CommandemChat.ChatMessage {
        let bytes = try JSONSerialization.data(withJSONObject: ["event": "history_activity", "role": "assistant", "text": text,
            "tool": "exec_command", "tool_id": "owned-call", "tool_input": input, "historical": true,
            "source_id": id, "record_revision": "revision-" + id, "history_partial": true, "history_activity_kind": kind])
        return try ChatHistoryRows.message(JSONDecoder().decode(HistoryPageWire.Row.self, from: bytes))
    }
    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }
    private func tooltips(_ text: NSAttributedString) -> [String] {
        var values = Set<String>()
        text.enumerateAttribute(.toolTip, in: NSRange(location: 0, length: text.length)) { value, _, _ in
            if let value = value as? String { values.insert(value) }
        }
        return values.sorted()
    }
    func testSingleSavedCallOutputPairIsOneCollapsedSourceGroup() throws {
        let rows = [try source("tool_call", "call", input: #"{"cmd":"owned fixture"}"#),
                    try source("tool_output", "output", text: "owned output")]
        let built = TranscriptDoc.buildWithRanges(rows, style: style, newMarker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertEqual(built.ranges[rows[0].id], built.ranges[rows[1].id], "SAVED_PAIR_NOT_GROUPED")
        XCTAssertTrue(built.text.string.contains("1 saved step"), "SAVED_PAIR_STEP_COUNT_MISSING")
        XCTAssertFalse(built.text.string.contains("2 saved steps"), "Output is not another call")
        XCTAssertFalse(built.text.string.contains("not a complete tool run"), "Truth belongs in one group tooltip/detail")
        XCTAssertTrue(tooltips(built.text).contains { $0.contains("not a complete tool run") }, "SAVED_GROUP_TRUTH_MISSING")
        XCTAssertEqual(built.sourceProjection.allSourceIDs, rows.map(\.id))
        XCTAssertEqual(Set(built.ranges.keys), Set(rows.map(\.id)))
    }
    func testUnavailableReasoningIsQuietTitleWithRetainedTooltipTruth() throws {
        let message = try source("thinking", "reasoning")
        XCTAssertFalse(ChatHistoryRows.activityTitle(message).contains("unavailable"), "REASONING_UNAVAILABLE_TITLE_NOISE")
        let fragment = ChatHistoryDocument.fragment(message, style: style, expanded: false)
        XCTAssertFalse(fragment.string.contains("Reasoning text unavailable"), "REASONING_UNAVAILABLE_BODY_NOISE")
        XCTAssertTrue(tooltips(fragment).contains { $0.contains("Reasoning text unavailable") })
        let grouped = TranscriptDoc.buildWithRanges([message], style: style, newMarker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertFalse(grouped.text.string.contains("Reasoning text unavailable"))
        XCTAssertTrue(tooltips(grouped.text).contains { $0.contains("Reasoning text unavailable") })
    }
    func testLiveSingleToolAndSourceBoundariesStaySeparate() throws {
        var live = CommandemChat.ChatMessage(role: "tool", text: "owned live tool")
        live.toolName = "exec_command"
        XCTAssertTrue(TranscriptDoc.toolRunHeads([live]).isEmpty)
        let call = try source("tool_call", "call", input: "owned input")
        let output = try source("tool_output", "output", text: "owned output")
        let user = CommandemChat.ChatMessage(role: "user", text: "Owned boundary")
        let built = TranscriptDoc.buildWithRanges([call, user, output], style: style, newMarker: nil)
        XCTAssertNotEqual(built.ranges[call.id], built.ranges[output.id])
        XCTAssertEqual(Set(built.sourceProjection.allSourceIDs), Set([call.id, user.id, output.id]))
    }
}

@MainActor
final class SavedToolReadingUnitBaselineTests: XCTestCase {
    private func messages(_ count: Int) -> [CommandemChat.ChatMessage] {
        (0..<count).map { index in
            var value = CommandemChat.ChatMessage(role: "history_activity", text: index.isMultiple(of: 2) ? "" : "owned output", historical: true)
            value.sourceID = "source-\(index)"; value.recordRevision = "revision-\(index)"
            value.historyPartial = true; value.historyActivityKind = index.isMultiple(of: 2) ? "tool_call" : "tool_output"
            value.toolName = "exec_command"; value.toolInput = index.isMultiple(of: 2) ? "owned input" : ""
            return value
        }
    }
    func testInitialToolHeavySavedWindowRetainsConversationContextAndAllGroupIDs() {
        let tools = messages(400)
        let user = CommandemChat.ChatMessage(role: "user", text: "OWNED CONVERSATION BEFORE TOOLS", historical: true)
        let initial = [user] + tools
        let shown = ChatTranscriptView.displayedMessages(messages: initial, showAll: false)
        XCTAssertTrue(shown.contains { $0.id == user.id }, "SAVED_INITIAL_RAW_TAIL_HID_CONVERSATION")
        XCTAssertEqual(Set(shown.map(\.id)), Set(initial.map(\.id)), "A collapsed bounded group must retain every raw identity")
    }
    func testCollapsedFourHundredSourceAliasesCanEnterMeasuredReadingBudget() {
        let rows = messages(400)
        let policy = TranscriptDoc.ActionPolicy(canRetry: false, expanded: [], expandedTools: [])
        let inputs = TranscriptDoc.HistoryRenderInputs(messages: rows, style: .init(bodySize: 13, designName: "System"), marker: nil, policy: policy)
        XCTAssertTrue(inputs.fitsNativeReadingBudget, "SAVED_GROUP_BUDGET_STILL_COUNTS_RAW_ROWS")
        let built = TranscriptDoc.buildWithRanges(rows, style: .init(bodySize: 13, designName: "System"), newMarker: nil, policy: policy)
        XCTAssertEqual(built.sourceProjection.allSourceIDs, rows.map(\.id))
        XCTAssertEqual(Set(built.ranges.keys), Set(rows.map(\.id)))
    }
}
