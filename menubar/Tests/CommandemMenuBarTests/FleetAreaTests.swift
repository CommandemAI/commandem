import XCTest
@testable import CommandemMenuBar

// Coordinator review (S13): the Overview tab's unauthorized/unreachable node
// row must name the exact fix in plain words, not just echo the raw Go
// error. These pin the pure remediation text + the `fleet --json` decode it
// reads from (base_url, the field the command needs).
final class FleetAreaTests: XCTestCase {
    func testRemediationNamesTheNodeAndBothFixCommands() {
        let n = FleetAreaNode(name: "outpost-rehearsal", kind: nil,
                              base_url: "https://outpost.tailnet.test:7375",
                              reachable: false, runs: 0,
                              error: "unauthorized (check the node token)")
        let text = FleetAreaView.remediation(for: n)
        XCTAssertTrue(text.contains("outpost-rehearsal"), text)
        XCTAssertTrue(text.contains("https://outpost.tailnet.test:7375"), text)
        XCTAssertTrue(text.contains("commandem fleet add outpost-rehearsal"), text)
        XCTAssertTrue(text.contains("--token-file"), text)
        XCTAssertTrue(text.contains("commandem fleet rm outpost-rehearsal"), text)
    }

    func testRemediationFallsBackToAPlaceholderWithNoBaseURL() {
        // A managed-agents surface, or a node whose base_url is absent for
        // any other reason, must not print an empty/missing URL silently.
        let n = FleetAreaNode(name: "api-fleet", kind: "managed-agents", base_url: nil,
                              reachable: false, runs: 0, error: "unauthorized (check the node token)")
        let text = FleetAreaView.remediation(for: n)
        XCTAssertTrue(text.contains("<url>"), text)
    }

    // `fleet --json`'s real shape (cmd/commandem/fleet.go's nodeJSON / activeSwarm).
    func testDecodeFleetNodeFromRealShape() {
        let json = Data("""
        {"nodes":[{"name":"outpost-rehearsal","base_url":"https://outpost.tailnet.test:7375","added_at":"2026-10-14T00:00:00Z","reachable":false,"runs":0,"error":"unauthorized (check the node token)","readiness":{}}],"active_swarms":[{"surface":"local","swarm_id":"sw-1-aaaaaaaaaaaa","name":"dep-audit-payments","workers":2}]}
        """.utf8)
        struct Wrapped: Decodable { var nodes: [FleetAreaNode]?; var active_swarms: [FleetAreaActiveSwarm]? }
        let decoded = decodeJSON(Wrapped.self, from: json, context: "test")
        XCTAssertEqual(decoded?.nodes?.first?.name, "outpost-rehearsal")
        XCTAssertEqual(decoded?.nodes?.first?.base_url, "https://outpost.tailnet.test:7375")
        XCTAssertEqual(decoded?.nodes?.first?.reachable, false)
        XCTAssertEqual(decoded?.active_swarms?.first?.displayName, "dep-audit-payments")
    }

    // An empty/absent fleet (no nodes registered) decodes cleanly rather
    // than failing -- the common case for most installs.
    func testDecodeEmptyFleet() {
        struct Wrapped: Decodable { var nodes: [FleetAreaNode]?; var active_swarms: [FleetAreaActiveSwarm]? }
        let decoded = decodeJSON(Wrapped.self, from: Data("{}".utf8), context: "test")
        XCTAssertNotNil(decoded)
        XCTAssertNil(decoded?.nodes)
    }
}
