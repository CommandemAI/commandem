import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Release-scale evidence for Mission 522. The risk is not decoding 2,000
/// values; it is accidentally evaluating 2,000 composed rows or mounting an
/// editor per row when SwiftUI lays out the real Plan window.
@MainActor
final class PlanScaleTests: XCTestCase {
    private func fixture(count: Int = 2_000, projects: Int = 50)
        -> [CommandemRoadmapBoard.Mission] {
        (0..<count).map { i in
            CommandemRoadmapBoard.Mission(
                project: String(format: "Project-%02d", i % projects),
                workingDir: String(format: "/tmp/Project-%02d", i % projects),
                missionID: String(format: "m-%08x", i + 1), index: i + 1,
                title: "Mission \(i + 1)", status: i % 3 == 0 ? "now" : "next",
                note: nil, issue: nil, tasksDone: i % 4, tasksTotal: 4,
                due: nil, priority: i % 5, estimate: "M")
        }
    }

    /// The Table is ONE document since slice P4: 2,000 Missions evaluate zero
    /// composed rows, the document paints at most `PlanTableDoc.rowCap` lines, and
    /// the planning editor still mounts once (the selected Mission's panel).
    func testTwoThousandMissionTableIsOneBoundedDocumentAndMountsOneEditor() {
        let rowsBefore = RenderWatch.evaluationCount(for: "PlanTableRow")
        let editorsBefore = RenderWatch.evaluationCount(for: "PlanPlanningEditor")
        let model = CommandemModel()
        let cards = fixture()
        let gate = CommandemGate.Entry(path: "", readiness: "missing", contract: nil,
                                       issues: [], written: false)
        let hosting = NSHostingView(rootView:
            RoadmapBoardView(model: model, previewCards: cards, previewPlanMode: "Table",
                             previewGateEntries: [cards[0].id: gate])
                .frame(width: 980, height: 620))
        hosting.frame = NSRect(x: 0, y: 0, width: 980, height: 620)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        defer { window.contentView = nil }

        let started = Date()
        for _ in 0..<20 {
            hosting.layoutSubtreeIfNeeded()
            RunLoop.current.run(until: Date().addingTimeInterval(0.025))
            if RenderWatch.evaluationCount(for: "PlanPlanningEditor") > editorsBefore { break }
        }
        hosting.layoutSubtreeIfNeeded()

        let rowEvaluations = RenderWatch.evaluationCount(for: "PlanTableRow") - rowsBefore
        let editorEvaluations = RenderWatch.evaluationCount(for: "PlanPlanningEditor") - editorsBefore
        let views = PlanDocProbe.textViews(in: hosting)
        let elapsedMS = Int(Date().timeIntervalSince(started) * 1_000)
        print("plan-scale: 2000 missions table document lines=\(views.first.map(PlanDocProbe.missionLines) ?? -1), "
              + "row evaluations=\(rowEvaluations), editor evaluations=\(editorEvaluations), first layout=\(elapsedMS)ms")

        XCTAssertEqual(rowEvaluations, 0, "the Table is a document, never composed rows")
        XCTAssertEqual(views.count, 1)
        XCTAssertLessThanOrEqual(views.first.map(PlanDocProbe.missionLines) ?? Int.max, PlanTableDoc.rowCap)
        XCTAssertGreaterThan(editorEvaluations, 0, "the selected Mission inspector must mount")
        XCTAssertLessThan(editorEvaluations, 10,
                          "planning editors belong only to the selected inspector, never table rows")
    }

    /// The default Missions list is one document: 2,000 Missions evaluate zero
    /// composed Table rows, and the planning editor still mounts once (the
    /// selected Mission's details panel).
    func testTwoThousandMissionsListComposesNoRowsAndMountsOneEditor() {
        let rowsBefore = RenderWatch.evaluationCount(for: "PlanTableRow")
        let editorsBefore = RenderWatch.evaluationCount(for: "PlanPlanningEditor")
        let model = CommandemModel()
        let cards = fixture()
        let gate = CommandemGate.Entry(path: "", readiness: "missing", contract: nil,
                                       issues: [], written: false)
        let hosting = NSHostingView(rootView:
            RoadmapBoardView(model: model, previewCards: cards,
                             previewGateEntries: [cards[0].id: gate])
                .frame(width: 980, height: 620))
        hosting.frame = NSRect(x: 0, y: 0, width: 980, height: 620)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        defer { window.contentView = nil }
        for _ in 0..<20 {
            hosting.layoutSubtreeIfNeeded()
            RunLoop.current.run(until: Date().addingTimeInterval(0.025))
            if RenderWatch.evaluationCount(for: "PlanPlanningEditor") > editorsBefore { break }
        }
        hosting.layoutSubtreeIfNeeded()
        XCTAssertEqual(RenderWatch.evaluationCount(for: "PlanTableRow") - rowsBefore, 0,
                       "the Missions list is a document, never composed Table rows")
        let editors = RenderWatch.evaluationCount(for: "PlanPlanningEditor") - editorsBefore
        XCTAssertGreaterThan(editors, 0, "the selected Mission's details panel must mount")
        XCTAssertLessThan(editors, 10)
    }
}
