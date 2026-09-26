import CoreGraphics
import XCTest
@testable import CommandemMenuBar

final class SessionGraphLayoutTests: XCTestCase {
    func testLayoutIsDeterministicBoundedAndCallableOffMainActor() async {
        let nodes = [
            SessionGraphNode(id: "root", title: "Root", root: true, source: "codex",
                             project: "Commandem", degree: 2, hub: true, community: 0,
                             roadmap_refs: nil),
            SessionGraphNode(id: "child-a", title: "A", root: false, source: "claude",
                             project: "Commandem", degree: 1, hub: false, community: 0,
                             roadmap_refs: nil),
            SessionGraphNode(id: "child-b", title: "B", root: false, source: "codex",
                             project: "Commandem", degree: 1, hub: false, community: 0,
                             roadmap_refs: nil),
        ]
        let edges = [
            SessionGraphEdge(parent: "root", child: "child-a", kind: "branch", weight: 1),
            SessionGraphEdge(parent: "root", child: "child-b", kind: "similar", weight: 0.4),
        ]
        let size = CGSize(width: 640, height: 400)

        let first = await Task.detached {
            SessionGraphCanvas.layout(nodes: nodes, edges: edges, size: size)
        }.value
        let second = await Task.detached {
            SessionGraphCanvas.layout(nodes: nodes, edges: edges, size: size)
        }.value

        XCTAssertEqual(first, second)
        XCTAssertEqual(Set(first.keys), Set(nodes.map(\.id)))
        for point in first.values {
            XCTAssertGreaterThanOrEqual(point.x, 0)
            XCTAssertLessThanOrEqual(point.x, size.width)
            XCTAssertGreaterThanOrEqual(point.y, 0)
            XCTAssertLessThanOrEqual(point.y, size.height)
        }
    }
}
