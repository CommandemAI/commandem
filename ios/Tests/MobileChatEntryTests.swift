import XCTest
@testable import Commandem

final class MobileChatEntryTests: XCTestCase {
    private func session(_ id: String, minutesAgo: Double?, provider: String? = "claude",
                         source: String? = nil) -> ChatSession {
        var object: [String: Any] = ["id": id, "title": "t-\(id)", "messages": 3]
        if let provider { object["provider"] = provider }
        if let minutesAgo {
            object["last_activity"] = ISO8601DateFormatter().string(
                from: Date(timeIntervalSince1970: 1_000_000 - minutesAgo * 60))
        }
        let data = try! JSONSerialization.data(withJSONObject: object)
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        return try! decoder.decode(ChatSession.self, from: data)
    }

    private func project(_ name: String) -> Project {
        Project(name: name, workingDir: nil, bucket: "attention", summary: "", tags: nil, suggest: nil,
                gitBranch: nil, gitDirty: nil, gitAhead: nil, gitBehind: nil)
    }

    func testOpensNewestSession() {
        let route = MobileChatEntry.route(
            project: "p", sessions: [session("old", minutesAgo: 90), session("new", minutesAgo: 5)],
            fallbackProvider: "claude")
        XCTAssertEqual(route.sessionID, "new")
        XCTAssertEqual(route.title, "t-new")
    }

    func testNoSessionsOpensNewChat() {
        let route = MobileChatEntry.route(project: "p", sessions: [], fallbackProvider: "codex")
        XCTAssertEqual(route.sessionID, "")
        XCTAssertEqual(route.provider, "codex")
    }

    func testSessionProviderWinsOverFallback() {
        let route = MobileChatEntry.route(
            project: "p", sessions: [session("s1", minutesAgo: 1, provider: "codex")], fallbackProvider: "claude")
        XCTAssertEqual(route.provider, "codex")
    }

    func testContinueProjectsKeepGoOrderAttentionFirstAndCap() {
        let attention = ["a1", "a2"].map(project)
        let active = ["b1", "b2", "b3", "b4", "b5"].map(project)
        let names = MobileChatEntry.continueProjects(attention: attention, active: active, limit: 6).map(\.name)
        XCTAssertEqual(names, ["a1", "a2", "b1", "b2", "b3", "b4"])
    }
}
