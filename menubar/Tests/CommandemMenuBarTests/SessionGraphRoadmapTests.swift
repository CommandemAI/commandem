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
}
