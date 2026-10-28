import Foundation
import XCTest
@testable import CommandemMenuBar

final class ChatLimitResumeTransportTests: XCTestCase {
    private func spec(project: String = "Fixture") -> ChatLimitResumeSpec {
        .init(project: project, preferenceKey: project + "\u{1}secondary\u{1}tab:1",
              binding: .init(episode: "fixture-episode",
                ownerAddress: "codex@11111111-1111-4111-8111-111111111111",
                sessionID: "fixture-session", agent: "codex", account: "default",
                rejectedAt: "2027-01-15T08:00:00Z", resetAt: "2027-01-15T09:00:00Z"))
    }

    func testStageUsesExactSnakeCaseAndCompleteNamespaceOnStdin() throws {
        let spec = spec()
        let request = ChatLimitResumeRequest(action: .stage, spec: spec,
            id: ChatLimitResumeID.forEpisode(spec.binding.episode), lastAssistant: "Fixture work paused.")
        let input = try ChatLimitResumeTransport.encode(request)
        let decoded = try JSONDecoder().decode(ChatLimitResumeRequest.self, from: Data(input.utf8))
        XCTAssertEqual(decoded, request)
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(input.utf8)) as? [String: Any])
        XCTAssertEqual(object["last_assistant"] as? String, "Fixture work paused.")
        XCTAssertEqual((object["spec"] as? [String: Any])?["preference_key"] as? String,
                       spec.preferenceKey)
    }

    func testReleaseOmitsTailAndNonStageTailIsRefused() throws {
        let request = ChatLimitResumeRequest(action: .release, spec: spec(), id: "auto-fixture",
                                            lastAssistant: nil)
        let input = try ChatLimitResumeTransport.encode(request)
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(input.utf8)) as? [String: Any])
        XCTAssertNil(object["last_assistant"])
        XCTAssertThrowsError(try ChatLimitResumeTransport.encode(.init(action: .release,
            spec: spec(), id: "auto-fixture", lastAssistant: "not allowed here")))
    }

    func testOversizedRequestAndAssistantTailAreRefusedBeforeCapture() {
        XCTAssertThrowsError(try ChatLimitResumeTransport.encode(.init(action: .stage,
            spec: spec(project: String(repeating: "x", count: 16 * 1024)),
            id: "auto-fixture", lastAssistant: nil)))
        XCTAssertThrowsError(try ChatLimitResumeTransport.encode(.init(action: .stage,
            spec: spec(), id: "auto-fixture", lastAssistant: String(repeating: "x", count: 2401))))
    }

    func testDecodeAcceptsFlatOptionalOutcomeAndRejectsMissingReadyOrSchemaDrift() throws {
        let output = #"{"schema_version":1,"result":{"id":"auto-fixture","ready":false,"reason":"Waiting for usage."}}"#
        let response = try ChatLimitResumeTransport.decode(output)
        XCTAssertEqual(response.schemaVersion, 1)
        XCTAssertEqual(response.result.id, "auto-fixture")
        XCTAssertFalse(response.result.ready)
        XCTAssertNil(response.result.outcome)
        XCTAssertThrowsError(try ChatLimitResumeTransport.decode(
            #"{"schema_version":1,"result":{"id":"auto-fixture","reason":"missing readiness"}}"#))
        XCTAssertThrowsError(try ChatLimitResumeTransport.decode(
            #"{"schema_version":2,"result":{"ready":true,"reason":"schema drift"}}"#))
        XCTAssertThrowsError(try ChatLimitResumeTransport.decode(String(repeating: "x", count: 16 * 1024 + 1)))
    }
}
