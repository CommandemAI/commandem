import AppKit
import XCTest
@testable import CommandemMenuBar

/// This fixture preserves a real saved-history KIND sequence, not owner text.
/// The central span has seven call/output pairs, six readable reasoning records,
/// and one encrypted-only record. The assistant messages on either side are real
/// boundaries in the extracted shape. The reported screenshot's twelve-call
/// histogram was not matched; this span independently convicts the same failure.
@MainActor
final class ChatHistoryRealSequenceTests: XCTestCase {
    private struct Fixture: Decodable {
        let wireRows: [HistoryPageWire.Row]
        enum CodingKeys: String, CodingKey { case wireRows = "wire_rows" }
    }

    private func rows() throws -> [HistoryPageWire.Row] {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        return try JSONDecoder().decode(Fixture.self,
            from: Data(contentsOf: root.appendingPathComponent("testdata/chat-history-real-sequence.json"))).wireRows
    }

    private func messages() throws -> [CommandemChat.ChatMessage] {
        try ChatHistoryRows.messages(rows(), preserving: [])
    }

    private let reasoning = [4, 7, 10, 13, 16, 19, 22]
    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }

    func testRealWireShapeKeepsEachSourceIdentityAndNeutralActivityFlags() throws {
        let wire = try rows()
        let first = try ChatHistoryRows.messages(wire, preserving: [])
        let replay = try ChatHistoryRows.messages(wire, preserving: first)
        XCTAssertEqual(first.count, 25)
        XCTAssertEqual(replay.map(\.id), first.map(\.id))
        XCTAssertEqual(replay.map(\.sourceID), wire.map(\.sourceID))
        XCTAssertEqual(replay.map(\.recordRevision), wire.map(\.recordRevision))
        XCTAssertEqual(Set(first.map(\.sourceID)).count, 25)
        XCTAssertEqual(first.filter { $0.historyActivityKind == "tool_call" }.count, 7)
        XCTAssertEqual(first.filter { $0.historyActivityKind == "tool_output" }.count, 7)
        XCTAssertEqual(reasoning.filter { !ChatHistoryRows.isEmptyThinking(first[$0]) }.count, 6)
        XCTAssertTrue(ChatHistoryRows.isEmptyThinking(first[22]))
        for message in first where message.role == "history_activity" {
            XCTAssertTrue(message.historical && message.historyPartial)
            XCTAssertFalse(message.toolError)
            XCTAssertNil(message.toolResult)
        }
    }

    func testInterleavedReadableAndEncryptedThinkingCollapseAsOneGroup() throws {
        let source = try messages()
        let before = source
        let heads = TranscriptDoc.thinkingRunHeads(source)
        XCTAssertEqual(Set(reasoning.compactMap { heads[$0] }), [source[4].id],
            "Hidden tool-call/output records must not split visually adjacent thinking into singleton groups")
        XCTAssertEqual(reasoning.filter { heads[$0] == source[4].id }, reasoning)
        XCTAssertNil(heads[0], "The preceding assistant boundary keeps earlier reasoning separate")
        XCTAssertNil(heads[24], "The following assistant boundary keeps later reasoning separate")
        let built = TranscriptDoc.buildWithRanges(source, style: style, newMarker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertEqual(occurrences("7 reasoning steps", in: built.text.string), 1)
        XCTAssertEqual(occurrences("7 saved steps", in: built.text.string), 1)
        XCTAssertFalse(built.text.string.contains("1 reasoning step"),
            "The encrypted member belongs to the same activity span, not a separate singleton")
        for index in reasoning {
            XCTAssertEqual(built.ranges[source[index].id], built.ranges[source[4].id],
                "Collapsed source identities all resolve to the same visible reasoning header")
            if !source[index].text.isEmpty {
                XCTAssertFalse(built.text.string.contains(ChatHistoryRows.activityText(source[index])))
            }
        }
        XCTAssertTrue(built.text.string.contains(source[1].text))
        XCTAssertTrue(built.text.string.contains(source[23].text))
        XCTAssertTrue(built.text.string.contains(ChatHistoryRows.activityText(source[0])))
        XCTAssertTrue(built.text.string.contains(ChatHistoryRows.activityText(source[24])))
        XCTAssertEqual(source, before, "Folding is a display projection and never rewrites source records")
    }

    /// The shipped counterpart of the test below: the interleaved reasoning group expands IN PLACE, once,
    /// markers stripped, without expanding the tool noise around it, and the reader link still names the
    /// whole bounded part.
    func testShippedInterleavedReasoningExpandsInPlaceOnceWithoutToolNoise() throws {
        let source = try messages()
        let head = source[4].id
        let built = TranscriptDoc.buildWithRanges(source, style: style, newMarker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: [], expandedRuns: [head]))
        let text = built.text.string
        XCTAssertEqual(occurrences("Saved reasoning \u{00B7}", in: text), 1, text)
        XCTAssertFalse(text.contains("Tool call:"), "Reasoning expansion does not also expand tool noise")
        XCTAssertFalse(text.contains("**"))
        XCTAssertFalse(text.contains("Reasoning text unavailable"), "expanded reasoning never prints the unavailable placeholder")
        let firstReadable = try XCTUnwrap(reasoning.first { !source[$0].text.isEmpty })
        let firstLine = try XCTUnwrap(TranscriptDoc.thinkLines(source[firstReadable]).first)
        XCTAssertEqual(occurrences(firstLine, in: text), 1, "the first readable record shows inline exactly once")
        for index in reasoning { XCTAssertNotNil(built.ranges[source[index].id], "every member maps to the block") }
        var reader: [UUID] = []
        built.text.enumerateAttribute(.link, in: NSRange(location: 0, length: built.text.length)) { value, _, _ in
            if let url = value as? URL, let hit = TranscriptDoc.parseLink(url), hit.action == "toolrunwindow" { reader.append(hit.id) }
        }
        XCTAssertEqual(reader, [head], "one reader link, for this run")
        let detailRows = try XCTUnwrap(TranscriptDoc.savedRunDetailsMessages(head, messages: source, newMarker: nil))
        XCTAssertEqual(detailRows.map(\.id), Array(source[2..<23]).map(\.id), "the reader still gets the whole bounded part")
        XCTAssertTrue(text.contains(source[1].text))
        XCTAssertTrue(text.contains(source[23].text))
        XCTAssertNotNil(ChatHistoryViewport.sealNativeBody(built.text), "the expanded document seals")
    }

    func testInterleavedGroupDetailsRetainEachReadableSourceOnce() throws {
        // Pins the LEGACY look (owner decision 2026-11-13: saved runs expand in place, live thinking is a
        // timeline). The window route and the old thinking groups remain under HarnessLookSwitch.think == .today.
        HarnessLookSwitch.think = .today; defer { HarnessLookSwitch.think = .shipped }
        let source = try messages()
        let built = TranscriptDoc.buildWithRanges(source, style: style, newMarker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: [], expandedRuns: [source[4].id]))
        let detailRows = try XCTUnwrap(TranscriptDoc.savedRunDetailsMessages(source[4].id, messages: source, newMarker: nil))
        let detail = try XCTUnwrap(SavedToolDetails.Fragment(messages: detailRows, initialRecordID: source[4].id))
        XCTAssertEqual(detail.allSourceIDs, Array(source[2..<23]).map(\.id))
        XCTAssertEqual(detail.sourceRecordIDs, Array(source[2..<23]).map(\.sourceID))
        for index in reasoning where !source[index].text.isEmpty {
            let record = try XCTUnwrap(detail.records.first { $0.id == source[index].id })
            let readable = record.excerpt ?? record.summary
            for line in source[index].text.components(separatedBy: "\n") {
                XCTAssertEqual(occurrences(ThinkingPresentation.text(line), in: readable), 1,
                    "Every source summary part remains readable once in its own bounded record")
            }
            XCTAssertFalse(built.text.string.contains(ChatHistoryRows.activityText(source[index])))
            XCTAssertNotNil(built.ranges[source[index].id])
        }
        XCTAssertFalse(built.text.string.contains("Reasoning text unavailable"))
        XCTAssertTrue(ChatHistoryRows.activityHelp(source[22])?.contains("Reasoning text unavailable") == true)
        XCTAssertFalse(built.text.string.contains("**"))
        XCTAssertFalse(built.text.string.contains("Tool call:"), "Reasoning expansion does not also expand tool noise")
        XCTAssertTrue(built.text.string.contains(source[1].text))
        XCTAssertTrue(built.text.string.contains(source[23].text))
    }

    func testUserAssistantAndNewMarkerBoundariesSplitInterleavedGroups() throws {
        let source = Array(try messages()[2..<23])
        for role in ["user", "assistant"] {
            let divider = CommandemChat.ChatMessage(role: role, text: "Synthetic explicit boundary")
            let separated = Array(source[..<11]) + [divider] + Array(source[11...])
            let heads = TranscriptDoc.thinkingRunHeads(separated)
            XCTAssertEqual(heads[2], separated[2].id)
            XCTAssertEqual(heads[12], separated[12].id)
            XCTAssertNotEqual(heads[2], heads[12], "Reasoning must never aggregate across a real \(role) message")
            XCTAssertNil(heads[11])
        }
        let heads = TranscriptDoc.thinkingRunHeads(source, boundary: 11)
        XCTAssertEqual(heads[2], source[2].id)
        XCTAssertEqual(heads[11], source[11].id)
        XCTAssertNotEqual(heads[2], heads[11], "The New marker remains a grouping boundary")
    }

    func testNewMarkerRendersOnceAtCollapsedCentralThinkingHead() throws {
        var source = try messages()
        let base = Date(timeIntervalSince1970: 1_000)
        for i in source.indices {
            source[i].timestamp = base.addingTimeInterval(Double(i) * 10)
        }
        let marker = base.addingTimeInterval(35)
        XCTAssertEqual(ChatTranscriptView.firstNewBoundary(source, marker: marker), 4,
            "The marker must land on the central collapsed thinking head")
        let heads = TranscriptDoc.thinkingRunHeads(source, boundary: 4)
        XCTAssertEqual(heads[4], source[4].id)
        XCTAssertEqual(reasoning.filter { heads[$0] == source[4].id }, reasoning)
        let built = TranscriptDoc.buildWithRanges(source, style: style, newMarker: marker,
            policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertEqual(occurrences("7 reasoning steps", in: built.text.string), 1)
        XCTAssertEqual(occurrences("── New ──", in: built.text.string), 1,
            "A collapsed reasoning header must not swallow the actual New divider")
    }

    private func occurrences(_ needle: String, in text: String) -> Int {
        text.components(separatedBy: needle).count - 1
    }
}
