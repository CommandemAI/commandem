import XCTest
@testable import CommandemMenuBar

/// The campaign detail view's load-bearing logic is the ASSOCIATION (which
/// missions belong to this campaign) and the GROUPING (which are done). Both can
/// be silently wrong and still render something plausible, so they are pinned.
final class CampaignDetailTests: XCTestCase {

    private func mission(_ t: String, _ status: String, campaign: String?,
                       tasks: [RoadmapTask]? = nil) -> RoadmapMission {
        RoadmapMission(title: t, status: status, note: nil, campaign: campaign,
                     tasks: tasks, due: nil, comments: nil)
    }
    private let m = RoadmapCampaign(title: "Ship v1", why: "the goal",
                                     status: "now", due: "2026-10-01",
                                     missions_done: 99, missions_total: 99)

    func testAssociatesOnlyMissionsAlignedToThisCampaign() {
        let missions = [
            mission("a", "now",  campaign: "Ship v1"),
            mission("b", "done", campaign: "Ship v1"),
            mission("c", "now",  campaign: "Other"),
            mission("d", "next", campaign: nil),
        ]
        let g = RoadmapView.campaignMissions(m, missions)
        XCTAssertEqual(g.now, [0])
        XCTAssertEqual(g.done, [1])
        XCTAssertTrue(g.next.isEmpty, "unaligned mission leaked in")
        XCTAssertTrue(g.other.isEmpty)
    }

    func testGroupsEveryStatusIncludingUnknownOnes() {
        let missions = [
            mission("a", "now", campaign: "Ship v1"),
            mission("b", "next", campaign: "Ship v1"),
            mission("c", "later", campaign: "Ship v1"),
            mission("d", "blocked", campaign: "Ship v1"),
            mission("e", "done", campaign: "Ship v1"),
        ]
        let g = RoadmapView.campaignMissions(m, missions)
        XCTAssertEqual(g.now, [0]); XCTAssertEqual(g.next, [1])
        XCTAssertEqual(g.other, [2, 3], "unknown statuses must fall into LATER, not vanish")
        XCTAssertEqual(g.done, [4])
    }

    /// Progress is computed from the ACTUAL aligned missions, never the stored
    /// missions_done/missions_total counters -- those drift, the mission list cannot.
    /// The fixture's campaign claims 99/99 while only 1 of 2 missions is done.
    func testProgressIgnoresStaleStoredCounters() {
        let missions = [mission("a", "now", campaign: "Ship v1"),
                      mission("b", "done", campaign: "Ship v1")]
        let doc = RoadmapView.campaignDetailDoc(m, index: 0, missions: missions).string
        XCTAssertTrue(doc.contains("1/2 missions complete"), "used stale counters: \(doc)")
        XCTAssertFalse(doc.contains("99"), "stale stored counter leaked into the view")
    }

    func testEmptyCampaignExplainsItselfInsteadOfRenderingBlank() {
        let doc = RoadmapView.campaignDetailDoc(m, index: 2, missions: []).string
        XCTAssertTrue(doc.contains("No missions are aligned"), doc)
        XCTAssertTrue(doc.contains("C3"), "campaign number should be 1-based: \(doc)")
    }

    /// The "a lot more detail" the request asked for: task progress + the
    /// completed section must actually appear.
    func testShowsTaskProgressAndACompletedSection() {
        let missions = [
            mission("build it", "now", campaign: "Ship v1",
                  tasks: [RoadmapTask(title: "t1", state: "done"),
                          RoadmapTask(title: "t2", state: "todo")]),
            mission("shipped thing", "done", campaign: "Ship v1"),
        ]
        let doc = RoadmapView.campaignDetailDoc(m, index: 0, missions: missions).string
        XCTAssertTrue(doc.contains("1/2 tasks"), "task progress missing: \(doc)")
        XCTAssertTrue(doc.contains("COMPLETED"), "completed section missing: \(doc)")
        XCTAssertTrue(doc.contains("shipped thing"))
        XCTAssertTrue(doc.contains("the goal"), "campaign why missing")
    }

    /// Legacy Campaign roadmap history. Native local comments have their own
    /// durable thread and must not be conflated with these manifest entries.
    /// Until
    /// 2026-09-07 a campaign had only `why` -- one definition-of-done string,
    /// not a thread -- while every mission under it could be annotated.
    func testCampaignCommentThreadRendersInFull() {
        let m = RoadmapCampaign(title: "Ship v1", why: "the goal", status: "now",
                                 due: nil, missions_done: nil, missions_total: nil,
                                 comments: [RoadmapComment(text: "scope cut to F&F", at: "2026-09-07"),
                                            RoadmapComment(text: "second thought", at: nil)])
        let doc = RoadmapView.campaignDetailDoc(m, index: 0, missions: []).string
        XCTAssertTrue(doc.contains("ROADMAP HISTORY  (2)"), doc)
        XCTAssertTrue(doc.contains("scope cut to F&F"))
        XCTAssertTrue(doc.contains("second thought"), "thread truncated: \(doc)")
    }

    /// A causal-design comment ("Trigger: ... Evidence: ... Mechanism: ...")
    /// used to render as one undifferentiated paragraph -- unreadable at the
    /// lengths these write-ups actually reach. Each recognized label now
    /// starts its own line; the full text must still be present in substance
    /// (nothing dropped, just reflowed).
    func testCausalCommentRendersAsLabeledSections() {
        let m = RoadmapCampaign(title: "Ship v1", why: "the goal", status: "now",
                                 due: nil, missions_done: nil, missions_total: nil,
                                 comments: [RoadmapComment(
                                    text: "Trigger: the thing broke. Evidence: the log shows it. Mechanism: a race.",
                                    at: "2026-09-23")])
        let doc = RoadmapView.campaignDetailDoc(m, index: 0, missions: []).string
        XCTAssertTrue(doc.contains("Trigger"), doc)
        XCTAssertTrue(doc.contains("the thing broke."), doc)
        XCTAssertTrue(doc.contains("Evidence"), doc)
        XCTAssertTrue(doc.contains("the log shows it."), doc)
        XCTAssertTrue(doc.contains("Mechanism"), doc)
        XCTAssertTrue(doc.contains("a race."), doc)
        // The label must lead its OWN line, not sit inline with the label
        // before it -- otherwise this "list" is the same wall of text with
        // extra bold words in it.
        XCTAssertFalse(doc.contains("broke. Evidence"), "labels must break onto their own line: \(doc)")
    }

    /// A plain short comment (the common case) has no causal labels and must
    /// render completely unchanged -- the splitter is additive, not a rewrite
    /// of ordinary text.
    func testPlainCommentIsUnaffectedByCausalSplitting() {
        let sections = RoadmapView.causalSections("scope cut to F&F")
        XCTAssertEqual(sections.count, 1)
        XCTAssertNil(sections[0].label)
        XCTAssertEqual(sections[0].body, "scope cut to F&F")
    }

    /// A campaign with no thread must not grow an empty section.
    func testNoCommentSectionWhenThreadIsEmpty() {
        let m = RoadmapCampaign(title: "Bare", why: nil, status: nil, due: nil,
                                 missions_done: nil, missions_total: nil, comments: nil)
        XCTAssertFalse(RoadmapView.campaignDetailDoc(m, index: 0, missions: []).string
            .contains("ROADMAP HISTORY"))
    }

    /// The decode is ADDITIVE: JSON written before the field must still parse.
    func testDecodesCampaignJSONWithoutTheCommentsField() throws {
        let json = #"{"title":"Old","why":"w","status":"now"}"#
        let m = try JSONDecoder().decode(RoadmapCampaign.self, from: Data(json.utf8))
        XCTAssertEqual(m.title, "Old")
        XCTAssertNil(m.comments)
    }
}
