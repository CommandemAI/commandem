import AppKit
import XCTest
@testable import CommandemMenuBar

/// The Plan (owner request) list (Mission m-8ec6871c): the owner-approved calm
/// document list is the DEFAULT view; Table/Kanban/Timeline/Dependencies stay
/// behind the toggle; every per-row affordance moved to the selected Mission's
/// details panel. Affordance ledger: docs/design-plan-missions-list.md.
final class PlanMissionsListTests: XCTestCase {
    private func card(_ n: Int, status: String = "now", project: String = "Workspace",
                      done: Int? = 1, total: Int? = 3, gate: String? = nil,
                      id: String? = nil, pinned: Bool? = nil)
        -> CommandemRoadmapBoard.Mission {
        var m = CommandemRoadmapBoard.Mission(
            project: project, workingDir: "/tmp/" + project,
            missionID: id ?? String(format: "m-%08x", n), index: n, title: "Mission \(n)",
            status: status, note: "note \(n)", issue: nil, tasksDone: done, tasksTotal: total, due: nil)
        m.gateReadiness = gate
        m.pinned = pinned
        return m
    }

    // MARK: default view + toggle persistence

    func testMissionsIsTheDefaultAndSavedChoicesStillResolve() {
        XCTAssertEqual(PlanViewMode.resolve(nil), .missions, "no saved choice -> the new default")
        XCTAssertEqual(PlanViewMode.resolve(""), .missions)
        XCTAssertEqual(PlanViewMode.resolve("nonsense"), .missions, "an unknown value never blanks the pane")
        // An owner who picked another view keeps it: the raw values are the persisted contract.
        XCTAssertEqual(PlanViewMode.resolve("Table"), .table)
        XCTAssertEqual(PlanViewMode.resolve("Board"), .board)
        XCTAssertEqual(PlanViewMode.resolve("Timeline"), .timeline)
        XCTAssertEqual(PlanViewMode.resolve("Dependencies"), .dependencies)
    }

    func testToggleOffersMissionsFirstThenEveryExistingView() {
        XCTAssertEqual(PlanViewMode.allCases.map(\.label),
                       ["Missions", "Table", "Kanban", "Timeline", "Dependencies"])
        XCTAssertEqual(PlanViewMode.storageKey, "commandem.plan.view")
        XCTAssertEqual(PlanViewMode.board.rawValue, "Board", "Kanban keeps its persisted raw value")
    }

    func testViewAndShowDonePreferencesPersistThroughAppStorage() throws {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar/RoadmapBoardView.swift")
        let src = try String(contentsOf: url, encoding: .utf8)
        XCTAssertTrue(src.contains(#"@AppStorage("commandem.plan.view") private var modeRaw = PlanViewMode.missions.rawValue"#))
        XCTAssertTrue(src.contains(#"@AppStorage("commandem.plan.showDone") private var planShowDone = false"#))
        XCTAssertTrue(src.contains(#"@AppStorage("commandem.projectMissions.showDone") private var projectShowDone = false"#),
                      "the per-project Missions tab keeps its own Show Done key")
        XCTAssertTrue(src.contains("projectScope == nil ? planShowDone : projectShowDone"), "Plan reads/writes its own key")
        XCTAssertTrue(src.contains("case Mode.table.rawValue: tableView"), "Table stays a full, unchanged implementation")
        XCTAssertTrue(src.contains("default: missionsView"), "an unknown saved value resolves to the default, like PlanViewMode.resolve")
    }

    // MARK: document list

    func testVisibleGroupsByWorkflowAndHidesDoneUntilAsked() {
        let cards = [card(1, status: "next"), card(2, status: "done"), card(3, status: "now"),
                     card(4, status: "later"), card(5, status: "now")]
        XCTAssertEqual(PlanMissionsDoc.visible(cards, showDone: false).map(\.index), [3, 5, 1, 4],
                       "now, next, later; the caller's order is kept inside a group")
        XCTAssertEqual(PlanMissionsDoc.visible(cards, showDone: true).map(\.index), [3, 5, 1, 4, 2])
    }

    func testAnUnknownStatusIsNeverDropped() {
        let cards = [card(1, status: "now"), card(2, status: "someday")]
        XCTAssertEqual(PlanMissionsDoc.visible(cards, showDone: false).map(\.index), [1, 2])
    }

    func testEveryMissionIsOneLineWithProjectTasksGateAndTitle() {
        let rows = [card(1, gate: "preflighted"), card(2, status: "next", project: "Docs", done: 0, total: 4),
                    card(3, status: "next", total: nil)]
        let built = PlanMissionsDoc.build(rows, selectedID: nil, counts: PlanMissionsDoc.counts(rows))
        let lines = built.text.string.split(separator: "\n").map(String.init)
        XCTAssertEqual(lines.count, 2 + 3, "two section headers + one line per Mission, nothing else")
        XCTAssertTrue(lines[0].hasPrefix("NOW"))
        XCTAssertTrue(lines[1].contains("Workspace") && lines[1].contains("1/3")
                      && lines[1].contains("Preflighted") && lines[1].contains("Mission 1"))
        XCTAssertTrue(lines[3].contains("Docs") && lines[3].contains("0/4") && lines[3].contains("No check"))
        XCTAssertFalse(built.text.string.contains("note 1"), "notes live in the details panel, not on the row")
        XCTAssertEqual(built.ids.count, 3)
    }

    func testAPreflightedCheckIsNeverWordedAsAPassedOutcome() {
        for r in ["preflighted", "needs_review", "draft", "stale", "failed", nil, "missing"] {
            let l = PlanMissionsDoc.gateLabel(r).lowercased()
            XCTAssertFalse(l.contains("pass") || l.contains("verified") || l.contains("done"), l)
        }
    }

    func testSelectionIsOneCardAttributeOnTheSelectedLine() throws {
        let rows = [card(1), card(2), card(3)]
        let counts = PlanMissionsDoc.counts(rows)
        let built = PlanMissionsDoc.build(rows, selectedID: rows[1].id, counts: counts)
        var carded: [String] = []
        built.text.enumerateAttribute(DocDecor.cardAttr, in: NSRange(location: 0, length: built.text.length)) { v, r, _ in
            if v != nil { carded.append((built.text.string as NSString).substring(with: r)) }
        }
        XCTAssertEqual(carded.count, 1)
        XCTAssertTrue(carded[0].contains("Mission 2"))
        XCTAssertTrue(carded[0].hasPrefix("\u{25B8}"), "the selected line carries the marker too (not colour alone)")
        let range = try XCTUnwrap(built.ranges[rows[1].id])
        XCTAssertEqual((built.text.string as NSString).substring(with: range), carded[0])
    }

    func testTitleAndProjectAreCappedBeforeTheyReachTheDocument() {
        let big = String(repeating: "x", count: 5_000)
        var c = card(1, project: String(repeating: "p", count: 80))
        c = CommandemRoadmapBoard.Mission(project: c.project, workingDir: "", missionID: c.missionID, index: 1,
                                          title: big, status: "now", note: nil, issue: nil,
                                          tasksDone: nil, tasksTotal: nil, due: nil)
        let built = PlanMissionsDoc.build([c], selectedID: nil, counts: ["now": 1])
        XCTAssertLessThan(built.text.length, 400, "a read cap is not a render cap")
    }

    func testDocumentKeyChangesOnlyWithRenderedInputs() {
        let a = [card(1), card(2)]
        let counts = PlanMissionsDoc.counts(a)
        let k0 = PlanMissionsDoc.key(a, selectedID: a[0].id, showDone: false, counts: counts)
        XCTAssertEqual(k0, PlanMissionsDoc.key(a, selectedID: a[0].id, showDone: false, counts: counts))
        XCTAssertNotEqual(k0, PlanMissionsDoc.key(a, selectedID: a[1].id, showDone: false, counts: counts))
        XCTAssertNotEqual(k0, PlanMissionsDoc.key(a, selectedID: a[0].id, showDone: true, counts: counts))
        var b = a; b[1] = card(2, done: 3)
        XCTAssertNotEqual(k0, PlanMissionsDoc.key(b, selectedID: a[0].id, showDone: false, counts: counts))
    }

    // MARK: keyboard navigation + selection

    func testArrowsMoveThroughTheSameOrderTheDocumentPaints() {
        let ids = ["a", "b", "c", "d"]
        XCTAssertEqual(PlanMissionNavigation.moved(from: nil, by: 1, in: ids), "a", "no selection -> first")
        XCTAssertEqual(PlanMissionNavigation.moved(from: "a", by: 1, in: ids), "b")
        XCTAssertEqual(PlanMissionNavigation.moved(from: "d", by: 1, in: ids), "d", "clamped at the end")
        XCTAssertEqual(PlanMissionNavigation.moved(from: "a", by: -1, in: ids), "a", "clamped at the start")
        XCTAssertEqual(PlanMissionNavigation.moved(from: "b", by: 10, in: ids), "d", "page moves clamp")
        XCTAssertEqual(PlanMissionNavigation.moved(from: "gone", by: 1, in: ids), "a", "a vanished selection restarts")
        XCTAssertNil(PlanMissionNavigation.moved(from: "a", by: 1, in: []))
    }

    func testSelectionSurvivesWhileVisibleAndFallsBackToTheFirstWhenNot() {
        let ids = ["a", "b"]
        XCTAssertEqual(PlanMissionNavigation.reconciled("b", in: ids), "b")
        XCTAssertEqual(PlanMissionNavigation.reconciled("zzz", in: ids), "a")
        XCTAssertEqual(PlanMissionNavigation.reconciled(nil, in: ids), "a")
        XCTAssertNil(PlanMissionNavigation.reconciled("a", in: []))
    }

    // MARK: details panel: every affordance stays reachable

    func testDetailsPanelOffersEveryAffordanceTheRowsUsedToCarry() {
        let actions = PlanMissionActions.offered(for: card(1), isWorking: false)
        XCTAssertEqual(actions.primary.map(\.kind), [.workInChat, .launch])
        XCTAssertEqual(Set(actions.secondary.map(\.kind)),
                       [.comments, .rename, .move, .tracker, .delete, .pin, .week, .open, .operation])
        XCTAssertTrue((actions.primary + actions.secondary).allSatisfy(\.enabled))
    }

    func testAMissionWithoutADurableIdCannotLaunchOrBeDeletedAndSaysWhy() {
        var c = card(1)
        c = CommandemRoadmapBoard.Mission(project: "P", workingDir: "", missionID: nil, index: 1, title: "T",
                                          status: "now", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil)
        let a = PlanMissionActions.offered(for: c, isWorking: false)
        let launch = a.primary.first { $0.kind == .launch }
        let delete = a.secondary.first { $0.kind == .delete }
        XCTAssertEqual(launch?.enabled, false)
        XCTAssertNotNil(launch?.disabledReason)
        XCTAssertEqual(delete?.enabled, false)
        XCTAssertNotNil(delete?.disabledReason)
        XCTAssertEqual(a.primary.first { $0.kind == .workInChat }?.enabled, true,
                       "Work in Chat only needs the ordinal ref, as before")
    }

    func testWritesAreDisabledWhileAnotherWriteIsInFlight() {
        let a = PlanMissionActions.offered(for: card(1), isWorking: true)
        for kind in [PlanMissionActions.Kind.tracker, .delete, .pin, .rename, .week] {
            XCTAssertEqual((a.primary + a.secondary).first { $0.kind == kind }?.enabled, false, "\(kind)")
        }
        XCTAssertEqual(a.secondary.first { $0.kind == .comments }?.enabled, true, "reading is never blocked")
        XCTAssertEqual(a.secondary.first { $0.kind == .open }?.enabled, true)
    }

    func testDestructiveAndOutwardActionsConfirm() {
        let a = PlanMissionActions.offered(for: card(1), isWorking: false)
        XCTAssertTrue(a.secondary.first { $0.kind == .delete }!.confirms)
        XCTAssertTrue(a.secondary.first { $0.kind == .tracker }!.confirms, "creates a GitHub issue")
        XCTAssertFalse(a.primary.first { $0.kind == .workInChat }!.confirms, "drafts only; the owner sends")
    }

    func testPanelProgressIsMeasuredTaskCompletionAndNeverInvented() throws {
        XCTAssertEqual(try XCTUnwrap(PlanMissionActions.progress(card(1, done: 3, total: 5))), 0.6, accuracy: 0.0001)
        XCTAssertNil(PlanMissionActions.progress(card(1, done: nil, total: nil)))
        XCTAssertNil(PlanMissionActions.progress(card(1, done: 0, total: 0)))
        XCTAssertEqual(try XCTUnwrap(PlanMissionActions.progress(card(1, done: 9, total: 3))), 1.0, accuracy: 0.0001, "clamped")
    }

    // MARK: the list view's own keyboard contract

    @MainActor func testListViewTurnsArrowAndPageKeysIntoSelectionMoves() throws {
        let tv = PlanMissionsTextView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        var moves: [Int] = []
        tv.onMove = { moves.append($0) }
        func press(_ code: UInt16) throws {
            let e = try XCTUnwrap(NSEvent.keyEvent(
                with: .keyDown, location: .zero, modifierFlags: [], timestamp: 0, windowNumber: 0,
                context: nil, characters: "", charactersIgnoringModifiers: "", isARepeat: false, keyCode: code))
            tv.keyDown(with: e)
        }
        try press(125); try press(126); try press(121); try press(116)
        XCTAssertEqual(moves, [1, -1, 10, -10], "down, up, page down, page up")
        XCTAssertTrue(tv.acceptsFirstResponder, "the list takes keyboard focus")
    }
}
