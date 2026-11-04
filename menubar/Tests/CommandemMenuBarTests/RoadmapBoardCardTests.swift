import XCTest
import SwiftUI
@testable import CommandemMenuBar

/// Board-card formatting contracts. A card is ~200pt wide, so every chip on it
/// is a width negotiation that SwiftUI resolves badly when left free: the first
/// beautification pass shipped a project name wrapped character-by-character
/// ("com-man-dem") and a due date broken across three lines. The layout fix
/// (chips on their own row, fixedSize, a compact date) is pinned here on the
/// one piece that is pure: the date shortener.
final class RoadmapBoardCardTests: XCTestCase {
    func testPlanSnapshotDecodesJoinedPlanningSources() throws {
        let json = #"""
        {
          "schema_version": 1,
          "generated_at": "2026-09-21T12:00:00Z",
          "week": "2026-W39",
          "missions": [{"project":"Commandem","working_dir":"/tmp/c","id":"m-12abcdef","index":521,"title":"Plan","status":"now","tasks_done":1,"tasks_total":7,"priority":1,"estimate":"M","planned_start":"2026-09-25","planned_end":"2026-10-02","depends_on":["Core@m-12345678"],"dependency_issues":["missing dependency: Core@m-12345678"],"local_comment_count":4}],
          "campaigns": [{"project":"Commandem","working_dir":"/tmp/c","id":"c-12abcdef","index":1,"title":"Ship","status":"now","local_comment_count":2}],
          "committed": [{"ref":"Commandem#521","project":"Commandem","mission":521,"title":"Plan","status":"now"}],
          "needs_you": [{"kind":"approval","project":"Commandem"}],
          "usage": {"schema_version":1,"rows":[{"provider":"codex","account":"work","kind":"subscription","window":"5h","used_pct":86,"amount_usd":null,"resets_at":"2026-09-25T18:00:00Z","freshness":12,"source":"quota RPC"}]},
          "resource_capacity": [{"id":"local:host","kind":"local","name":"This Mac","state":"busy","detail":"12 cores · memory 91%","used_pct":91,"source":"host pressure"}],
          "source_ms": {"roadmaps":12,"usage":20},
          "source_errors": {"inbox":"offline"}
        }
        """#.data(using: .utf8)!
        let got = try XCTUnwrap(CommandemRoadmapBoard.decodePlanSnapshot(json))
        XCTAssertEqual(got.missions.first?.id, "Commandem\tm-12abcdef")
        XCTAssertEqual(got.missions.first?.ref, "Commandem@m-12abcdef")
        XCTAssertEqual(got.missions.first?.priority, 1)
        XCTAssertEqual(got.missions.first?.estimate, "M")
        XCTAssertEqual(got.missions.first?.plannedStart, "2026-09-25")
        XCTAssertEqual(got.missions.first?.plannedEnd, "2026-10-02")
        XCTAssertEqual(got.missions.first?.dependsOn, ["Core@m-12345678"])
        XCTAssertEqual(got.missions.first?.dependencyIssues, ["missing dependency: Core@m-12345678"])
        XCTAssertEqual(got.missions.first?.localCommentCount, 4)
        XCTAssertEqual(got.campaigns.first?.title, "Ship")
        XCTAssertEqual(got.campaigns.first?.campaignID, "c-12abcdef")
        XCTAssertEqual(got.campaigns.first?.localCommentCount, 2)
        XCTAssertEqual(got.committed.first?.ref, "Commandem#521")
        XCTAssertEqual(got.needsYouCount, 1)
        XCTAssertEqual(got.capacity.first?.id, "codex:work:subscription:5h")
        XCTAssertEqual(got.capacity.first?.usedPct, 86)
        XCTAssertEqual(got.resourceCapacity.first?.id, "local:host")
        XCTAssertEqual(got.resourceCapacity.first?.state, "busy")
        XCTAssertEqual(got.resourceCapacity.first?.usedPct, 91)
        XCTAssertEqual(got.sourceMS["roadmaps"], 12)
        XCTAssertEqual(got.sourceErrors["inbox"], "offline")
    }

    /// Trigger: a live-snapshots run against the real registry's `roadmap
    /// --board --json` (2.86MB, 1481 missions) failed to decode ANY mission,
    /// because Go's `omitempty` drops `depends_on`/`dependency_issues` for
    /// the 1424/1481 missions with no dependencies -- and Mission relied on
    /// the compiler-synthesized Decodable init, which (empirically, in this
    /// toolchain) treats a defaulted non-Optional property covered by an
    /// explicit CodingKeys case as REQUIRED, not decodeIfPresent-with-
    /// default. This fixture reproduces the real shape: the first mission
    /// omits both keys entirely, exactly like production output.
    func testMissionDecodesWhenDependsOnAndDependencyIssuesAreOmitted() throws {
        let json = #"""
        {"missions": [{"project":"Commandem","working_dir":"/tmp/c","index":1,"title":"No deps","status":"now","note":"n","gate_readiness":"missing"}], "campaigns": []}
        """#.data(using: .utf8)!
        let got = try XCTUnwrap(CommandemRoadmapBoard.decodeSnapshotForTest(json))
        let mission = try XCTUnwrap(got.missions.first)
        XCTAssertEqual(mission.dependsOn, [])
        XCTAssertEqual(mission.dependencyIssues, [])
        XCTAssertEqual(mission.title, "No deps")
    }

    func testCommentTargetsRouteProjectCampaignAndMissionToStableLocalThreads() throws {
        let mission = CommandemRoadmapBoard.Mission(
            project: "Commandem", workingDir: "/tmp/c", missionID: "m-12abcdef",
            index: 521, title: "Plan", status: "now", note: nil, issue: nil,
            tasksDone: nil, tasksTotal: nil, due: nil)
        let campaign = CommandemRoadmapBoard.Campaign(
            project: "Commandem", workingDir: "/tmp/c", campaignID: "c-12abcdef",
            index: 1, title: "Ship", status: "now", why: nil, due: nil,
            missionsDone: nil, missionsTotal: nil)
        let campaignHit = try XCTUnwrap(CommandemRoadmapBoard.search(
            cards: [mission], campaigns: [campaign], query: "Ship").first)

        XCTAssertEqual(LocalCommentTarget.project("Commandem").targetArguments, [])
        XCTAssertEqual(try XCTUnwrap(LocalCommentTarget.mission(mission)).targetArguments,
                       ["--mission-id", "m-12abcdef"])
        XCTAssertEqual(try XCTUnwrap(LocalCommentTarget.campaign(campaign)).targetArguments,
                       ["--campaign-id", "c-12abcdef"])
        XCTAssertEqual(try XCTUnwrap(LocalCommentTarget.searchHit(campaignHit)).targetArguments,
                       ["--campaign-id", "c-12abcdef"])
    }

    func testCommentCountLoadsIncludeCampaignOnlyProjects() {
        let mission = CommandemRoadmapBoard.Mission(
            project: "Alpha", workingDir: "/tmp/Alpha", missionID: "m-11111111",
            index: 1, title: "Mission", status: "now", note: nil, issue: nil,
            tasksDone: nil, tasksTotal: nil, due: nil)
        let campaign = CommandemRoadmapBoard.Campaign(
            project: "CampaignOnly", workingDir: "/tmp/CampaignOnly",
            campaignID: "c-22222222", index: 1, title: "Campaign", status: "next",
            why: nil, due: nil, missionsDone: 0, missionsTotal: 0)

        XCTAssertEqual(
            CommandemRoadmapBoard.commentProjects(missions: [mission], campaigns: [campaign]),
            Set(["Alpha", "CampaignOnly"]))
    }

    func testHomeRowEqualityIncludesVisibleCommentCount() {
        let base = HomeRoadmapSummaryRow(
            title: "Plan", project: "Commandem", missionID: "m-12abcdef", index: 521,
            accent: .orange, commentCount: 2, onBoard: {}, onComment: {})
        let same = HomeRoadmapSummaryRow(
            title: "Plan", project: "Commandem", missionID: "m-12abcdef", index: 521,
            accent: .orange, commentCount: 2, onBoard: {}, onComment: {})
        let changed = HomeRoadmapSummaryRow(
            title: "Plan", project: "Commandem", missionID: "m-12abcdef", index: 521,
            accent: .orange, commentCount: 3, onBoard: {}, onComment: {})

        XCTAssertEqual(base, same)
        XCTAssertNotEqual(base, changed)
    }

    func testOptimisticStatusProjectionChangesOnlyTheExactMission() {
        let original = [
            card("Commandem", 522, "Plan", status: "now"),
            card("Other", 522, "Same index", status: "next"),
        ]
        let changed = CommandemRoadmapBoard.replacingStatus(
            in: original, id: "Commandem\t522", with: "done")

        XCTAssertEqual(changed.map(\.status), ["done", "next"])
        XCTAssertEqual(original.map(\.status), ["now", "next"],
                       "the prior snapshot remains available for rollback")
    }

    func testOptimisticStatusProjectionPreservesDurableIdentity() {
        let original = CommandemRoadmapBoard.Mission(
            project: "Commandem", workingDir: "/tmp/Commandem", missionID: "m-12abcdef",
            index: 522, title: "Plan", status: "now", note: nil, issue: nil,
            tasksDone: nil, tasksTotal: nil, due: nil)

        let changed = CommandemRoadmapBoard.replacingStatus(
            in: [original], id: original.id, with: "done")

        XCTAssertEqual(changed.first?.missionID, "m-12abcdef")
        XCTAssertEqual(changed.first?.ref, "Commandem@m-12abcdef")
        XCTAssertEqual(changed.first?.status, "done")
    }

    func testOptimisticWeekProjectionAddsAndRemovesCanonicalReference() {
        let original: Set<String> = ["Commandem#522", "Other#1"]
        let removed = CommandemRoadmapBoard.replacingCommitment(
            in: original, ref: "Commandem#522", committed: false)
        let restored = CommandemRoadmapBoard.replacingCommitment(
            in: removed, ref: "Commandem#522", committed: true)

        XCTAssertEqual(removed, ["Other#1"])
        XCTAssertEqual(restored, original)
    }

    func testDependencyProjectionBuildsNeedsBlocksAndActiveBlockers() throws {
        let foundation = CommandemRoadmapBoard.Mission(
            project: "Core", workingDir: "/tmp/Core", missionID: "m-11111111",
            index: 1, title: "Foundation", status: "done", note: nil, issue: nil,
            tasksDone: nil, tasksTotal: nil, due: nil)
        let api = CommandemRoadmapBoard.Mission(
            project: "API", workingDir: "/tmp/API", missionID: "m-22222222",
            index: 2, title: "API", status: "now", note: nil, issue: nil,
            tasksDone: nil, tasksTotal: nil, due: nil,
            dependsOn: [foundation.ref])
        let release = CommandemRoadmapBoard.Mission(
            project: "App", workingDir: "/tmp/App", missionID: "m-33333333",
            index: 3, title: "Release", status: "next", note: nil, issue: nil,
            tasksDone: nil, tasksTotal: nil, due: nil,
            dependsOn: [foundation.ref, api.ref])

        let nodes = CommandemRoadmapBoard.dependencyNodes([release, api, foundation])
        let releaseNode = try XCTUnwrap(nodes.first { $0.mission.id == release.id })
        let foundationNode = try XCTUnwrap(nodes.first { $0.mission.id == foundation.id })

        XCTAssertEqual(releaseNode.prerequisites.map(\.title), ["API", "Foundation"])
        XCTAssertEqual(releaseNode.blockedBy.map(\.title), ["API"])
        XCTAssertTrue(releaseNode.isBlocked)
        XCTAssertEqual(foundationNode.dependents.map(\.title), ["API", "Release"])
        XCTAssertTrue(foundationNode.isConnected)
    }

    func testDependencyProjectionRetainsMissingAndCycleEvidence() throws {
        let mission = CommandemRoadmapBoard.Mission(
            project: "App", workingDir: "/tmp/App", missionID: "m-33333333",
            index: 3, title: "Release", status: "next", note: nil, issue: nil,
            tasksDone: nil, tasksTotal: nil, due: nil,
            dependsOn: ["Missing@m-deadbeef"],
            dependencyIssues: ["dependency cycle: App@m-33333333 -> API@m-22222222"])

        let node = try XCTUnwrap(CommandemRoadmapBoard.dependencyNodes([mission]).first)
        XCTAssertEqual(node.unresolved, ["Missing@m-deadbeef"])
        XCTAssertEqual(node.issues, ["dependency cycle: App@m-33333333 -> API@m-22222222"])
        XCTAssertTrue(node.isBlocked)
        XCTAssertTrue(node.isConnected)
    }

    func testTimelineUsesPlannedRangesAndKeepsEstimatedWorkUnscheduled() throws {
        let ranged = CommandemRoadmapBoard.Mission(
            project: "App", workingDir: "/tmp/App", index: 1, title: "Ranged",
            status: "now", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil,
            due: "2026-10-09", estimate: "M",
            plannedStart: "2026-10-01", plannedEnd: "2026-10-05")
        let dueOnly = CommandemRoadmapBoard.Mission(
            project: "App", workingDir: "/tmp/App", index: 2, title: "Due marker",
            status: "next", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil,
            due: "2026-10-08")
        let estimated = CommandemRoadmapBoard.Mission(
            project: "Core", workingDir: "/tmp/Core", index: 3, title: "Estimated",
            status: "next", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil,
            due: nil, priority: 1, estimate: "L")

        let timeline = CommandemRoadmapBoard.timelineSnapshot([estimated, dueOnly, ranged])

        XCTAssertEqual(timeline.scheduled.map(\.mission.title), ["Ranged", "Due marker"])
        XCTAssertEqual(timeline.unscheduled.map(\.title), ["Estimated"])
        XCTAssertEqual(timeline.scheduled.first?.start, timeline.start)
        XCTAssertEqual(timeline.scheduled.last?.end, timeline.end)
        XCTAssertTrue(timeline.invalidRanges.isEmpty)
    }

    func testTimelineRetainsMalformedAndReversedRangesAsInvalid() {
        let malformed = CommandemRoadmapBoard.Mission(
            project: "App", workingDir: "/tmp/App", index: 1, title: "Malformed",
            status: "now", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil,
            due: nil, plannedStart: "2026-02-31", plannedEnd: "2026-03-02")
        let reversed = CommandemRoadmapBoard.Mission(
            project: "App", workingDir: "/tmp/App", index: 2, title: "Reversed",
            status: "now", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil,
            due: nil, plannedStart: "2026-04-03", plannedEnd: "2026-04-01")

        let timeline = CommandemRoadmapBoard.timelineSnapshot([malformed, reversed])

        XCTAssertTrue(timeline.scheduled.isEmpty)
        XCTAssertEqual(timeline.invalidRanges.map(\.title), ["Malformed", "Reversed"])
    }


    private func card(_ project: String, _ index: Int, _ title: String,
                      status: String = "done", note: String? = nil,
                      theater: String? = nil) -> CommandemRoadmapBoard.Mission {
        .init(project: project, workingDir: "/tmp/\(project)", index: index,
              title: title, status: status, note: note, issue: nil,
              tasksDone: nil, tasksTotal: nil, due: nil, theater: theater)
    }

    private func campaign(_ project: String, _ index: Int, _ title: String,
                           why: String? = nil) -> CommandemRoadmapBoard.Campaign {
        .init(project: project, workingDir: "/tmp/\(project)", index: index,
              title: title, status: "now", why: why, due: nil,
              missionsDone: 1, missionsTotal: 3)
    }

    func testBoardSearchFindsMissionAddressAndCombinesTerms() {
        let cards = [
            card("Commandem", 455, "Unified agent settings"),
            card("Commandem", 456, "Readable thinking updates"),
            card("Beacon", 455, "Unrelated mission"),
        ]

        XCTAssertEqual(CommandemRoadmapBoard.cards(cards, in: "done", matching: "Commandem #455")
            .map(\.title), ["Unified agent settings"])
        XCTAssertEqual(CommandemRoadmapBoard.cards(cards, in: "done", matching: "thinking")
            .map(\.index), [456])
    }

    func testBoardSortsNewestMissionFirstWithinEachProject() {
        let cards = [
            card("Commandem", 12, "Old"),
            card("Beacon", 8, "Beacon"),
            card("Commandem", 478, "Current"),
        ]

        XCTAssertEqual(CommandemRoadmapBoard.cards(cards, in: "done", matching: "")
            .map(\.title), ["Beacon", "Current", "Old"])
    }

    func testJumpSearchIncludesMissionsAndCampaigns() {
        let missions = [
            card("Commandem", 455, "Unified agent settings"),
            card("Beacon", 12, "Ship notifications"),
        ]
        let campaigns = [
            campaign("Commandem", 2, "Ship v1.0", why: "Reach users"),
            campaign("Beacon", 1, "Reliable alerts"),
        ]

        XCTAssertEqual(CommandemRoadmapBoard.search(
            cards: missions, campaigns: campaigns, query: "Commandem C2"),
            [.init(kind: .campaign, project: "Commandem", index: 2,
                   title: "Ship v1.0", status: "now", detail: "Reach users")])
        XCTAssertEqual(CommandemRoadmapBoard.search(
            cards: missions, campaigns: campaigns, query: "Commandem C2").first?.roadmapRef,
            TranscriptDoc.RoadmapRef(campaign: 2))
        XCTAssertEqual(CommandemRoadmapBoard.search(
            cards: missions, campaigns: campaigns, query: "#455").first?.kind, .mission)
        XCTAssertEqual(CommandemRoadmapBoard.search(
            cards: missions, campaigns: campaigns, query: "#455").first?.roadmapRef,
            TranscriptDoc.RoadmapRef(mission: 455))
        XCTAssertEqual(CommandemRoadmapBoard.search(
            cards: missions, campaigns: campaigns, query: "Reach users").first?.address, "C2")
        XCTAssertEqual(CommandemRoadmapBoard.search(
            cards: missions, campaigns: campaigns, query: "Commandem M2").first?.kind, .campaign,
            "legacy campaign addresses remain searchable")
    }

    func testExactAddressRanksFirst() {
        let missions = [
            card("A", 2, "M2 migration"),
            card("B", 2, "Other"),
        ]
        let campaigns = [campaign("Z", 2, "Launch")]

        XCTAssertEqual(CommandemRoadmapBoard.search(
            cards: missions, campaigns: campaigns, query: "C2").first?.kind, .campaign)
    }

    func testKeyboardSelectionClampsToVisibleResults() {
        XCTAssertEqual(RoadmapSearchSelection.moving(0, by: -1, count: 8), 0)
        XCTAssertEqual(RoadmapSearchSelection.moving(0, by: 1, count: 8), 1)
        XCTAssertEqual(RoadmapSearchSelection.moving(7, by: 1, count: 8), 7)
        XCTAssertEqual(RoadmapSearchSelection.moving(4, by: -1, count: 0), 0)
    }

    func testShortDueIsMonthAndDay() {
        XCTAssertEqual(shortDue("2026-08-01"), "Aug 1")
        XCTAssertEqual(shortDue("2026-12-25"), "Dec 25")
        XCTAssertEqual(shortDue("2026-01-09"), "Jan 9",
                       "a zero-padded day loses the pad -- the card has no room for it")
    }

    func testShortDueIsAlwaysShorterThanTheISOForm() {
        for m in 1...12 {
            for d in [1, 9, 10, 28] {
                let iso = String(format: "2026-%02d-%02d", m, d)
                XCTAssertLessThan(shortDue(iso).count, iso.count,
                                  "\(iso) must compress -- the chip row is width-bound")
            }
        }
    }

    func testMalformedDatePassesThroughUnchanged() {
        // The roadmap writer validates dates, but a hand-edited commandem.toml
        // can carry anything. Rendering the raw string beats rendering nothing
        // or crashing on an index.
        for bad in ["", "soon", "2026-08", "2026-13-01", "2026-08-xx", "a-b-c"] {
            XCTAssertEqual(shortDue(bad), bad, "\(bad.isEmpty ? "<empty>" : bad) round-trips")
        }
    }

    // MARK: - Theater (owner decision 5, docs/design-operation-runner.md;
    // shipped `op plan --theater`, commit 020821481). The Plan board had no
    // theater information at all before this change; these pin the decode +
    // grouping half of bringing it into the app.

    /// Mirrors testMissionDecodesWhenDependsOnAndDependencyIssuesAreOmitted's
    /// trigger: `theater` is additive/omitempty on the wire, so a mission
    /// with no Campaign (or a themeless one) must decode fine without the
    /// key present at all, not just with an explicit empty string.
    func testMissionDecodesTheaterWhenPresentAndToleratesItsAbsence() throws {
        let json = #"""
        {"missions": [
          {"project":"ClientsCo","working_dir":"/tmp/c","index":1,"title":"Ship login","status":"now","theater":"clients"},
          {"project":"ClientsCo","working_dir":"/tmp/c","index":2,"title":"No theater key","status":"now"}
        ], "campaigns": [
          {"project":"ClientsCo","working_dir":"/tmp/c","index":1,"title":"iOS App","status":"now","theater":"clients"}
        ]}
        """#.data(using: .utf8)!
        let got = try XCTUnwrap(CommandemRoadmapBoard.decodeSnapshotForTest(json))
        XCTAssertEqual(got.missions.first(where: { $0.title == "Ship login" })?.theater, "clients")
        XCTAssertNil(got.missions.first(where: { $0.title == "No theater key" })?.theater)
        XCTAssertEqual(got.campaigns.first?.theater, "clients")
    }

    func testKnownTheatersIsSortedAndExcludesUnthemedCards() {
        let cards = [
            card("App", 1, "Zebra", theater: "zzz"),
            card("App", 2, "Unthemed"),
            card("App", 3, "Alpha", theater: "aaa"),
            card("App", 4, "Dup alpha", theater: "aaa"),
        ]
        XCTAssertEqual(CommandemRoadmapBoard.knownTheaters(cards), ["aaa", "zzz"])
    }

    func testGroupedByTheaterSortsThemedAlphabeticallyWithNoTheaterLast() {
        let cards = [
            card("App", 1, "Zebra work", theater: "zzz"),
            card("App", 2, "Unthemed work"),
            card("App", 3, "Alpha work", theater: "aaa"),
            card("App", 4, "Also alpha", theater: "aaa"),
        ]
        let groups = CommandemRoadmapBoard.groupedByTheater(cards)
        XCTAssertEqual(groups.map(\.label), ["aaa", "zzz", CommandemRoadmapBoard.noTheaterLabel])
        XCTAssertEqual(groups.first(where: { $0.label == "aaa" })?.cards.count, 2)
        XCTAssertEqual(groups.first(where: { $0.label == CommandemRoadmapBoard.noTheaterLabel })?.cards.map(\.title),
                       ["Unthemed work"])
    }

    func testMixedCaseTheatersMergeLikeGo() {
        // Go case-folds theater identity (registry.KnownTheaters); Plan used
        // exact match, so "Web" and "web" split into two rail entries and a
        // filter on one hid the other's cards.
        let cards = [
            card("App", 1, "A", theater: "Web"),
            card("Api", 2, "B", theater: "web"),
            card("Api", 3, "C", theater: "WEB"),
        ]
        XCTAssertEqual(CommandemRoadmapBoard.knownTheaters(cards), ["Web"])
        let groups = CommandemRoadmapBoard.groupedByTheater(cards)
        XCTAssertEqual(groups.map(\.label), ["Web"])
        XCTAssertEqual(groups.first?.cards.count, 3)
        XCTAssertEqual(cards.filter { CommandemRoadmapBoard.sameTheater($0.theater, "web") }.count, 3)
        XCTAssertFalse(CommandemRoadmapBoard.sameTheater(nil, "web"))
    }

    func testTheaterIdentityTrimsWhitespaceLikeGo() {
        // Go trims then folds (registry/theater.go); "web " must be "web".
        let cards = [
            card("App", 1, "A", theater: "web "),
            card("Api", 2, "B", theater: " Web"),
            card("Api", 3, "C", theater: "  "),
        ]
        XCTAssertEqual(CommandemRoadmapBoard.knownTheaters(cards).count, 1)
        XCTAssertTrue(CommandemRoadmapBoard.sameTheater("web ", "Web"))
        let groups = CommandemRoadmapBoard.groupedByTheater(cards)
        XCTAssertEqual(groups.count, 2, "one themed group plus No theater for the blank one")
        XCTAssertEqual(groups.last?.label, CommandemRoadmapBoard.noTheaterLabel)
        XCTAssertEqual(groups.first?.cards.count, 2)
    }

    func testGroupedByTheaterNeverDropsACard() {
        let cards = [card("App", 1, "No theater"), card("App", 2, "Themed", theater: "x")]
        let groups = CommandemRoadmapBoard.groupedByTheater(cards)
        let total = groups.reduce(0) { $0 + $1.cards.count }
        XCTAssertEqual(total, cards.count, "every card must land in exactly one group")
    }

    func testGroupedByTheaterOmitsAnEmptyGroup() {
        // Every card themed -- "No theater" must not appear as a trailing
        // empty group just because the label exists in the enum's vocabulary.
        let groups = CommandemRoadmapBoard.groupedByTheater([card("App", 1, "Themed", theater: "x")])
        XCTAssertFalse(groups.map(\.label).contains(CommandemRoadmapBoard.noTheaterLabel))
    }
}
