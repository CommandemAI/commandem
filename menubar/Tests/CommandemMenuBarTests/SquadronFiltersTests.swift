import XCTest
@testable import CommandemMenuBar

final class SquadronFiltersTests: XCTestCase {
    private func entry(_ id: String, agent: String, status: String, needs: Bool) -> BridgeSquadronMember {
        let json = #"{"id":"\#(id)","agent":"\#(agent)","status":"\#(status)","needs_owner":\#(needs)}"#
        return BridgeSquadronMember(member: try! JSONDecoder().decode(SquadronMemberJSON.self, from: Data(json.utf8)))
    }

    private var squadron: BridgeSquadron {
        BridgeSquadron(id: "sq-1", title: "T", project: "P", members: [
            entry("a", agent: "claude", status: "running", needs: false),
            entry("b", agent: "codex", status: "blocked", needs: true),
            entry("c", agent: "codex", status: "running", needs: false),
        ])
    }

    func testNoFilterHidesNothing() {
        let r = SquadronFilter().apply(to: squadron)
        XCTAssertEqual(r.hidden, 0)
        XCTAssertEqual(r.squadron.members.count, 3)
        XCTAssertNil(SquadronFilter.hiddenLine(r.hidden))
    }

    func testNeedsMeUsesGoField() {
        var f = SquadronFilter(); f.needsMe = true
        let r = f.apply(to: squadron)
        XCTAssertEqual(r.squadron.members.map(\.id), ["b"])
        XCTAssertEqual(SquadronFilter.hiddenLine(r.hidden), "2 hidden by filters")
    }

    func testFacetsAndAcrossOrWithin() {
        var f = SquadronFilter()
        f.kinds = ["codex"]
        f.states = [.running]
        XCTAssertEqual(f.apply(to: squadron).squadron.members.map(\.id), ["c"])
        f.members = ["a", "c"]; f.kinds = []; f.states = []
        XCTAssertEqual(f.apply(to: squadron).squadron.members.map(\.id), ["a", "c"])
    }

    func testStripRow() {
        let sq = try! JSONDecoder().decode(SquadronJSON.self, from: Data(
            #"{"id":"sq-1","title":"Beta","members":[{"id":"a","status":"running"},{"id":"b","status":"blocked","needs_owner":true}]}"#.utf8))
        let rows = SquadronStripRow.rows([sq])
        XCTAssertEqual(rows.first?.line, "1/2 running · 1 needs me")
    }

    private func row(_ id: String, need: Int, standing: Bool = false) -> SquadronStripRow {
        SquadronStripRow(id: id, title: id, running: 1, total: 2, needsMe: need, standing: standing)
    }

    func testStripSummaryCountsExcludeTheGuard() {
        let rows = [row("a", need: 2), row("b", need: 0), row("g", need: 5, standing: true)]
        XCTAssertEqual(SquadronStripRow.summary(rows), "2 squadrons \u{00B7} 2 need me")
        XCTAssertEqual(SquadronStripRow.summary([row("a", need: 0)]), "1 squadron")
    }

    func testStripExpandedShowsOnlyNeedsMeCappedAtThreeWithoutTheGuard() {
        let rows = (0..<5).map { row("s\($0)", need: 1) } + [row("ok", need: 0), row("g", need: 4, standing: true)]
        let e = SquadronStripRow.expanded(rows)
        XCTAssertEqual(e.shown.map(\.id), ["s0", "s1", "s2"])
        XCTAssertEqual(e.more, 2)
    }

    func testStripIsCollapsedByDefault() throws {
        let src = try String(contentsOfFile: #filePath.replacingOccurrences(
            of: "Tests/CommandemMenuBarTests/SquadronFiltersTests.swift",
            with: "Sources/CommandemMenuBar/AdmiralTab.swift"), encoding: .utf8)
        XCTAssertTrue(src.contains("@State var expanded = false"))
    }
}
