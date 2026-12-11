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

    /// Crash 2026-12-11 (Commandem-2026-12-11-133231.ips, build 11030): two
    /// nodes sharing an id trapped Dictionary(uniqueKeysWithValues:) inside
    /// SessionGraphView.body. A trap cannot be caught in XCTest, so this runs
    /// the builders directly on the fixed code; the old code was convicted by
    /// the crash report, not by a red run.
    func testDuplicateNodeIDsNeverTrapTheGraphBuilders() throws {
        let json = """
        {"nodes":[
          {"id":"dup","title":"First","root":true,"source":"claude","project":"A"},
          {"id":"dup","title":"Second","root":false,"source":"codex","project":"B"},
          {"id":"solo","title":"","root":false,"source":"claude","project":"A"}],
         "edges":[{"parent":"dup","child":"solo","kind":"branch","weight":1}]}
        """
        let data = try JSONDecoder().decode(SessionGraphData.self, from: Data(json.utf8))
        XCTAssertEqual(SessionGraphView.titleIndex(data.nodes), ["dup": "First", "solo": "(untitled)"])
        let points = SessionGraphCanvas.layout(nodes: data.nodes, edges: data.edges,
                                               size: CGSize(width: 400, height: 300))
        XCTAssertEqual(Set(points.keys), ["dup", "solo"])
        let derived = AllSessionsGraphView.derive(data)
        XCTAssertEqual(derived.projectCount, 2)
    }
}
