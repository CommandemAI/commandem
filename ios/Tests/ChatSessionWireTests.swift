import XCTest
@testable import Commandem

/// ChatSession.sourceProject and workbenchAgent never decoded (task t-0f3a22bb,
/// Mission m-8440db10): they were `let` properties with a default value, which the
/// synthesized Decodable skips. The sample is the shared contract fixture the Go
/// encoder is pinned to (internal/contract TestChatSessionsFixtureIsTheGoEncoderOutput).
final class ChatSessionWireTests: XCTestCase {
    private func fixture() throws -> Data {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        return try Data(contentsOf: root.appendingPathComponent("contract/fixtures/chat_sessions/normal.json"))
    }

    private func decode(_ data: Data) throws -> SessionsResponse {
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        return try decoder.decode(SessionsResponse.self, from: data)
    }

    func testWorkbenchLaneSessionDecodesItsSourceProjectAndAgent() throws {
        let sessions = try XCTUnwrap(decode(fixture()).sessions)
        let lane = try XCTUnwrap(sessions.first { $0.id == "sess_1c77bb" })
        XCTAssertEqual(lane.sourceProject, "Commandem-claude-805-web")
        XCTAssertEqual(lane.workbenchAgent, "claude-805-web")
        XCTAssertEqual(lane.effectiveProject(fallback: "Commandem"), "Commandem-claude-805-web",
                       "a folded-in lane session is requested from its own project")
    }

    func testOrdinarySessionKeepsBothFieldsNilAndUsesTheListedProject() throws {
        let sessions = try XCTUnwrap(decode(fixture()).sessions)
        let plain = try XCTUnwrap(sessions.first { $0.id == "sess_8f3a21" })
        XCTAssertNil(plain.sourceProject)
        XCTAssertNil(plain.workbenchAgent)
        XCTAssertEqual(plain.effectiveProject(fallback: "Commandem"), "Commandem")
        XCTAssertEqual(plain.messages, 42)
    }

    /// An older server never sends the fields: it must still decode.
    func testOldPayloadWithoutTheFieldsStillDecodes() throws {
        let old = Data(#"{"project":"P","provider":"claude","sessions":[{"id":"s1","provider":"claude","title":"t","messages":3}]}"#.utf8)
        let s = try XCTUnwrap(decode(old).sessions?.first)
        XCTAssertEqual(s.id, "s1")
        XCTAssertNil(s.sourceProject)
        XCTAssertNil(s.workbenchAgent)
    }

    /// An empty source project never redirects the request (the existing rule).
    func testEmptySourceProjectFallsBackToTheListedProject() throws {
        let data = Data(#"{"project":"P","sessions":[{"id":"s1","messages":1,"source_project":"","workbench_agent":"codex"}]}"#.utf8)
        let s = try XCTUnwrap(decode(data).sessions?.first)
        XCTAssertEqual(s.workbenchAgent, "codex")
        XCTAssertEqual(s.effectiveProject(fallback: "P"), "P")
    }
}
