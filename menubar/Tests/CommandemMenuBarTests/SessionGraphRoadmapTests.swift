import XCTest
@testable import CommandemMenuBar

final class SessionGraphRoadmapTests: XCTestCase {
    func testNodeDecodesRoadmapAnchorsAdditively() throws {
        let json = #"{"nodes":[{"id":"s1","title":"Week work","root":true,"source":"codex","project":"Commandem","roadmap_refs":["Commandem#505"]}],"edges":[]}"#.data(using: .utf8)!
        let graph = try JSONDecoder().decode(SessionGraphData.self, from: json)
        XCTAssertEqual(graph.nodes.first?.roadmap_refs, ["Commandem#505"])

        let old = #"{"nodes":[{"id":"s2","root":true}],"edges":[]}"#.data(using: .utf8)!
        XCTAssertNil(try JSONDecoder().decode(SessionGraphData.self, from: old)
            .nodes.first?.roadmap_refs)
    }

    func testGlobalNodePreservesExactResumeIdentityAndEvidence() throws {
        let json = #"{"nodes":[{"id":"codex-session","title":"Matrix","root":true,"source":"codex","account":"work","project":"Commandem","model":"gpt-6-astra","runtime":"codex-cli"}],"edges":[],"evidence_edges":[{"session":"codex-session","kind":"receipt","id":"run-1","confidence":"observed"}],"build_stats":{"duration_ms":12,"embedding_cache_hits":8,"embedding_cache_misses":0}}"#.data(using: .utf8)!
        let graph = try JSONDecoder().decode(SessionGraphData.self, from: json)
        let node = try XCTUnwrap(graph.nodes.first)
        XCTAssertEqual(node.resumeTarget, SessionResumeTarget(project: "Commandem", session: "codex-session", provider: "codex", account: "work"))
        XCTAssertEqual(node.model, "gpt-6-astra")
        XCTAssertEqual(node.runtime, "codex-cli")
        XCTAssertEqual(graph.evidence_edges?.first?.kind, "receipt")
        XCTAssertEqual(graph.build_stats?.embedding_cache_hits, 8)
    }
}
