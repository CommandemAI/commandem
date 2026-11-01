import AppKit
import XCTest
@testable import CommandemMenuBar

/// One content-free corpus shared with the phone and browser. The resident
/// HTTP shape has ordered details but no text/activity interleaving; test each
/// message's detail projection independently instead of inventing that order.
@MainActor
final class ChatTranscriptSharedCorpusTests: XCTestCase {
    private struct Corpus: Decodable {
        let schema_version: Int
        let cases: [Case]
    }
    private struct Case: Decodable {
        let id: String
        let messages: [Message]
        let expected: Expected
    }
    private struct Message: Decodable {
        let id: String
        let role: String
        let text: String
        let details: [Detail]
        let earlierSteps: Int?
    }
    private struct Detail: Decodable {
        let id: String
        let kind: String
        let title: String?
        let text: String
        let output: String?
        let stepCount: Int?
    }
    private struct Group: Decodable, Equatable {
        let head: String
        let members: [String]
        let steps: Int?
        let expandable: Bool?
    }
    private struct Expected: Decodable {
        let tool_groups: [Group]
        let thinking_groups: [Group]
        let visible_text_ids: [String]
        let detail_texts: [String: String]
    }
    private struct Projection {
        var rows: [CommandemChat.ChatMessage] = []
        var detailByRow: [UUID: String] = [:]
    }

    private func corpus() throws -> Corpus {
        var root = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { root.deleteLastPathComponent() }
        return try JSONDecoder().decode(Corpus.self, from: Data(contentsOf:
            root.appendingPathComponent("contract/fixtures/transcript_presentation/v1.json")))
    }

    private func projection(_ message: Message) -> Projection {
        var value = Projection()
        for detail in message.details {
            var row = CommandemChat.ChatMessage(role: "history_activity", text: detail.text, historical: true)
            row.sourceID = detail.id
            row.recordRevision = "fixture-v1"
            row.historyPartial = true
            row.historyActivityKind = detail.kind == "thinking" ? "thinking" : "tool_call"
            row.stepCount = detail.kind == "thinking" ? max(1, detail.stepCount ?? 1) : 1
            row.toolName = detail.kind == "tool" ? (detail.title ?? "SyntheticTool") : ""
            row.toolInput = detail.kind == "tool" ? detail.text : ""
            value.rows.append(row)
            value.detailByRow[row.id] = detail.id
            if let output = detail.output {
                var result = CommandemChat.ChatMessage(role: "history_activity", text: output, historical: true)
                result.sourceID = detail.id + ":output"
                result.recordRevision = "fixture-v1"
                result.historyPartial = true
                result.historyActivityKind = "tool_output"
                value.rows.append(result)
                value.detailByRow[result.id] = detail.id
            }
        }
        return value
    }

    private func groups(_ heads: [Int: UUID], projection: Projection, thinking: Bool) -> [Group] {
        var result: [Group] = []
        for (index, row) in projection.rows.enumerated() {
            guard heads[index] == row.id,
                  (thinking ? row.historyActivityKind == "thinking" : row.historyActivityKind == "tool_call"),
                  let head = projection.detailByRow[row.id] else { continue }
            let members = projection.rows.enumerated().filter { i, candidate in
                heads[i] == row.id && (thinking
                    ? candidate.historyActivityKind == "thinking"
                    : candidate.historyActivityKind == "tool_call" || candidate.historyActivityKind == "tool_output")
            }.map { $0.element }
            var ids: [String] = []
            for member in members {
                if let id = projection.detailByRow[member.id], !ids.contains(id) { ids.append(id) }
            }
            result.append(Group(head: head, members: ids,
                steps: thinking ? TranscriptDoc.reasoningStepCount(members)
                    : members.filter { $0.historyActivityKind == "tool_call" }.count,
                expandable: thinking ? members.contains { !ChatHistoryRows.isEmptyThinking($0) } : nil))
        }
        return result
    }

    func testSharedResidentDetailsMatchShippedMacGrouping() throws {
        let fixture = try corpus()
        XCTAssertEqual(fixture.schema_version, 1)
        XCTAssertEqual(fixture.cases.count, 16)
        XCTAssertEqual(Set(fixture.cases.map(\.id)).count, fixture.cases.count)
        for scenario in fixture.cases {
            var tools: [Group] = []
            var thoughts: [Group] = []
            var inputTexts: [String: String] = [:]
            for message in scenario.messages {
                XCTAssertTrue(["user", "assistant"].contains(message.role), scenario.id)
                XCTAssertTrue(message.role == "assistant" || message.details.isEmpty, scenario.id)
                for detail in message.details {
                    XCTAssertTrue(["thinking", "tool"].contains(detail.kind), scenario.id)
                    XCTAssertNil(inputTexts.updateValue(detail.text, forKey: detail.id), scenario.id)
                }
                let source = projection(message)
                let before = source.rows
                let toolHeads = TranscriptDoc.toolRunHeads(source.rows)
                let thinkingHeads = TranscriptDoc.thinkingRunHeads(source.rows)
                tools += groups(toolHeads, projection: source, thinking: false)
                thoughts += groups(thinkingHeads, projection: source, thinking: true)
                let folded = TranscriptDoc.build(source.rows,
                    style: .init(bodySize: 13, designName: "System"), newMarker: nil,
                    policy: .init(canRetry: false, expanded: [], expandedTools: []))
                for group in groups(toolHeads, projection: source, thinking: false) {
                    XCTAssertTrue(folded.string.contains("\(group.steps!) steps"), scenario.id)
                }
                for group in groups(thinkingHeads, projection: source, thinking: true) {
                    let count = group.steps ?? group.members.count
                    XCTAssertTrue(folded.string.contains("\(count) reasoning step"), scenario.id)
                }
                let openHeads = Set(thinkingHeads.values)
                let expanded = TranscriptDoc.build(source.rows,
                    style: .init(bodySize: 13, designName: "System"), newMarker: nil,
                    policy: .init(canRetry: false, expanded: [], expandedTools: [], expandedRuns: openHeads))
                for detail in message.details where detail.kind == "thinking" && !detail.text.isEmpty {
                    XCTAssertTrue(expanded.string.contains(ThinkingPresentation.text(detail.text)),
                        "\(scenario.id): expanding must reveal readable reasoning")
                }
                if !message.text.isEmpty {
                    // Main text is independently framed; its ordering against
                    // details was never supplied by the resident HTTP shape.
                    var main = CommandemChat.ChatMessage(role: message.role, text: message.text)
                    main.earlierSteps = max(0, message.earlierSteps ?? 0)
                    let frame = TranscriptDoc.build([main], style: .init(bodySize: 13, designName: "System"), newMarker: nil,
                       policy: .init(canRetry: false, expanded: [], expandedTools: []))
                    XCTAssertTrue(frame.string.contains(message.text),
                        "\(scenario.id): narration and final answer remain visible")
                    if let earlier = message.earlierSteps, earlier > 0 {
                        XCTAssertTrue(frame.string.contains("\(earlier) earlier steps not shown"), scenario.id)
                    }
                }
                XCTAssertEqual(source.rows, before, "\(scenario.id): projection must preserve source")
            }
            XCTAssertEqual(tools, scenario.expected.tool_groups, scenario.id)
            let expectedThinking = scenario.expected.thinking_groups.map {
                Group(head: $0.head, members: $0.members, steps: $0.steps ?? $0.members.count,
                      expandable: $0.expandable)
            }
            XCTAssertEqual(thoughts, expectedThinking, scenario.id)
            XCTAssertEqual(inputTexts, scenario.expected.detail_texts, scenario.id)
            XCTAssertEqual(scenario.messages.filter { !$0.text.isEmpty }.map(\.id),
                scenario.expected.visible_text_ids, "\(scenario.id): main text is a separate visible surface")
        }
    }
}
