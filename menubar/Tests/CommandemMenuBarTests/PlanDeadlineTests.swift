import XCTest
@testable import CommandemMenuBar

/// Mission m-3dcd3ddc: deadline states on their boundaries, deadline
/// inheritance, and the rule that only trust_state "verified" counts as
/// checked. All dates run in UTC so the boundaries are exact.
final class PlanDeadlineTests: XCTestCase {
    func testBridgeUsesSharedDeadlineCases() throws {
        struct Case: Decodable {
            let due, now, completion, state: String
            let finished: Bool
        }
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        let fixture = root.appendingPathComponent("contract/plan-deadline-cases.json")
        let cases = try JSONDecoder().decode([Case].self, from: Data(contentsOf: fixture))
        XCTAssertFalse(cases.isEmpty)
        for c in cases {
            let facts = PlanDeadline.Facts(deadline: c.due, landed: c.finished,
                                          landedAt: PlanDeadline.timestamp(c.completion),
                                          checked: c.finished, checkedAt: nil)
            XCTAssertEqual(PlanDeadline.state(facts, now: at(c.now), calendar: utc).rawValue,
                           c.state, "Due \(c.due), observed \(c.now)")
        }
    }

    private var utc: Calendar {
        var c = Calendar(identifier: .gregorian)
        c.timeZone = TimeZone(secondsFromGMT: 0)!
        return c
    }

    private func at(_ raw: String) -> Date { PlanDeadline.timestamp(raw)! }

    private func mission(due: String? = nil, campaign: String? = nil, campaignDue: String? = nil,
                         step: MissionStepJSON? = nil, status: String = "now",
                         project: String = "P", index: Int = 1) -> CommandemRoadmapBoard.Mission {
        CommandemRoadmapBoard.Mission(
            project: project, workingDir: "/tmp/p", missionID: "m-0000000\(index)", index: index,
            title: "M\(index)", status: status, note: nil, issue: nil, tasksDone: nil, tasksTotal: nil,
            due: due, step: step, campaign: campaign, campaignDue: campaignDue)
    }

    private func landedVerified(landedAt: String = "2026-11-18T12:00:00Z",
                                checkedAt: String? = "2026-11-19T12:00:00Z") -> MissionStepJSON {
        MissionStepJSON(step: "land", step_index: 3, trust: "verified", trust_state: "verified",
                        landed_sha: "abc1234", landed_at: landedAt, checked_at: checkedAt)
    }

    // MARK: Inheritance

    func testEffectiveDueIsOwnThenCampaign() {
        XCTAssertEqual(PlanDeadline.effectiveDue(own: "2026-11-20", campaign: "2026-12-01"), "2026-11-20")
        XCTAssertEqual(PlanDeadline.effectiveDue(own: nil, campaign: "2026-12-01"), "2026-12-01")
        XCTAssertEqual(PlanDeadline.effectiveDue(own: "  ", campaign: "2026-12-01"), "2026-12-01")
        XCTAssertNil(PlanDeadline.effectiveDue(own: nil, campaign: ""))
        XCTAssertEqual(PlanDeadline.effectiveDue(mission(campaign: "Launch", campaignDue: "2026-12-01")), "2026-12-01")
        XCTAssertEqual(PlanDeadline.effectiveDue(mission(due: "2026-11-25", campaignDue: "2026-12-01")), "2026-11-25")
    }

    func testBoardCardDecodesCampaignDueAndStepTimes() throws {
        let json = #"""
        {"project":"P","working_dir":"/tmp/p","index":1,"title":"T","status":"now",
         "campaign":"Launch","campaign_due":"2026-12-01",
         "step":{"step":"land","step_index":3,"trust":"verified","source":"gate","why":"w",
                 "trust_state":"verified","landed_sha":"abc","landed_at":"2026-11-18T15:04:05Z",
                 "checked_at":"2026-11-19T01:02:03Z"}}
        """#
        let m = try JSONDecoder().decode(CommandemRoadmapBoard.Mission.self, from: Data(json.utf8))
        XCTAssertEqual(m.campaign, "Launch")
        XCTAssertEqual(m.campaignDue, "2026-12-01")
        XCTAssertEqual(m.step?.landed_at, "2026-11-18T15:04:05Z")
        XCTAssertEqual(m.step?.checked_at, "2026-11-19T01:02:03Z")
        XCTAssertEqual(PlanDeadline.effectiveDue(m), "2026-12-01")
    }

    // MARK: States on their boundaries

    func testNoDeadlineIsExcluded() {
        let s = PlanDeadline.state(mission(step: landedVerified()), now: at("2026-11-19T00:00:00Z"), calendar: utc)
        XCTAssertEqual(s, .noDeadline)
        let counts = PlanDeadline.counts([mission(), mission(index: 2)], now: at("2026-11-19T00:00:00Z"), calendar: utc)
        XCTAssertEqual(counts, PlanDeadline.Counts())
    }

    func testInvalidDeadlineIsNoDeadline() {
        XCTAssertEqual(PlanDeadline.state(mission(due: "2026-02-30"), now: at("2026-11-19T00:00:00Z"), calendar: utc), .noDeadline)
    }

    func testAtRiskWindowBoundary() {
        // Due 2026-11-22 ends 2026-11-23T00:00Z; the 3-day window opens at 2026-11-20T00:00Z.
        let m = mission(due: "2026-11-22")
        XCTAssertEqual(PlanDeadline.state(m, now: at("2026-11-19T23:59:59Z"), calendar: utc), .upcoming)
        XCTAssertEqual(PlanDeadline.state(m, now: at("2026-11-20T00:00:00Z"), calendar: utc), .atRisk)
        XCTAssertEqual(PlanDeadline.state(m, now: at("2026-11-22T23:59:59Z"), calendar: utc), .atRisk)
        XCTAssertEqual(PlanDeadline.state(m, now: at("2026-11-23T00:00:00Z"), calendar: utc), .late)
        // N is a parameter.
        XCTAssertEqual(PlanDeadline.state(m, now: at("2026-11-20T00:00:00Z"), riskDays: 1, calendar: utc), .upcoming)
    }

    func testLandedButNotCheckedIsStillAtRiskThenLate() {
        let claimed = MissionStepJSON(step: "land", step_index: 3, trust: "unverified", trust_state: "claimed",
                                      landed_sha: "abc", landed_at: "2026-11-18T00:00:00Z")
        let m = mission(due: "2026-11-20", step: claimed)
        XCTAssertEqual(PlanDeadline.state(m, now: at("2026-11-19T00:00:00Z"), calendar: utc), .atRisk)
        XCTAssertEqual(PlanDeadline.state(m, now: at("2026-11-21T00:00:00Z"), calendar: utc), .late)
    }

    func testOnlyTrustStateVerifiedCountsAsChecked() {
        // The coarse trust word says verified but trust_state does not: not checked.
        let coarse = MissionStepJSON(step: "done", step_index: 4, trust: "verified", trust_state: "check_passed_unproven",
                                     landed_sha: "abc", landed_at: "2026-11-10T00:00:00Z", checked_at: "2026-11-10T00:00:00Z")
        XCTAssertEqual(PlanDeadline.state(mission(due: "2026-11-15", step: coarse, status: "done"),
                                          now: at("2026-11-19T00:00:00Z"), calendar: utc), .late)
        // An older CLI: no trust_state at all is never verified.
        let old = MissionStepJSON(step: "done", step_index: 4, trust: "verified", landed_sha: "abc")
        XCTAssertEqual(PlanDeadline.state(mission(due: "2026-11-15", step: old, status: "done"),
                                          now: at("2026-11-19T00:00:00Z"), calendar: utc), .late)
        // A done status without evidence is not landed or checked.
        XCTAssertEqual(PlanDeadline.state(mission(due: "2026-11-15", status: "done"),
                                          now: at("2026-11-19T00:00:00Z"), calendar: utc), .late)
    }

    func testOnTrackAndDoneLateBoundary() {
        // Due 2026-11-19 ends 2026-11-20T00:00Z.
        let onTime = mission(due: "2026-11-19", step: landedVerified(checkedAt: "2026-11-19T23:59:59Z"))
        XCTAssertEqual(PlanDeadline.state(onTime, now: at("2026-12-01T00:00:00Z"), calendar: utc), .onTrack)
        let lateCheck = mission(due: "2026-11-19", step: landedVerified(checkedAt: "2026-11-20T00:00:00Z"))
        XCTAssertEqual(PlanDeadline.state(lateCheck, now: at("2026-12-01T00:00:00Z"), calendar: utc), .doneLate)
        let lateLand = mission(due: "2026-11-17", step: landedVerified(landedAt: "2026-11-18T00:00:00Z", checkedAt: nil))
        XCTAssertEqual(PlanDeadline.state(lateLand, now: at("2026-12-01T00:00:00Z"), calendar: utc), .doneLate)
        // Finished early is on track even inside the risk window.
        XCTAssertEqual(PlanDeadline.state(onTime, now: at("2026-11-18T00:00:00Z"), calendar: utc), .onTrack)
        // A verified check with no recorded time is not held against the work.
        let untimed = mission(due: "2026-11-19", step: landedVerified(landedAt: "2026-11-10T00:00:00Z", checkedAt: nil))
        XCTAssertEqual(PlanDeadline.state(untimed, now: at("2026-12-01T00:00:00Z"), calendar: utc), .onTrack)
    }

    func testInheritedCampaignDeadlineDrivesState() {
        let m = mission(campaign: "Launch", campaignDue: "2026-11-10")
        XCTAssertEqual(PlanDeadline.state(m, now: at("2026-11-19T00:00:00Z"), calendar: utc), .late)
        // The Mission's own due wins over the Campaign's.
        let own = mission(due: "2026-12-30", campaign: "Launch", campaignDue: "2026-11-10")
        XCTAssertEqual(PlanDeadline.state(own, now: at("2026-11-19T00:00:00Z"), calendar: utc), .upcoming)
    }

    func testCountsForPlanStrip() {
        let now = at("2026-11-19T12:00:00Z")
        let cards = [
            mission(due: "2026-11-01", index: 1),                                  // late
            mission(campaign: "C", campaignDue: "2026-11-10", index: 2),           // late (inherited)
            mission(due: "2026-11-20", index: 3),                                  // at risk
            mission(due: "2026-12-30", index: 4),                                  // upcoming
            mission(due: "2026-11-25", step: landedVerified(), index: 5),          // on track
            mission(index: 6),                                                     // excluded
        ]
        let c = PlanDeadline.counts(cards, now: now, calendar: utc)
        XCTAssertEqual(c.late, 2)
        XCTAssertEqual(c.atRisk, 1)
        XCTAssertEqual(c.upcoming, 1)
        XCTAssertEqual(c.onTrack, 1)
        XCTAssertEqual(c.withDeadline, 5)
    }

    func testCampaignFactsNeedEveryMemberLandedAndChecked() {
        let campaign = CommandemRoadmapBoard.Campaign(project: "P", workingDir: "/tmp/p", index: 1, title: "Launch",
                                                      status: "now", why: nil, due: "2026-11-25",
                                                      missionsDone: nil, missionsTotal: nil)
        let a = mission(campaign: "Launch", step: landedVerified(checkedAt: "2026-11-19T00:00:00Z"), index: 1)
        let b = mission(campaign: "Launch", index: 2)
        let other = mission(campaign: "Launch", step: landedVerified(), project: "Q", index: 3)
        let now = at("2026-11-23T00:00:00Z")
        XCTAssertEqual(PlanDeadline.state(PlanDeadline.campaignFacts(campaign, missions: [a, b, other]), now: now, calendar: utc), .atRisk)
        let b2 = mission(campaign: "Launch", step: landedVerified(checkedAt: "2026-11-24T00:00:00Z"), index: 2)
        let done = PlanDeadline.campaignFacts(campaign, missions: [a, b2])
        XCTAssertEqual(done.checkedAt, at("2026-11-24T00:00:00Z"))
        XCTAssertEqual(PlanDeadline.state(done, now: now, calendar: utc), .onTrack)
        XCTAssertEqual(PlanDeadline.state(PlanDeadline.campaignFacts(campaign, missions: []), now: now, calendar: utc), .atRisk)
    }
}
