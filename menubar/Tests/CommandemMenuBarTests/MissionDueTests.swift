import AppKit
import XCTest
@testable import CommandemMenuBar

/// Mission due dates, which the CLI has always accepted and the app never showed.
///
/// `roadmap --set N --due` writes registry.Mission's `due`, but RoadmapMission did
/// not decode it -- so a dated mission looked identical to an undated one, and
/// the at-risk count could read zero while work was overdue. Worth pinning
/// because the failure is SILENT in the direction that flatters you.
final class MissionDueTests: XCTestCase {

    private let today = RoadmapPulse.isoDay("2026-08-20")!

    private func mission(_ status: String, due: String?) -> RoadmapMission {
        RoadmapMission(title: "t", status: status, note: nil, campaign: nil,
                     tasks: nil, due: due)
    }

    func testTheModelDecodesDue() throws {
        let json = """
        {"title":"t","status":"now","due":"2026-09-01"}
        """.data(using: .utf8)!
        let p = try JSONDecoder().decode(RoadmapMission.self, from: json)
        XCTAssertEqual(p.due, "2026-09-01")
    }

    /// Absent `due` must decode, not throw: the CLI omits it (omitempty) for
    /// every mission without a date, which is most of them.
    func testAMissionWithoutDueStillDecodes() throws {
        let json = """
        {"title":"t","status":"now"}
        """.data(using: .utf8)!
        let p = try JSONDecoder().decode(RoadmapMission.self, from: json)
        XCTAssertNil(p.due)
    }

    func testTheChipBandsByUrgency() {
        XCTAssertEqual(RoadmapView.dueChip("2026-08-10", today: today)?.color, .systemRed,
                       "past due is red")
        XCTAssertEqual(RoadmapView.dueChip("2026-08-22", today: today)?.color, .systemOrange,
                       "within three days is a warning")
        XCTAssertEqual(RoadmapView.dueChip("2026-12-01", today: today)?.color, .tertiaryLabelColor,
                       "far out is quiet -- a chip that always shouts says nothing")
    }

    func testAnOverdueChipIsMarkedNotOnlyColoured() {
        let chip = RoadmapView.dueChip("2026-08-10", today: today)
        XCTAssertTrue(chip?.text.contains("\u{26A0}") ?? false,
                      "overdue carries a glyph too -- colour alone fails anyone who does not "
                      + "distinguish red, and fails everyone in a screenshot")
    }

    func testAMalformedDateProducesNoChipRatherThanGarbage() {
        for bad in ["", "soon", "2026-13-40", "2026-08"] {
            XCTAssertNil(RoadmapView.dueChip(bad, today: today), "\(bad) must not render")
        }
    }

    // MARK: at-risk

    func testAnOverdueMissionCountsAsAtRisk() {
        let p = RoadmapPulse.compute(missions: [mission("now", due: "2026-08-01")],
                                     campaigns: [], today: today)
        XCTAssertEqual(p.atRisk, 1, "overdue WORK must reach the strip, not just overdue goals")
        XCTAssertEqual(p.overdue.count, 1)
    }

    func testADoneMissionsDueDateIsIgnored() {
        let p = RoadmapPulse.compute(missions: [mission("done", due: "2020-01-01")],
                                     campaigns: [], today: today)
        XCTAssertEqual(p.atRisk, 0,
                       "a finished mission is never at risk, however old its date -- otherwise a "
                       + "healthy roadmap accumulates permanent false alarms")
    }

    func testTheHeadlineNamesTheOverdueMission() {
        let p = RoadmapPulse.compute(
            missions: [RoadmapMission(title: "Ship the installer", status: "now", note: nil,
                                  campaign: nil, tasks: nil, due: "2026-08-01")],
            campaigns: [], today: today)
        XCTAssertTrue(p.headline?.contains("Ship the installer") ?? false,
                      "the one sentence must point at what is late, not just count it")
    }
}
