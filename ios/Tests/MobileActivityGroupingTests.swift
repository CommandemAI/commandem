import Foundation
import XCTest
@testable import Commandem

/// The same surrogate event-kind corpus is consumed by the desktop reference.
/// The mobile wire has logical calls with attached outputs, not output steps.
final class MobileActivityGroupingTests: XCTestCase {
    private struct Corpus: Decodable {
        let cases: [Scenario]
    }

    private struct Scenario: Decodable {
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
        let text: String
        let title: String?
        let output: String?
        let stepCount: Int?

        var mobile: MobileChatDetail {
            .init(kind: kind == "tool" ? .tool : .thinking,
                  correlationID: id, title: title ?? (kind == "tool" ? "Tool" : "Thinking"),
                  text: text, output: output, filePath: nil, failed: false, stepCount: stepCount)
        }
    }

    private struct Group: Decodable {
        let head: String
        let members: [String]
        let steps: Int?
        let expandable: Bool?
    }

    private struct Expected: Decodable {
        let toolGroups: [Group]
        let thinkingGroups: [Group]
        let visibleTextIDs: [String]
        let detailTexts: [String: String]

        enum CodingKeys: String, CodingKey {
            case toolGroups = "tool_groups"
            case thinkingGroups = "thinking_groups"
            case visibleTextIDs = "visible_text_ids"
            case detailTexts = "detail_texts"
        }
    }

    private func corpus() throws -> Corpus {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        return try JSONDecoder().decode(Corpus.self, from: Data(contentsOf:
            root.appendingPathComponent("contract/fixtures/transcript_presentation/v1.json")))
    }

    func testCanonicalActivityCorpusGroupsWithoutCrossingMessageBoundaries() throws {
        let cases = try corpus().cases
        XCTAssertFalse(cases.isEmpty, "The shared fixture must actually be delivered")
        for scenario in cases {
            for message in scenario.messages {
                let sourceIDs = Set(message.details.map(\.id))
                let expectedTools = scenario.expected.toolGroups.filter { sourceIDs.contains($0.head) }
                let expectedThinking = scenario.expected.thinkingGroups.filter { sourceIDs.contains($0.head) }
                let expectedGroups = expectedTools + expectedThinking
                let expectedCount = message.details.count - expectedGroups.reduce(0) { $0 + $1.members.count - 1 }
                let actual = MobileDetailGrouping.group(message.details.map(\.mobile))
                XCTAssertEqual(actual.count, expectedCount, "\(scenario.id)/\(message.id): independent activity groups")

                // Uses only pre-existing enum cases so the untreated arm is
                // an assertion RED, never a missing-symbol compile failure.
                let toolMembers: [[String]] = actual.compactMap {
                    guard case .toolRun(let members) = $0 else { return nil }
                    return members.compactMap(\.correlationID)
                }
                XCTAssertEqual(toolMembers, expectedTools.map(\.members),
                               "\(scenario.id)/\(message.id): outputs are attached, not counted as extra calls")
                let groupedIDs = Set(expectedGroups.flatMap(\.members))
                let actualSingletons = actual.compactMap { group -> String? in
                    guard case .single(let detail) = group else { return nil }
                    return detail.correlationID
                }
                XCTAssertEqual(actualSingletons, message.details.filter { !groupedIDs.contains($0.id) }.map(\.id),
                               "\(scenario.id)/\(message.id): readable singletons stay visible; empty thinking is quiet")
            }
        }
    }

    func testCanonicalVisibleTextAndDetailTextSurviveFixtureAndGrouping() throws {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let data = try Data(contentsOf: root.appendingPathComponent("contract/fixtures/transcript_presentation/v1.json"))
        for scenario in try corpus().cases {
            let messages = try MobileActivityFixture.messages(caseID: scenario.id, data: data)
            XCTAssertEqual(messages.count, scenario.messages.count, scenario.id)
            var visibleTextIDs: [String] = []
            var projectedDetailTexts: [String: String] = [:]
            for (message, expected) in zip(messages, scenario.messages) {
                XCTAssertEqual(message.role, expected.role, scenario.id)
                XCTAssertEqual(message.text, expected.text, "\(scenario.id): narration and answers must not be replaced by activity")
                XCTAssertEqual(message.earlierSteps, expected.earlierSteps,
                               "\(scenario.id): fixture omission metadata must reach the message, outside its activity groups")
                let localID = try XCTUnwrap(message.localID, scenario.id)
                XCTAssertEqual(localID, "synthetic-activity-\(expected.id)", scenario.id)
                if !message.text.isEmpty {
                    visibleTextIDs.append(String(localID.dropFirst("synthetic-activity-".count)))
                }
                let groups = MobileDetailGrouping.group(message.details ?? [])
                for detail in groups.flatMap(\.members) {
                    let id = try XCTUnwrap(detail.correlationID, scenario.id)
                    XCTAssertNil(projectedDetailTexts.updateValue(detail.text, forKey: id),
                                 "\(scenario.id): projected identity was duplicated")
                }
            }
            XCTAssertEqual(visibleTextIDs, scenario.expected.visibleTextIDs,
                           "\(scenario.id): every declared user, narration and answer stays in source order")
            XCTAssertEqual(projectedDetailTexts, scenario.expected.detailTexts,
                           "\(scenario.id): normalized logical detail text survives actual fixture and grouping")
        }
    }

    func testInterleavedToolMetadataAndNeutralFailureSurviveGrouping() {
        let one = MobileChatDetail(kind: .tool, correlationID: "call-a", title: "Read",
                                   text: "surrogate input", output: "surrogate output",
                                   filePath: "/synthetic/example", failed: true, failureKind: "not_found")
        let thought = MobileChatDetail(kind: .thinking, correlationID: "thought-a", title: "Thinking",
                                       text: "surrogate summary", output: nil, filePath: nil, failed: false)
        let two = MobileChatDetail(kind: .tool, correlationID: "call-b", title: "Read",
                                   text: "surrogate input", output: "second output", filePath: nil, failed: false)
        let groups = MobileDetailGrouping.group([one, thought, two])
        let tools = groups.compactMap { group -> [MobileChatDetail]? in
            guard case .toolRun(let details) = group else { return nil }
            return details
        }
        XCTAssertEqual(tools, [[one, two]], "Thinking must not split a tool run or discard its metadata")
        XCTAssertTrue(one.isNeutralFailure)
        XCTAssertEqual(MobileDetailGrouping.summary(for: [one, two]), "Ran 2 tools: 2 Read")
    }

    func testCanonicalReasoningMembershipExpansionAndCallCounts() throws {
        for scenario in try corpus().cases {
            for message in scenario.messages {
                let source = message.details.map(\.mobile)
                let ids = Set(message.details.map(\.id))
                let groups = MobileDetailGrouping.group(source)
                let reasoning = groups.compactMap { group -> [MobileChatDetail]? in
                    guard case .thinkingRun(let members) = group else { return nil }
                    return members
                }
                let expectedReasoning = scenario.expected.thinkingGroups.filter { ids.contains($0.head) }
                XCTAssertEqual(reasoning.map { $0.compactMap(\.correlationID) }, expectedReasoning.map(\.members),
                               "\(scenario.id)/\(message.id): thinking crosses tools without losing distinct records")
                for (members, expected) in zip(reasoning, expectedReasoning) {
                    let projection = MobileDetailGroup.thinkingRun(members)
                    XCTAssertEqual(projection.isExpandable, expected.expandable,
                                   "\(scenario.id): encrypted-only groups have no misleading expansion")
                    let expectedSteps = expected.steps ?? members.count
                    XCTAssertEqual(MobileDetailGrouping.thinkingSummary(for: members),
                                   "\(expectedSteps) reasoning step\(expectedSteps == 1 ? "" : "s")")
                }
                for group in groups {
                    for detail in group.members {
                        XCTAssertEqual(detail, source.first { $0.correlationID == detail.correlationID },
                                       "\(scenario.id): immutable source metadata must survive")
                    }
                    if case .toolRun(let tools) = group {
                        let expected = try XCTUnwrap(scenario.expected.toolGroups.first {
                            $0.head == tools.first?.correlationID
                        })
                        XCTAssertEqual(tools.count, expected.steps)
                        XCTAssertEqual(MobileDetailGrouping.stepSummary(for: tools), "\(tools.count) steps")
                    }
                }
                XCTAssertEqual(groups.flatMap(\.members).count, source.count,
                               "\(scenario.id): every source detail appears exactly once")
                XCTAssertEqual(Set(groups.flatMap(\.members).compactMap(\.correlationID)), ids)
            }
        }
    }

    func testSyntheticPhoneFixtureUsesCanonicalDataAndRefusesMissingCase() throws {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let data = try Data(contentsOf: root.appendingPathComponent("contract/fixtures/transcript_presentation/v1.json"))
        let messages = try MobileActivityFixture.messages(caseID: "real_http_17_detail_kind_sequence", data: data)
        XCTAssertEqual(messages.count, 1)
        let message = try XCTUnwrap(messages.first)
        XCTAssertEqual(message.provider, "codex")
        XCTAssertEqual(message.text, "Synthetic answer")
        XCTAssertEqual(message.details?.filter { $0.kind == .tool }.count, 7)
        XCTAssertEqual(message.details?.filter { $0.kind == .thinking }.count, 10)
        XCTAssertEqual(MobileDetailGrouping.group(message.details ?? []).count, 2)
        XCTAssertThrowsError(try MobileActivityFixture.messages(caseID: "absent-synthetic-case", data: data))
        XCTAssertThrowsError(try MobileActivityFixture.messages(caseID: "real_http_17_detail_kind_sequence", data: Data("{".utf8)))
    }
    func testCanonical29PhoneFixtureRetainsEveryIndependentDetail() throws {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let data = try Data(contentsOf: root.appendingPathComponent("contract/fixtures/transcript_presentation/v1.json"))
        let messages = try MobileActivityFixture.messages(caseID: "real_http_29_detail_kind_sequence", data: data)
        XCTAssertEqual(messages.count, 1)
        let message = try XCTUnwrap(messages.first)
        XCTAssertEqual(message.provider, "codex")
        XCTAssertEqual(message.text, "Synthetic answer")
        let details = try XCTUnwrap(message.details)
        XCTAssertEqual(details.count, 29)
        let groups = MobileDetailGrouping.group(details)
        XCTAssertEqual(groups.count, 2)
        guard groups.count == 2,
              case .toolRun(let tools) = groups[0],
              case .thinkingRun(let reasoning) = groups[1] else {
            return XCTFail("The 29-detail fixture must produce two independent activity groups")
        }
        let toolPositions = [1, 4, 6, 8, 10, 13, 15, 17, 20, 22, 24, 26]
        let reasoningPositions = [2, 3, 5, 7, 9, 11, 12, 14, 16, 18, 19, 21, 23, 25, 27, 28, 29]
        XCTAssertEqual(tools.compactMap(\.correlationID), toolPositions.map { String(format: "d%02d", $0) })
        XCTAssertEqual(reasoning.compactMap(\.correlationID), reasoningPositions.map { String(format: "d%02d", $0) })
        XCTAssertEqual(tools.first?.output, "synthetic output d01")
        XCTAssertEqual(reasoning.map(\.text), reasoningPositions.map { "Synthetic thought \($0)" })
        XCTAssertEqual(MobileDetailGrouping.stepSummary(for: tools), "12 steps")
        XCTAssertEqual(MobileDetailGrouping.thinkingSummary(for: reasoning), "17 reasoning steps")
        XCTAssertEqual(groups.flatMap(\.members).count, details.count)
    }

    // These use only the pre-existing decoder/grouping API so untreated
    // metadata loss is a semantic assertion RED, not a missing-symbol build.
    func testCountedEmptyReasoningKeepsLogicalCountWithoutSyntheticRows() throws {
        let data = Data(#"{"role":"assistant","text":"Synthetic answer","details":[{"kind":"thinking","title":"Thinking","text":"","failed":false,"stepCount":120}]}"#.utf8)
        let message = try JSONDecoder().decode(ChatMessage.self, from: data)
        let details = try XCTUnwrap(message.details)
        XCTAssertEqual(details.count, 1, "A counted summary is one stored detail, never 120 invented rows")
        let groups = MobileDetailGrouping.group(details)
        XCTAssertEqual(groups.count, 1)
        guard groups.count == 1, case .thinkingRun(let members) = groups[0] else {
            return XCTFail("Empty reasoning must be a quiet reasoning header")
        }
        XCTAssertFalse(groups[0].isExpandable, "A logical count must not create a dead disclosure")
        XCTAssertEqual(members.count, 1)
        XCTAssertEqual(MobileDetailGrouping.thinkingSummary(for: members), "120 reasoning steps")
        XCTAssertEqual(message.text, "Synthetic answer")
        let roundTrip = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(message)) as? [String: Any])
        let encodedDetails = try XCTUnwrap(roundTrip["details"] as? [[String: Any]])
        XCTAssertEqual(encodedDetails.first?["stepCount"] as? Int, 120, "Explicit logical count must survive actual wire decode/encode")
    }

    func testEarlierStepMetadataSurvivesRoundTripWithoutReplacingAnswerOrToolOutput() throws {
        let data = Data(#"{"role":"assistant","text":"Synthetic answer","earlierSteps":17,"details":[{"kind":"tool","correlationID":"retained-call","title":"Read","text":"Synthetic input","output":"Synthetic output","failed":false}]}"#.utf8)
        let message = try JSONDecoder().decode(ChatMessage.self, from: data)
        XCTAssertEqual(message.text, "Synthetic answer")
        XCTAssertEqual(message.details?.count, 1)
        XCTAssertEqual(message.details?.first?.correlationID, "retained-call")
        XCTAssertEqual(message.details?.first?.output, "Synthetic output")
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(message)) as? [String: Any])
        XCTAssertEqual(object["earlierSteps"] as? Int, 17, "Omitted earlier activity must remain available to the visible message-level notice")
        XCTAssertEqual(object["text"] as? String, "Synthetic answer")
    }

    func testLegacyCountMetadataAbsenceKeepsOneStepAndIdenticalOmission() throws {
        let data = Data(#"{"role":"assistant","text":"Legacy synthetic answer","details":[{"kind":"thinking","title":"Thinking","text":"","failed":false}]}"#.utf8)
        let message = try JSONDecoder().decode(ChatMessage.self, from: data)
        let details = try XCTUnwrap(message.details)
        XCTAssertEqual(details.count, 1)
        XCTAssertEqual(MobileDetailGrouping.thinkingSummary(for: details), "1 reasoning step")
        let groups = MobileDetailGrouping.group(details)
        XCTAssertEqual(groups.count, 1)
        XCTAssertFalse(try XCTUnwrap(groups.first).isExpandable)
        let encoded = try JSONEncoder().encode(message)
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: encoded) as? [String: Any])
        XCTAssertNil(object["earlierSteps"], "Legacy omission must not acquire a new encoded zero field")
        let encodedDetails = try XCTUnwrap(object["details"] as? [[String: Any]])
        XCTAssertNil(encodedDetails.first?["stepCount"], "Legacy omission must not acquire an encoded default-one field")
        XCTAssertEqual(try JSONDecoder().decode(ChatMessage.self, from: encoded), message)
    }

    func testToolInvocationCountDoesNotBorrowReasoningMetadata() throws {
        let data = Data(#"{"role":"assistant","text":"Synthetic answer","details":[{"kind":"tool","correlationID":"retained-call","title":"Read","text":"Synthetic input","output":"Synthetic output","failed":false,"stepCount":120}]}"#.utf8)
        let message = try JSONDecoder().decode(ChatMessage.self, from: data)
        let details = try XCTUnwrap(message.details)
        XCTAssertEqual(details.count, 1)
        XCTAssertEqual(MobileDetailGrouping.stepSummary(for: details), "1 step", "Only actual invocations count as tool steps")
        XCTAssertEqual(details.first?.output, "Synthetic output")
        let groups = MobileDetailGrouping.group(details)
        XCTAssertEqual(groups.count, 1)
        guard groups.count == 1, case .single = groups[0] else {
            return XCTFail("Reasoning metadata must not turn one tool into a folded tool run")
        }
    }

    func testReasoningLogicalCountsSumWithoutExpandingRowsOrCountingTools() {
        let counted = MobileChatDetail(kind: .thinking, correlationID: "counted", title: "Thinking",
                                       text: "", output: nil, filePath: nil, failed: false, stepCount: 120)
        let legacy = MobileChatDetail(kind: .thinking, correlationID: "legacy", title: "Thinking",
                                      text: "", output: nil, filePath: nil, failed: false)
        let tool = MobileChatDetail(kind: .tool, correlationID: "call", title: "Read",
                                    text: "Synthetic input", output: "Synthetic output", filePath: nil, failed: false, stepCount: 120)
        XCTAssertEqual(MobileDetailGrouping.thinkingStepCount(for: [counted, tool, legacy]), 121)
        XCTAssertEqual(MobileDetailGrouping.stepSummary(for: [tool]), "1 step")
        let groups = MobileDetailGrouping.group([counted, tool, legacy])
        XCTAssertEqual(groups.count, 2)
        XCTAssertEqual(groups.flatMap(\.members).count, 3, "Counts never manufacture resident detail rows")
        guard case .thinkingRun(let members) = groups[0] else { return XCTFail("Expected quiet reasoning group") }
        XCTAssertFalse(groups[0].isExpandable)
        XCTAssertEqual(MobileDetailGrouping.thinkingSummary(for: members), "121 reasoning steps")
        var maximum = counted
        maximum.stepCount = Int.max
        XCTAssertEqual(MobileDetailGrouping.thinkingStepCount(for: [maximum, legacy]), Int.max,
                       "Untrusted future metadata must not overflow the presentation count")
    }

    func testEarlierStepsNoticeIsIndependentOfActivityDetailsAndAbsentForLegacy() throws {
        let counted = try JSONDecoder().decode(ChatMessage.self, from: Data(#"{"role":"assistant","text":"Synthetic answer","earlierSteps":17}"#.utf8))
        XCTAssertNil(counted.details)
        XCTAssertEqual(counted.earlierStepsNotice, "17 earlier steps not shown")
        XCTAssertEqual(counted.text, "Synthetic answer")
        let legacy = try JSONDecoder().decode(ChatMessage.self, from: Data(#"{"role":"assistant","text":"Legacy answer"}"#.utf8))
        XCTAssertNil(legacy.earlierStepsNotice)
    }

}
