import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The per-project Missions tab uses the Plan Missions document + details panel
/// (Mission m-8ec6871c, addendum in docs/design-plan-missions-list.md). Red
/// first: before the change the tab mounted a composed `MissionRow` for the
/// selected Mission and none of the project-scope API existed.
@MainActor
final class PlanProjectMissionsTests: XCTestCase {
    private func card(_ n: Int, status: String = "now", project: String = "Alpha",
                      title: String? = nil, note: String? = nil, id: String? = nil)
        -> CommandemRoadmapBoard.Mission {
        CommandemRoadmapBoard.Mission(
            project: project, workingDir: "/tmp/" + project,
            missionID: id ?? String(format: "m-%08x", n), index: n, title: title ?? "Mission \(n)",
            status: status, note: note, issue: nil, tasksDone: 1, tasksTotal: 3, due: nil)
    }

    // MARK: scope + search + Show Done (pure)

    func testProjectScopeKeepsOnlyThatProjectAndIncludesLater() {
        let cards = [card(1, status: "now"), card(2, status: "later"), card(3, project: "Beta"),
                     card(4, status: "done"), card(5, status: "next")]
        let rows = PlanMissionsDoc.projectScoped(cards, project: "Alpha", showDone: false, query: "")
        XCTAssertEqual(rows.map(\.index), [1, 2, 5], "now, next and later; never another project, Done hidden")
        let withDone = PlanMissionsDoc.projectScoped(cards, project: "Alpha", showDone: true, query: "")
        XCTAssertEqual(Set(withDone.map(\.index)), [1, 2, 4, 5])
    }

    func testSearchFiltersTitleAndNoteCaseInsensitivelyAndSearchesDoneToo() {
        let cards = [card(1, title: "Ship the Parser"), card(2, note: "needs PARSER work"),
                     card(3, title: "Other"), card(4, status: "done", title: "Old parser fix")]
        let hit = PlanMissionsDoc.projectScoped(cards, project: "Alpha", showDone: false, query: "parser")
        XCTAssertEqual(Set(hit.map(\.index)), [1, 2, 4],
                       "a query reaches Done Missions without needing Show Done (the old tab did too)")
        XCTAssertEqual(PlanMissionsDoc.projectScoped(cards, project: "Alpha", showDone: false, query: "  ").count, 3)
    }

    // MARK: panel note cap (ported content cap)

    func testNoteFoldsAtTheCapAndExpandsOnRequest() {
        let long = String(repeating: "n", count: 5_000)
        let folded = PlanMissionsDoc.noteDisplay(long, expanded: false)
        XCTAssertTrue(folded.folded)
        XCTAssertLessThanOrEqual(folded.text.count, PlanMissionsDoc.noteCap + 1)
        let open = PlanMissionsDoc.noteDisplay(long, expanded: true)
        XCTAssertFalse(open.folded)
        XCTAssertLessThanOrEqual(open.text.count, PlanMissionsDoc.noteHardCap + 1, "even expanded text is bounded")
        let short = PlanMissionsDoc.noteDisplay("short", expanded: false)
        XCTAssertEqual(short.text, "short"); XCTAssertFalse(short.folded)
    }

    // MARK: affordances moved into the panel

    func testProjectScopePanelOffersReorderAndNoLongerOffersOpen() {
        let c = card(2)
        let a = PlanMissionActions.offered(for: c, isWorking: false, projectScope: .init(position: 2, count: 5))
        let kinds = Set(a.secondary.map(\.kind))
        XCTAssertTrue(kinds.contains(.moveEarlier) && kinds.contains(.moveLater))
        XCTAssertFalse(kinds.contains(.open), "the panel is the Mission; there is nothing to open")
        for k in [PlanMissionActions.Kind.workInChat, .launch] { XCTAssertTrue(a.primary.contains { $0.kind == k }) }
        for k in [PlanMissionActions.Kind.comments, .rename, .tracker, .delete, .pin] {
            XCTAssertTrue(a.secondary.contains { $0.kind == k }, "\(k)")
        }
    }

    func testReorderIsDisabledAtTheEndsAndWhileBusyAndSaysWhy() {
        func act(_ pos: Int, busy: Bool = false, _ k: PlanMissionActions.Kind) -> PlanMissionActions.Action? {
            PlanMissionActions.offered(for: card(pos), isWorking: busy,
                                       projectScope: .init(position: pos, count: 4)).secondary.first { $0.kind == k }
        }
        XCTAssertEqual(act(1, .moveEarlier)?.enabled, false)
        XCTAssertNotNil(act(1, .moveEarlier)?.disabledReason)
        XCTAssertEqual(act(1, .moveLater)?.enabled, true)
        XCTAssertEqual(act(4, .moveLater)?.enabled, false)
        XCTAssertEqual(act(4, .moveEarlier)?.enabled, true)
        XCTAssertEqual(act(2, busy: true, .moveEarlier)?.enabled, false)
    }

    func testPlanScopeOfferingIsUnchanged() {
        let a = PlanMissionActions.offered(for: card(1), isWorking: false)
        XCTAssertEqual(Set(a.secondary.map(\.kind)),
                       [.comments, .rename, .move, .tracker, .delete, .pin, .week, .open, .operation])
    }

    // MARK: the project tab renders no composed rows

    private func hostRoadmap(count: Int, select: Int?, size: CGSize = CGSize(width: 900, height: 640),
                             body: (NSHostingView<AnyView>) -> Void) {
        let missions = (0..<count).map { i in
            RoadmapMission(stableID: String(format: "m-%08x", i + 1), title: "Mission \(i + 1)",
                           status: ["now", "next", "later", "done"][i % 4], note: "note \(i + 1)",
                           tasks: [RoadmapTask(title: "task a", done: true, state: nil),
                                   RoadmapTask(title: "task b", done: false, state: nil)])
        }
        let preview = RoadmapPreview(missions: missions, passed: 1, total: 1, failing: [])
        let hosting = NSHostingView(rootView: AnyView(
            RoadmapView(project: "Commandem", model: CommandemModel(), preview: preview, previewSelect: select)
                .frame(width: size.width, height: size.height)))
        hosting.frame = NSRect(origin: .zero, size: size)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = hosting
        defer { window.contentView = nil }
        body(hosting)
    }

    func testTwoThousandMissionProjectTabComposesNoMissionRowsAndMountsOneEditor() {
        let rowsBefore = RenderWatch.evaluationCount(for: "MissionRow")
        let tableBefore = RenderWatch.evaluationCount(for: "PlanTableRow")
        let editorsBefore = RenderWatch.evaluationCount(for: "PlanPlanningEditor")
        hostRoadmap(count: 2_000, select: 5) { hosting in
            for _ in 0..<30 {
                hosting.layoutSubtreeIfNeeded()
                RunLoop.current.run(until: Date().addingTimeInterval(0.03))
                if RenderWatch.evaluationCount(for: "PlanPlanningEditor") > editorsBefore { break }
            }
            hosting.layoutSubtreeIfNeeded()
        }
        XCTAssertEqual(RenderWatch.evaluationCount(for: "MissionRow") - rowsBefore, 0,
                       "the project Missions tab is a document: not even the selected Mission is a composed row")
        XCTAssertEqual(RenderWatch.evaluationCount(for: "PlanTableRow") - tableBefore, 0)
        let editors = RenderWatch.evaluationCount(for: "PlanPlanningEditor") - editorsBefore
        XCTAssertGreaterThan(editors, 0, "the selected Mission's details panel must mount")
        XCTAssertLessThan(editors, 10)
    }

    func testProjectScopedBoardViewComposesNoTableRowsAtScale() {
        let cards = (0..<2_000).map { i in card(i + 1, status: ["now", "next", "later"][i % 3]) }
        let before = RenderWatch.evaluationCount(for: "PlanTableRow")
        let hosting = NSHostingView(rootView: AnyView(
            RoadmapBoardView(model: CommandemModel(), previewCards: cards, projectScope: "Alpha")
                .frame(width: 900, height: 600)))
        hosting.frame = NSRect(x: 0, y: 0, width: 900, height: 600)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = hosting
        defer { window.contentView = nil }
        for _ in 0..<10 { hosting.layoutSubtreeIfNeeded(); RunLoop.current.run(until: Date().addingTimeInterval(0.03)) }
        XCTAssertEqual(RenderWatch.evaluationCount(for: "PlanTableRow") - before, 0)
    }

    func testTheProjectTabRoutesListModeThroughThePlanComponents() throws {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar/RoadmapView.swift")
        let src = try String(contentsOf: url, encoding: .utf8)
        XCTAssertTrue(src.contains("projectScope: project"), "list mode embeds the Plan list scoped to this project")
        XCTAssertTrue(src.contains("RoadmapLanes("), "the Board toggle keeps the Kanban lanes")
    }
}
