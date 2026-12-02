import XCTest
@testable import CommandemMenuBar

/// Plan is a main-window work pane (WorkPane.plan), not a sheet. Entry points,
/// single instance and the pane-mode view contract are pinned by source scans
/// (CommandemWindow.body is at the type-check ceiling and cannot be hosted).
final class PlanPaneRoutingTests: XCTestCase {
    private func source(_ name: String) throws -> String {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/\(name)")
        return try String(contentsOf: url, encoding: .utf8)
    }

    func testPlanKeepsTheSavedShortcutCommandAndRoutesByCommand() {
        XCTAssertEqual(WorkPane.plan.command, "roadmapBoard")
        XCTAssertEqual(WorkPane.forCommand("roadmapBoard"), .plan)
        XCTAssertEqual(WorkPane.plan.title, "Plan")
    }

    func testEveryPlanEntryPointOpensThePane() throws {
        let w = try source("CommandemWindow.swift")
        XCTAssertTrue(PaletteTable.rows.contains(PaletteRow(title: "Plan", command: WorkPane.plan.command)), "palette")
        // The Home onBoard entry is gone: Home merged into Bridge (152799f6a) and
        // the window no longer mounts HomeCommandCenter or OverviewDialog.
        XCTAssertFalse(w.contains("onBoard:"), "no Home onBoard entry remains to route")
        XCTAssertTrue(w.contains("openWorkPane(.plan)\n            })"), "Week theater jump")
        XCTAssertTrue(w.contains("case .plan: workPane == .plan"), "toolbar active tint")
        // pendingWindowCommand "roadmapBoard" routes through WorkPane.forCommand, so
        // there must be NO explicit competing case.
        XCTAssertFalse(w.contains(#"case "roadmapBoard":"#))
        XCTAssertFalse(w.contains("showRoadmapBoard ="))
        XCTAssertFalse(w.contains("$showRoadmapBoard"))
    }

    func testPlanIsMountedOnceAsAPaneAndNeverAsASheet() throws {
        let w = try source("CommandemWindow.swift")
        let mounts = w.components(separatedBy: "RoadmapBoardView(model: model").count - 1
        XCTAssertEqual(mounts, 1, "exactly one Plan mount (the pane arm)")
        XCTAssertTrue(w.contains("case .plan: return AnyView(RoadmapBoardView(model: model, paneHost: workPaneHost"))
        XCTAssertFalse(w.contains(".sheet(isPresented: $showRoadmapBoard)"))
    }

    func testPlanInPaneModeUsesTheStableHostAndHasNoFixedFrameDoneOrTitle() throws {
        let r = try source("RoadmapBoardView.swift")
        XCTAssertTrue(r.contains("var paneHost: WorkPaneHost? = nil"))
        XCTAssertFalse(r.contains("onClose: (() -> Void)?"), "no per-evaluation closure property")
        XCTAssertTrue(r.contains("} else if !inPane {"), "Done only outside a pane")
        XCTAssertTrue(r.contains("if !inPane {\n"), "title only outside a pane")
        XCTAssertTrue(r.contains("ViewThatFits(in: .horizontal)"), "pane header falls back to two rows")
        XCTAssertTrue(r.contains("minWidth: embedded || inPane || inProject ? nil : 980"))
        XCTAssertTrue(r.contains("maxHeight: inPane || inProject ? .infinity"))
        XCTAssertTrue(r.contains("paneHost?.reset(generation: hostGeneration)"), "unmount resets only its own generation")
        XCTAssertTrue(r.contains("paneHost.escapeConsumer"), "Esc clears the search box first")
        XCTAssertFalse(r.contains("if !embedded { dismiss() }"), "leaving Plan goes through closeBoard")
    }

    func testFixtureIsDeterministicAndFullSize() {
        let a = PlanLoadFixture.missions(), b = PlanLoadFixture.missions()
        XCTAssertEqual(a.count, 1522)
        XCTAssertEqual(a.map(\.id), b.map(\.id))
        XCTAssertEqual(Set(a.map(\.id)).count, a.count, "ids are unique")
        XCTAssertTrue(Set(a.map(\.status)).isSuperset(of: ["done", "now", "next", "later"]))
    }
}
