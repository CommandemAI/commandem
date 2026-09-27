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

        let scoped = #"{"nodes":[{"id":"matrix-deadbeef","session_id":"codex-session","title":"Matrix","root":true,"source":"codex","account":"work","project":"Commandem"}],"edges":[]}"#.data(using: .utf8)!
        let scopedNode = try XCTUnwrap(JSONDecoder().decode(SessionGraphData.self, from: scoped).nodes.first)
        XCTAssertEqual(scopedNode.resumeTarget,
                       SessionResumeTarget(project: "Commandem", session: "codex-session",
                                           provider: "codex", account: "work"))
    }

    func testMatrixIndexFreshnessDecodesAdditivelyAndExplainsStaleCause() throws {
        let current = #"{"nodes":[],"edges":[],"build_stats":{"duration_ms":4,"embedding_cache_hits":0,"embedding_cache_misses":0,"index_state":"stale","index_reason":"codex_inventory_failed","index_updated_at":"2026-09-27T20:00:00Z"}}"#.data(using: .utf8)!
        let graph = try JSONDecoder().decode(SessionGraphData.self, from: current)
        let stats = try XCTUnwrap(graph.build_stats)
        XCTAssertEqual(stats.index_state, "stale")
        XCTAssertEqual(stats.index_reason, "codex_inventory_failed")
        let status = AllSessionsGraphView.indexStatusPresentation(stats)
        XCTAssertEqual(status.title, "Stale")
        XCTAssertEqual(status.systemImage, "exclamationmark.triangle")
        XCTAssertTrue(status.warning)
        XCTAssertTrue(status.help.contains("codex inventory failed"))

        XCTAssertEqual(AllSessionsGraphView.cachedLoadArguments,
                       ["sessions", "--graph", "--all", "--cached", "--json"])
        XCTAssertEqual(AllSessionsGraphView.refreshLoadArguments,
                       ["sessions", "--graph", "--all", "--json"])
        XCTAssertEqual(AllSessionsGraphView.loadArguments(force: false),
                       [AllSessionsGraphView.cachedLoadArguments,
                        AllSessionsGraphView.refreshLoadArguments])
        XCTAssertEqual(AllSessionsGraphView.loadArguments(force: true),
                       [AllSessionsGraphView.refreshLoadArguments])

        let legacy = #"{"nodes":[],"edges":[],"build_stats":{"duration_ms":4,"embedding_cache_hits":0,"embedding_cache_misses":0}}"#.data(using: .utf8)!
        XCTAssertNil(try JSONDecoder().decode(SessionGraphData.self, from: legacy).build_stats?.index_state)
    }
}
