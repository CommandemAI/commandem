import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Finds the document text views a mounted Plan view really contains.
@MainActor
enum PlanDocProbe {
    static func textViews(in root: NSView) -> [PlanMissionsTextView] {
        var out: [PlanMissionsTextView] = []
        var pending = [root]
        while let v = pending.popLast() {
            if let t = v as? PlanMissionsTextView { out.append(t) }
            pending.append(contentsOf: v.subviews)
        }
        return out
    }
    /// Mission lines in a document: runs carrying the Mission id attribute.
    static func missionLines(_ tv: PlanMissionsTextView) -> Int {
        guard let s = tv.textStorage else { return 0 }
        var ids = Set<String>()
        s.enumerateAttribute(PlanMissionsDoc.missionIDAttr, in: NSRange(location: 0, length: s.length)) { v, _, _ in
            if let id = v as? String { ids.insert(id) }
        }
        return ids.count
    }
}

/// Plan slices P3 and P4: state words, blocking chains, the Table as one document.
@MainActor
final class PlanDocumentsTests: XCTestCase {
    private func card(_ n: Int, status: String = "now", project: String = "P", gate: String? = nil,
                      deps: [String] = [], issues: [String] = [], total: Int? = nil,
                      priority: Int? = nil, due: String? = nil, size: String? = nil)
        -> CommandemRoadmapBoard.Mission {
        var m = CommandemRoadmapBoard.Mission(
            project: project, workingDir: "/tmp/" + project,
            missionID: String(format: "m-%08x", n), index: n, title: "Mission \(n)",
            status: status, note: nil, issue: nil, tasksDone: total == nil ? nil : 1, tasksTotal: total,
            due: due, priority: priority, estimate: size)
        m.gateReadiness = gate
        m.dependsOn = deps
        m.dependencyIssues = issues
        return m
    }
    private func ref(_ n: Int, project: String = "P") -> String { "\(project)@" + String(format: "m-%08x", n) }

    // MARK: state words (table of inputs to word, including each losing case)

    func testStateWordTableFirstMatchWins() {
        typealias W = PlanMissionsDoc.StateWord
        func word(_ status: String = "now", gate: String? = nil, blocked: Int = 0, agent: String? = nil) -> W? {
            PlanMissionsDoc.stateWord(status: status, readiness: gate, blockedBy: blocked, agent: agent)
        }
        XCTAssertEqual(word(gate: "failed", blocked: 2)?.text, "Blocked by 2", "blocked beats a failed check")
        XCTAssertEqual(word(blocked: 1)?.text, "Blocked by 1")
        XCTAssertEqual(word(gate: "failed")?.text, "Check failed")
        XCTAssertEqual(word(gate: "failed")?.tone, .bad)
        XCTAssertEqual(word(gate: "stale")?.text, "Check out of date")
        XCTAssertEqual(word(gate: "draft")?.text, "Check not reviewed")
        XCTAssertEqual(word(gate: "needs_review")?.text, "Check not reviewed")
        XCTAssertEqual(word(gate: "preflighted")?.text, "Ready")
        XCTAssertEqual(word(gate: "preflighted")?.tone, .good)
        XCTAssertEqual(word(gate: nil)?.text, "No check")
        XCTAssertEqual(word(gate: nil)?.tone, .quiet)
        XCTAssertEqual(word(gate: "failed", agent: "Agent running")?.text, "Agent running",
                       "a live agent is the fact that matters most")
        XCTAssertNil(word("done", gate: "failed", blocked: 3), "a finished Mission carries no state word")
    }

    func testBlockedCountsSeeAcrossProjectsAndCountEachKindOnce() {
        let a = card(1, project: "A", deps: [ref(2, project: "B"), ref(3, project: "B"), "B@m-deadbeef"],
                     issues: ["dependency B@m-deadbeef was not found", "cycle risk"])
        let b2 = card(2, status: "now", project: "B"), b3 = card(3, status: "done", project: "B")
        let counts = PlanMissionsDoc.blockedCounts(rows: [a], all: [a, b2, b3])
        // one unfinished (b2), one unresolved, one other issue; the finished one does not block
        XCTAssertEqual(counts[a.id], 3)
        XCTAssertNil(PlanMissionsDoc.blockedCounts(rows: [b2], all: [a, b2, b3])[b2.id])
        XCTAssertEqual(PlanMissionsDoc.blockedCounts(rows: [b2], all: [b2, b3]), [:], "no dependencies, no work")
    }

    func testAgentWordOnlyWhenARunNamesTheMission() {
        let a = card(1), b = card(2)
        let words = PlanMissionsDoc.agentWords(
            rows: [a, b], statesByRef: [a.ref: ["queued", "running"], "Other@m-1": ["running"]])
        XCTAssertEqual(words[a.id], "Agent running")
        XCTAssertNil(words[b.id], "an unlinked run says nothing about this Mission")
        XCTAssertEqual(PlanMissionsDoc.agentWords(rows: [a], statesByRef: [a.ref: ["awaiting_approval", "running"]])[a.id],
                       "Needs your approval")
    }

    func testListLineShowsBlockedAndDropsTheProjectColumnInProjectScope() {
        let rows = [card(1, gate: "preflighted"), card(2, gate: "failed")]
        var style = PlanMissionsDoc.Style(showProject: false)
        style.blocked = [rows[0].id: 2]
        let built = PlanMissionsDoc.build(rows, selectedID: nil, counts: PlanMissionsDoc.counts(rows), style: style)
        let lines = built.text.string.split(separator: "\n").map(String.init)
        XCTAssertTrue(lines[1].contains("Blocked by 2"), "\(lines)")
        XCTAssertFalse(lines[1].contains("\tP\t"), "the project column is dropped in project scope")
        XCTAssertTrue(lines[2].contains("Check failed"))
    }

    // MARK: dependencies as blocking chains

    func testUnblockedConnectedMissionSaysTheExactSentence() {
        XCTAssertEqual(PlanDependenciesDoc.notBlocked, "Not blocked by another Mission.")
        let done = card(1, status: "done"), a = card(2, deps: [done.ref])
        let nodes = CommandemRoadmapBoard.dependencyNodes([done, a])
        let blocks = PlanDependenciesDoc.blocks(nodes, visible: Set([done.id, a.id]))
        let mine = blocks.first { $0.id == a.id }
        XCTAssertEqual(mine?.lines.first, "Not blocked by another Mission.")
    }

    func testBlockingChainReadsNearestFirst() {
        let a = card(1), b = card(2, deps: [ref(1)]), c = card(3, deps: [ref(2)])
        let nodes = CommandemRoadmapBoard.dependencyNodes([a, b, c])
        let blocks = PlanDependenciesDoc.blocks(nodes, visible: Set([a.id, b.id, c.id]))
        let cLines = blocks.first { $0.id == c.id }?.lines ?? []
        XCTAssertEqual(cLines.first, "Waiting on Mission 2, then Mission 1")
        XCTAssertTrue(blocks.prefix(2).allSatisfy { $0.id != a.id }, "the unblocked prerequisite sorts after the blocked ones")
    }

    func testACycleTerminatesAndASecondBlockerListsItsOwnChain() {
        let a = card(1, deps: [ref(2)]), b = card(2, deps: [ref(1)])
        let nodes = CommandemRoadmapBoard.dependencyNodes([a, b])
        let blocks = PlanDependenciesDoc.blocks(nodes, visible: Set([a.id, b.id]))
        XCTAssertEqual(blocks.count, 2)
        XCTAssertTrue(blocks[0].lines[0].hasPrefix("Waiting on"))
    }

    func testMissingReferenceAndProblemsAreNamed() {
        let a = card(1, deps: ["Gone@m-0badf00d"], issues: ["dependency Gone@m-0badf00d was not found", "points at itself"])
        let nodes = CommandemRoadmapBoard.dependencyNodes([a])
        let lines = PlanDependenciesDoc.blocks(nodes, visible: [a.id]).first?.lines ?? []
        XCTAssertTrue(lines.contains("Missing Gone@m-0badf00d"), "\(lines)")
        XCTAssertTrue(lines.contains("points at itself"))
        XCTAssertEqual(lines.filter { $0.contains("not found") }.count, 0, "an issue that repeats a missing ref is not shown twice")
    }

    func testNoConnectedMissionsMeansNoBlocksAndTheDocumentIsOneTextView() {
        XCTAssertTrue(PlanDependenciesDoc.blocks(CommandemRoadmapBoard.dependencyNodes([card(1), card(2)]),
                                                 visible: ["a"]).isEmpty)
        let a = card(1), b = card(2, deps: [ref(1)])
        let blocks = PlanDependenciesDoc.blocks(CommandemRoadmapBoard.dependencyNodes([a, b]), visible: [a.id, b.id])
        let built = PlanDependenciesDoc.build(blocks, selectedID: b.id)
        XCTAssertEqual(built.ids.count, 2)
        XCTAssertNotNil(built.ranges[b.id])
    }

    // MARK: Table document

    func testTableColumnsAppearOnlyWhenAShownRowHasTheField() {
        let bare = [card(1), card(2)]
        let inputs = PlanTableDoc.Inputs(groups: [.init(label: nil, cards: bare)], showProject: false, showSteps: true)
        let c = PlanTableDoc.columns(bare, inputs: inputs)
        XCTAssertEqual(c, PlanTableDoc.Columns(), "no field anywhere: no optional column")
        let header = PlanTableDoc.headerLine(c).split(separator: "\t", omittingEmptySubsequences: false).map(String.init)
        XCTAssertEqual(header, ["", "Status", "#", "Mission"])
        let rich = [card(1, gate: "failed", total: 3, priority: 2, due: "2026-11-20", size: "M")]
        let c2 = PlanTableDoc.columns(rich, inputs: inputs)
        XCTAssertTrue(c2.priority && c2.size && c2.check && c2.tasks && c2.due)
        XCTAssertFalse(c2.step || c2.comments || c2.project)
    }

    func testTableLineIsBlankNotDashForMissingValuesInADrawnColumn() {
        let rows = [card(1, total: 3, priority: 2), card(2)]
        let inputs = PlanTableDoc.Inputs(groups: [.init(label: nil, cards: rows)], showProject: false, showSteps: true)
        let c = PlanTableDoc.columns(rows, inputs: inputs)
        let line = PlanTableDoc.line(for: rows[1], columns: c, selected: false, operationSelected: false, commentCount: nil)
        XCTAssertFalse(line.contains("\u{2014}"))
        XCTAssertTrue(line.hasSuffix("Mission 2"))
    }

    func testTableDocumentHasHeaderFirstMarkersGroupsAndSelection() {
        var pinned = card(1); pinned.pinned = true
        let g1 = PlanTableDoc.Group(label: "Web", cards: [pinned])
        let g2 = PlanTableDoc.Group(label: "No theater", cards: [card(2)])
        var inputs = PlanTableDoc.Inputs(groups: [g1, g2], selectedID: pinned.id, showProject: true, showSteps: false)
        inputs.operationSelected = [pinned.id]
        let built = PlanTableDoc.build(inputs)
        let lines = built.text.string.split(separator: "\n").map(String.init)
        XCTAssertTrue(lines[0].hasPrefix("\tStatus"), "the column header is the first line: \(lines[0])")
        XCTAssertTrue(lines[1].hasPrefix("Web"), "group header line")
        XCTAssertTrue(lines[2].hasPrefix("\u{25B8}\u{25C6}\u{2611}"), "selected, pinned and in the Operation preview: \(lines[2])")
        XCTAssertEqual(built.ids, [pinned.id, card(2).id])
    }

    func testTableRowCapThenShowMore() {
        let rows = (1...(PlanTableDoc.rowCap + 37)).map { card($0) }
        var inputs = PlanTableDoc.Inputs(groups: [.init(label: nil, cards: rows)], showProject: false, showSteps: false)
        XCTAssertEqual(PlanTableDoc.build(inputs).ids.count, PlanTableDoc.rowCap)
        XCTAssertEqual(PlanTableDoc.shown(inputs).total, rows.count)
        inputs.limit += PlanTableDoc.rowCap
        XCTAssertEqual(PlanTableDoc.build(inputs).ids.count, rows.count)
    }

    func testTableCapsTitleAndProject() {
        let long = CommandemRoadmapBoard.Mission(project: "an-extremely-long-project-name", workingDir: "/tmp",
                                                 missionID: "m-00000001", index: 1,
                                                 title: String(repeating: "t", count: 500), status: "now",
                                                 note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil)
        let inputs = PlanTableDoc.Inputs(groups: [.init(label: nil, cards: [long])], showProject: true, showSteps: false)
        let line = PlanTableDoc.build(inputs).text.string.split(separator: "\n")[1]
        XCTAssertLessThan(line.count, 200)
        XCTAssertFalse(line.contains("an-extremely-long-project-name"))
    }

    // MARK: probe: the Table and Dependencies are one text view, not rows

    private func mount(mode: String, cards: [CommandemRoadmapBoard.Mission]) -> (NSHostingView<AnyView>, NSWindow) {
        let hosting = NSHostingView(rootView: AnyView(
            RoadmapBoardView(model: CommandemModel(), previewCards: cards, previewPlanMode: mode)
                .frame(width: 1100, height: 700)))
        hosting.frame = NSRect(x: 0, y: 0, width: 1100, height: 700)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = hosting
        for _ in 0..<8 { hosting.layoutSubtreeIfNeeded(); RunLoop.current.run(until: Date().addingTimeInterval(0.03)) }
        return (hosting, window)
    }

    func testThousandMissionTableIsOneDocumentWithNoComposedRows() {
        let cards = (0..<1_005).map { card($0 + 1, status: ["now", "next", "later", "done"][$0 % 4], gate: $0 % 7 == 0 ? "failed" : nil) }
        let before = RenderWatch.evaluationCount(for: "PlanTableRow")
        let (hosting, window) = mount(mode: "Table", cards: cards)
        defer { window.contentView = nil }
        XCTAssertEqual(RenderWatch.evaluationCount(for: "PlanTableRow") - before, 0, "not a single composed Table row")
        let views = PlanDocProbe.textViews(in: hosting)
        XCTAssertEqual(views.count, 1, "the Table is one document")
        let lines = views.first.map(PlanDocProbe.missionLines) ?? 0
        XCTAssertEqual(lines, PlanTableDoc.rowCap, "bounded by the row cap, not by the roadmap size")
    }

    func testDependenciesViewIsOneDocumentAndEmptyStateUsesTheSentence() {
        let a = card(1), b = card(2, deps: [ref(1)])
        let (hosting, window) = mount(mode: "Dependencies", cards: [a, b])
        defer { window.contentView = nil }
        XCTAssertEqual(PlanDocProbe.textViews(in: hosting).count, 1)
        let (h2, w2) = mount(mode: "Dependencies", cards: [card(1), card(2)])
        defer { w2.contentView = nil }
        XCTAssertEqual(PlanDocProbe.textViews(in: h2).count, 0, "no connected Mission: the empty state, not a document")
    }

    func testTableMemoReturnsTheSameInstanceForTheSameKey() {
        let inputs = PlanTableDoc.Inputs(groups: [.init(label: nil, cards: [card(1)])], showProject: true, showSteps: false)
        let k = PlanTableDoc.key(inputs)
        let first = PlanTableMemo.built(key: k) { PlanTableDoc.build(inputs) }
        let second = PlanTableMemo.built(key: k) { XCTFail("rebuilt"); return PlanTableDoc.build(inputs) }
        XCTAssertTrue(first.text === second.text)
    }
}
