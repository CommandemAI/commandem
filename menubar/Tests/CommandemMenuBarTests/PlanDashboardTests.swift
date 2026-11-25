import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The Plan dashboard strip (Fable's spec, 2026-11-19). Each tile must count
/// exactly what its label says from the board cards, with the strictness that
/// keeps a tile from lying: a card with no step joins no bucket, legacy is out
/// of the proof denominator, and only a named `verified` state is verified.
final class PlanDashboardTests: XCTestCase {
    private func card(_ id: String, project: String = "P", index: Int = 1, status: String,
                      step: String? = nil, trust: String = "unknown", state: String? = nil,
                      gate: String? = nil, sha: String? = nil, tasks: (Int, Int)? = nil) -> CommandemRoadmapBoard.Mission {
        var c = CommandemRoadmapBoard.Mission(
            project: project, workingDir: "/tmp/" + project, missionID: id, index: index, title: "Title " + id,
            status: status, note: nil, issue: nil,
            tasksDone: tasks?.0, tasksTotal: tasks?.1, due: nil)
        c.gateReadiness = gate
        if let step {
            c.step = MissionStepJSON(step: step, step_index: MissionStepVocab.allCases.firstIndex { $0.rawValue == step } ?? 0,
                                     trust: trust, trust_state: state, trust_label: state.map { "Label " + $0 },
                                     known_by: "known " + id, landed_sha: sha)
        }
        return c
    }

    private func active(_ project: String, _ id: String) -> ActiveNowItem {
        ActiveNowItem(project: project, missionID: id, index: 1, title: "t", state: "running",
                      agent: "claude", runID: "run-" + id, sinceSeconds: 10, action: "watch")
    }

    /// A fixture with every bucket populated, plus ungraded and legacy cards.
    private var fixture: [CommandemRoadmapBoard.Mission] {
        [
            card("m-n1", index: 1, status: "now", step: "shape", trust: "unknown", state: "unknown"),
            card("m-n2", index: 2, status: "now", step: "shape", trust: "unknown", state: "unknown"),
            card("m-n3", index: 3, status: "now", step: "land", trust: "ungated", state: "claimed", sha: "abcdef1234567"),
            card("m-n4", index: 4, status: "now"), // no step: in Now, but in no step bucket
            card("m-x1", index: 5, status: "next", step: "land", trust: "ungated", state: "claimed", sha: "1111111222"),
            card("m-x2", index: 6, status: "later", step: "build", trust: "ungated", state: "claimed", gate: "preflighted"),
            card("m-x3", index: 7, status: "next", step: "verify", trust: "failed", state: "failed"),
            card("m-x4", index: 8, status: "next", gate: "failed"), // ungraded, but its gate failed
            card("m-x5", index: 9, status: "later", gate: "stale"),
            card("m-d1", index: 10, status: "done", step: "done", trust: "verified", state: "verified"),
            card("m-d2", index: 11, status: "done", step: "done", trust: "ungated", state: "claimed"),
            card("m-d3", index: 12, status: "done", step: "shape", trust: "unverified", state: "declared_done"),
            card("m-d4", index: 13, status: "done", step: "shape", trust: "legacy", state: "legacy"),
            card("m-d5", index: 14, status: "done", step: "shape", trust: "legacy", state: "legacy"),
            card("m-d6", index: 15, status: "done"), // ungraded done
        ]
    }

    private func tile(_ s: PlanDashboard.Summary, _ b: PlanDashboard.Bucket) -> PlanDashboard.Tile? {
        s.tiles.first { $0.id == b }
    }

    func testSixCountsOnFixture() {
        let s = PlanDashboard.derive(cards: fixture, activeNow: [active("P", "m-n1")], scope: .project("P"))
        XCTAssertEqual(s.tiles.map(\.id), PlanDashboard.Bucket.allCases)
        XCTAssertEqual(tile(s, .inNow)?.value, "4")
        XCTAssertEqual(tile(s, .inNow)?.support, "1 with an agent")
        XCTAssertEqual(tile(s, .landedOpen)?.value, "2")
        XCTAssertEqual(tile(s, .nowNoWork)?.value, "2")
        XCTAssertEqual(tile(s, .doneProof)?.value, "1 of 3")
        XCTAssertEqual(tile(s, .doneProof)?.support, "2 claimed · 2 older")
        XCTAssertEqual(tile(s, .checkFailed)?.value, "2")
        XCTAssertEqual(tile(s, .checksReady)?.value, "1")
        XCTAssertEqual(tile(s, .checksReady)?.support, "1 out of date")
        XCTAssertEqual(s.stages.map(\.count), [2, 1, 1, 2, 0], "Shape, Build, Verify, Land, Done over open Missions")
        XCTAssertEqual(s.openUngraded, 3)
    }

    func testLegacyIsExcludedFromProofDenominator() {
        let cards = [
            card("m-a", status: "done", step: "done", trust: "verified", state: "verified"),
            card("m-b", status: "done", step: "shape", trust: "legacy", state: "legacy"),
            card("m-c", status: "done", step: "shape", trust: "legacy", state: "legacy"),
        ]
        let s = PlanDashboard.derive(cards: cards, activeNow: [], scope: .fleet)
        XCTAssertEqual(tile(s, .doneProof)?.value, "1 of 1")
        XCTAssertFalse(cards.filter { PlanDashboard.matches(.tile(.doneProof), $0) }.contains { $0.missionID == "m-b" })
    }

    func testNilStepIsInNoBucket() {
        let bare = card("m-bare", status: "now")
        let s = PlanDashboard.derive(cards: [bare, card("m-g", status: "now", step: "shape", state: "unknown")],
                                     activeNow: [], scope: .fleet)
        for step in MissionStepVocab.allCases {
            XCTAssertFalse(PlanDashboard.matches(.stage(step), bare), "nil step matched stage \(step)")
        }
        for b in [PlanDashboard.Bucket.landedOpen, .nowNoWork, .doneProof, .checkFailed, .checksReady] {
            XCTAssertFalse(PlanDashboard.matches(.tile(b), bare), "nil step matched \(b)")
        }
        XCTAssertEqual(tile(s, .nowNoWork)?.value, "1")
        XCTAssertEqual(s.stages.first { $0.step == .shape }?.count, 1)
        XCTAssertEqual(s.ungraded, 1)
    }

    func testVerifiedTrustWithNilTrustStateCountsZero() {
        // An older CLI: coarse trust "verified", no trust_state.
        let old = card("m-old", status: "done", step: "done", trust: "verified", state: nil)
        let s = PlanDashboard.derive(cards: [old], activeNow: [], scope: .fleet)
        XCTAssertFalse(PlanDashboard.isVerified(old))
        XCTAssertEqual(tile(s, .doneProof)?.value, "0 of 1")
    }

    func testCardCapAndOrder() {
        let cards = [
            card("m-i1", project: "B", index: 1, status: "now", step: "shape", state: "unknown"),
            card("m-i2", project: "A", index: 2, status: "now", step: "shape", state: "unknown"),
            card("m-l1", project: "B", index: 3, status: "next", step: "land", state: "claimed", sha: "aaaaaaa1"),
            card("m-l2", project: "A", index: 4, status: "now", step: "land", state: "claimed", sha: "bbbbbbb2"),
            card("m-l3", project: "A", index: 5, status: "later", step: "land", state: "claimed", sha: "ccccccc3"),
            card("m-i3", project: "C", index: 6, status: "now", step: "shape", state: "unknown"),
            card("m-i4", project: "C", index: 7, status: "now", step: "shape", state: "unknown"),
            card("m-i5", project: "C", index: 8, status: "now", step: "shape", state: "unknown"),
        ]
        let lastRun = ["B@m-l1": "2026-11-19T10:00:00Z", "A@m-l3": "2026-11-18T10:00:00Z"]
        let s = PlanDashboard.derive(cards: cards, activeNow: [], missionLastRun: lastRun, scope: .fleet)
        XCTAssertEqual(s.cards.count, PlanDashboard.cardCap)
        // Landed first, most recent run first, then project, then index.
        XCTAssertEqual(s.cards.map { $0.id.split(separator: "\t").last.map(String.init) }, ["m-l1", "m-l3", "m-l2", "m-i2", "m-i1", "m-i3"])
        XCTAssertEqual(s.cards.map(\.reason), [.landedOpen, .landedOpen, .landedOpen, .nowNoWork, .nowNoWork, .nowNoWork])
        XCTAssertEqual(s.moreCards, 2)
        XCTAssertEqual(s.cards.first?.landedSHA, "aaaaaaa")
        let long = card("m-long", status: "next", step: "land", state: "claimed")
        var longCard = long
        longCard = CommandemRoadmapBoard.Mission(project: "P", workingDir: "/tmp/P", missionID: "m-long", index: 1,
            title: String(repeating: "x", count: 400), status: "next", note: nil, issue: nil,
            tasksDone: nil, tasksTotal: nil, due: nil)
        longCard.step = long.step
        let capped = PlanDashboard.derive(cards: [longCard], activeNow: [], scope: .fleet)
        XCTAssertEqual(capped.cards.first?.title.count, PlanDashboard.titleCap)
    }

    func testWipTintOnlyInProjectScope() {
        let many = (1...(RoadmapPulse.wipSoftLimit + 1)).map {
            card("m-w\($0)", index: $0, status: "now", step: "build", state: "claimed")
        }
        let fleet = PlanDashboard.derive(cards: many, activeNow: [], scope: .fleet)
        let project = PlanDashboard.derive(cards: many, activeNow: [], scope: .project("P"))
        XCTAssertEqual(tile(fleet, .inNow)?.tone, .neutral)
        XCTAssertEqual(tile(project, .inNow)?.tone, .warn)
        let few = PlanDashboard.derive(cards: Array(many.prefix(RoadmapPulse.wipSoftLimit)), activeNow: [], scope: .project("P"))
        XCTAssertEqual(tile(few, .inNow)?.tone, .neutral)
    }

    func testEmptyAndAllUngraded() {
        let empty = PlanDashboard.derive(cards: [], activeNow: [], scope: .fleet)
        XCTAssertTrue(empty.cards.isEmpty)
        XCTAssertEqual(empty.stages.map(\.count), [0, 0, 0, 0, 0])
        XCTAssertEqual(empty.stages.count, 5, "zero cells are kept, never hidden")
        let ungraded = PlanDashboard.derive(cards: [card("m-u", status: "now"), card("m-v", status: "done")],
                                            activeNow: [], scope: .fleet)
        XCTAssertEqual(tile(ungraded, .landedOpen)?.value, "Not graded")
        XCTAssertEqual(tile(ungraded, .doneProof)?.value, "Not graded")
        XCTAssertEqual(tile(ungraded, .inNow)?.value, "1")
    }

    func testProjectScopeCountsOnlyThatProject() {
        let cards = [card("m-1", project: "A", status: "now"), card("m-2", project: "B", status: "now")]
        XCTAssertEqual(tile(PlanDashboard.derive(cards: cards, activeNow: [], scope: .project("A")), .inNow)?.value, "1")
        XCTAssertEqual(tile(PlanDashboard.derive(cards: cards, activeNow: [], scope: .fleet), .inNow)?.value, "2")
    }

    func testLargeCountsAreGrouped() {
        let many = (1...1350).map { card("m-\($0)", index: $0, status: "now", step: "shape", state: "unknown") }
        let s = PlanDashboard.derive(cards: many, activeNow: [], scope: .fleet)
        XCTAssertEqual(tile(s, .inNow)?.value, PlanDashboard.n(1350))
        XCTAssertNotEqual(tile(s, .inNow)?.value, "1350")
    }

    func testDeadlineTilesLeadTheWrappingGrid() {
        let summary = PlanDashboard.derive(cards: [], activeNow: [], scope: .fleet)
        XCTAssertEqual(Array(summary.tiles.prefix(3).map(\.id)), [.inNow, .atRisk, .late],
                       "Both deadline tiles must lead the first row.")
        let leading = DashTileGrid<EmptyView>.columnCount(width: 1160 - 318, count: summary.tiles.count)
        XCTAssertGreaterThanOrEqual(leading, 3, "The leading tiles share the first row after a 318-point sidebar.")
    }

    // Mission m-8ec4342f: one adapter maps a Plan tile to the shared model.
    func testAdapterMapsToneQuietAndHelp() {
        func t(_ tone: PlanDashboard.Tone, quiet: Bool = false, support: String = "s") -> PlanDashboard.Tile {
            PlanDashboard.Tile(id: .atRisk, label: "At risk", value: "3", support: support, help: "why",
                               systemImage: "flag", tone: tone, quiet: quiet)
        }
        XCTAssertEqual(PlanDashboard.overviewTile(t(.warn)).tone, .needsYou)
        XCTAssertEqual(PlanDashboard.overviewTile(t(.bad)).tone, .failed)
        XCTAssertEqual(PlanDashboard.overviewTile(t(.good)).tone, .good)
        XCTAssertEqual(PlanDashboard.overviewTile(t(.neutral)).tone, .neutral)
        let q = PlanDashboard.overviewTile(t(.bad, quiet: true))
        XCTAssertTrue(q.unknown, "quiet dims the value through the shared card")
        XCTAssertEqual(q.tone, .neutral, "a quiet tile never carries a warning tone")
        let o = PlanDashboard.overviewTile(t(.warn))
        XCTAssertEqual(o.id, "atRisk")
        XCTAssertEqual(o.detail, "s")
        XCTAssertEqual(o.help, "why")
        XCTAssertEqual(o.systemImage, "flag")
        XCTAssertNil(PlanDashboard.overviewTile(t(.warn, support: "")).detail)
    }

    // Mission m-3dcd3ddc: At risk and Late come from PlanDeadline, count the
    // inherited Campaign deadline, and filter the document the same way.
    func testDeadlineTilesCountAtRiskAndLate() {
        let now = PlanDeadline.timestamp("2026-11-19T12:00:00Z")!
        func m(_ id: String, _ index: Int, due: String? = nil, campaignDue: String? = nil) -> CommandemRoadmapBoard.Mission {
            CommandemRoadmapBoard.Mission(project: "P", workingDir: "", missionID: id, index: index, title: id,
                                          status: "now", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil,
                                          due: due, campaign: campaignDue == nil ? nil : "C", campaignDue: campaignDue)
        }
        let cards = [m("m-late", 1, due: "2026-11-01"), m("m-late2", 2, campaignDue: "2026-11-10"),
                     m("m-risk", 3, due: "2026-11-21"), m("m-later", 4, due: "2027-01-01"), m("m-none", 5)]
        let s = PlanDashboard.derive(cards: cards, activeNow: [], scope: .project("P"), now: now)
        XCTAssertEqual(s.tiles.map(\.id), PlanDashboard.Bucket.allCases)
        XCTAssertEqual(tile(s, .late)?.value, "2")
        XCTAssertEqual(tile(s, .atRisk)?.value, "1")
        XCTAssertEqual(tile(s, .late)?.tone, .bad)
        XCTAssertEqual(cards.filter { PlanDashboard.matches(.tile(.late), $0, now: now) }.map(\.missionID), ["m-late", "m-late2"])
        XCTAssertEqual(cards.filter { PlanDashboard.matches(.tile(.atRisk), $0, now: now) }.map(\.missionID), ["m-risk"])
    }
}

