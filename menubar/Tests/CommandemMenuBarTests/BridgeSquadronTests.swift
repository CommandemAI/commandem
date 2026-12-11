import XCTest
@testable import CommandemMenuBar

/// Unit 3 of docs/design-squadron-view.md: the Bridge's Squadrons section, the
/// fold of member runs out of Running, Stop, and the remembered confirmation.
final class BridgeSquadronTests: XCTestCase {
    private let now = BridgeFixtures.now

    private func plan(_ input: BridgeInput, _ scope: BridgeScope = .all) -> BridgePlan {
        BridgePlan.plan(input: input, scope: scope)
    }
    private func text(_ input: BridgeInput, scope: BridgeScope = .all, open: Set<String> = []) -> String {
        String(BridgeDoc.build(plan: plan(input, scope), now: now, width: 700, expandedSquadrons: open).text.characters)
    }
    /// Every place a run id can appear in a plan: section rows and squadron members.
    private func appearances(of runID: String, in p: BridgePlan) -> (running: Int, queued: Int, squadron: Int) {
        func count(_ id: BridgeSectionID) -> Int { BridgePlan.section(id, in: p)?.rows.filter { $0.id == runID }.count ?? 0 }
        let squadron = BridgePlan.section(.squadrons, in: p)?.squadrons.flatMap(\.members).filter { $0.run?.run_id == runID }.count ?? 0
        return (count(.running), count(.queued), squadron)
    }

    // MARK: a failed refresh keeps the rows and says so (Mission 1374)

    func testSeededRowsWithAFailureCarryAVisibleMarker() {
        var input = BridgeFixtures.withSquadrons([BridgeFixtures.squadronBeta])
        input.squadronsFailure = "squadron ls timed out"
        let section = BridgePlan.section(.squadrons, in: plan(input))
        XCTAssertEqual(section?.squadrons.count, 1, "the last rows stay")
        XCTAssertEqual(section?.line, "Squadrons: showing the last list (could not refresh: squadron ls timed out)")
        let shown = text(input)
        XCTAssertTrue(shown.contains("could not refresh: squadron ls timed out"), "the owner sees it")
        XCTAssertFalse(shown.contains("\u{2014}"), "no em-dash")
    }

    func testSeededEmptyListWithAFailureStillSaysSo() {
        var input = BridgeFixtures.squadronsEmpty
        input.squadronsFailure = "boom"
        XCTAssertTrue(text(input, scope: .project("Commandem")).contains("could not refresh: boom"))
    }

    func testNoFailureNoMarker() {
        let section = BridgePlan.section(.squadrons, in: plan(BridgeFixtures.withSquadrons([BridgeFixtures.squadronBeta])))
        XCTAssertNil(section?.line)
    }

    // MARK: the fold

    func testARunWithASquadronAppearsOnceUnderItsSquadron() {
        let p = plan(BridgeFixtures.busy)
        let a = appearances(of: "run-r1", in: p)
        XCTAssertEqual(a.running, 0, "never also in Running")
        XCTAssertEqual(a.queued, 0)
        XCTAssertEqual(a.squadron, 1, "exactly once, under its squadron")
        XCTAssertEqual(BridgePlan.section(.running, in: p)?.rows.map(\.id), ["run-r2"], "an unrelated run stays in Running")
        XCTAssertEqual(BridgePlan.section(.running, in: p)?.line, "1 run in a squadron, shown under Squadrons")
    }

    func testRunMatchesAMemberByBranchWhenItHasNoRunID() throws {
        var input = BridgeFixtures.busy
        let member = BridgeFixtures.squadronMember(id: "claude-9", task: "Branch only").replacingOccurrences(of: "\"run_id\":null", with: "\"branch\":\"agent/receipts-doc\",\"run_id\":null")
        input.squadrons = [try XCTUnwrap(BridgeFixtures.squadron(id: "sq-bbbb0001", title: "Branch match", members: [member], summary: "{\"members\":1,\"live\":1,\"running\":1}"))]
        let json = #"{"run_id":"run-br","project":"Commandem","task":"on a branch","phase":"executing","model":null,"out_tokens":null,"started_at":"2026-11-12T19:00:00Z","live":null,"worktree_branch":"agent/receipts-doc"}"#
        input.runs.append(try JSONDecoder().decode(AgentRunJSON.self, from: Data(json.utf8)))
        let a = appearances(of: "run-br", in: plan(input))
        XCTAssertEqual(a.running, 0)
        XCTAssertEqual(a.squadron, 1)
    }

    func testADismissedOrDepartedMembersRunIsNotHidden() throws {
        var input = BridgeFixtures.busy
        var sq = BridgeFixtures.squadronBeta
        sq.members = sq.members.map { var m = $0; if m.run_id == "run-r1" { m.dismissed = true }; return m }
        input.squadrons = [sq]
        let a = appearances(of: "run-r1", in: plan(input))
        XCTAssertEqual(a.running, 1, "a dismissed member no longer owns the run: it must not vanish")
        XCTAssertEqual(a.squadron, 0)
    }

    func testAClosedSquadronDoesNotFoldItsRunsOrAppear() throws {
        var input = BridgeFixtures.busy
        var sq = BridgeFixtures.squadronBeta
        sq.open = false
        input.squadrons = [sq]
        let p = plan(input)
        XCTAssertEqual(appearances(of: "run-r1", in: p).running, 1)
        XCTAssertNil(BridgePlan.section(.squadrons, in: p), "absent when none is open")
    }

    func testAWaitingItemKeepsItsPlaceAndNamesTheSquadron() {
        var input = BridgeFixtures.busy
        input.needsYou.append(NeedsYouItem(id: "tool-9", kind: .approval, project: "Commandem", reason: "Bash: swift build", age: "2m", ref: "run-r1"))
        let p = plan(input)
        let row = BridgePlan.section(.waiting, in: p)?.rows.first { $0.id == "tool-9" }
        XCTAssertEqual(row?.squadronTitle, "Beta signing + notarize", "Waiting always wins; the tag says where it came from")
        XCTAssertTrue(text(input).contains("Squadron: Beta signing + notarize"))
    }

    func testRunningDoesNotReadIdleWhileASquadronIsUnderWay() {
        var input = BridgeFixtures.idle
        input.squadrons = [BridgeFixtures.squadronWebsite]
        XCTAssertNil(plan(input).idleLine)
    }

    // MARK: sections and states

    func testSquadronsSectionIsAbsentWhenNoneIsOpenAndOneLineInProjectScope() {
        let all = plan(BridgeFixtures.squadronsEmpty)
        XCTAssertNil(BridgePlan.section(.squadrons, in: all))
        let scoped = plan(BridgeFixtures.squadronsEmpty, .project("Commandem"))
        XCTAssertEqual(BridgePlan.section(.squadrons, in: scoped)?.line, "No squadron is running.")
    }

    func testProjectScopeNeverShowsAnotherProjectsSquadron() {
        var input = BridgeFixtures.busy
        input.squadrons = [BridgeFixtures.squadronBeta, BridgeFixtures.squadronWebsite]
        let scoped = plan(input, .project("Docs Site"))
        XCTAssertEqual(BridgePlan.section(.squadrons, in: scoped)?.squadrons.map(\.title), ["Website refresh"])
    }

    func testFiveCasesReadDifferently() {
        let beta = BridgeFixtures.squadronBeta, stale = BridgeFixtures.squadronStale, conflict = BridgeFixtures.squadronConflict
        let cases: [(String, String)] = [
            ("collapsed", text(BridgeFixtures.withSquadrons([beta, BridgeFixtures.squadronWebsite]))),
            ("expanded", text(BridgeFixtures.withSquadrons([beta]), open: [beta.id])),
            ("empty", text(BridgeFixtures.squadronsEmpty, scope: .project("Commandem"))),
            ("stale", text(BridgeFixtures.withSquadrons([stale]), open: [stale.id])),
            ("conflict", text(BridgeFixtures.withSquadrons([conflict]), open: [conflict.id])),
        ]
        XCTAssertEqual(Set(cases.map(\.1)).count, cases.count, "two cases rendered the same document")
        let by = Dictionary(uniqueKeysWithValues: cases)
        XCTAssertTrue(by["collapsed"]!.contains("> Beta signing + notarize"))
        XCTAssertFalse(by["collapsed"]!.contains("claude-2"), "collapsed shows no member rows")
        XCTAssertTrue(by["expanded"]!.contains("v Beta signing + notarize"))
        XCTAssertTrue(by["expanded"]!.contains("waiting slot 2 of 3"))
        XCTAssertTrue(by["expanded"]!.contains("grade: Verified by check"))
        XCTAssertTrue(by["expanded"]!.contains("grade: done (claimed)"))
        XCTAssertTrue(by["expanded"]!.contains("fail-first: claimed, not seen"))
        XCTAssertTrue(by["empty"]!.contains("No squadron is running."))
        XCTAssertTrue(by["stale"]!.contains("STALE"))
        XCTAssertTrue(by["stale"]!.contains("coordinator silent since"))
        XCTAssertTrue(by["stale"]!.contains("stopped (process ended)"), "a dead member is never dropped")
        XCTAssertTrue(by["conflict"]!.contains("! OVERLAP  claude-1 and claude-2"))
        XCTAssertTrue(by["conflict"]!.contains("reserved files cmd/commandem/runner.go"))
        XCTAssertFalse(by["stale"]!.contains("! OVERLAP"))
    }

    func testDoneIsNeverShownWithoutItsGrade() {
        let s = text(BridgeFixtures.withSquadrons([BridgeFixtures.squadronBeta]), open: [BridgeFixtures.squadronBeta.id])
        XCTAssertFalse(s.contains("2 done"), "no bare done count: the header says claimed or verified")
        XCTAssertTrue(s.contains("1 claimed done, 1 verified"))
    }

    // MARK: stop

    func testStopMemberIsPerMemberUnconfirmedAndTargetsOnlyThatMember() throws {
        let p = plan(BridgeFixtures.busy)
        let sq = try XCTUnwrap(BridgePlan.section(.squadrons, in: p)?.squadrons.first)
        let sub = try XCTUnwrap(sq.members.first { $0.member.id == "sub-sign" })
        let stop = try XCTUnwrap(sub.actions.first { $0.verb == .stopMember })
        XCTAssertEqual(stop.targetID, "sq-1a2b3c4d/sub-sign")
        XCTAssertFalse(stop.confirm)
        let done = try XCTUnwrap(sq.members.first { $0.member.id == "claude-3" })
        XCTAssertFalse(done.actions.contains { $0.verb == .stopMember }, "a finished member has nothing to stop")
        XCTAssertEqual(SquadronStopCommand.member(project: "Commandem", squadron: sq.id, member: "sub-sign"),
                       ["squadron", "stop", "Commandem", "sq-1a2b3c4d", "--member", "sub-sign"])
        // The link survives a round trip through the document's URL scheme.
        let url = try XCTUnwrap(BridgeDoc.url(for: stop))
        let back = try XCTUnwrap(BridgeDoc.action(from: url))
        XCTAssertEqual(back.verb, .stopMember)
        XCTAssertEqual(back.id, "sq-1a2b3c4d/sub-sign")
    }

    func testStopWholeSquadronAsksUntilTheAnswerIsRemembered() throws {
        var input = BridgeFixtures.busy
        let ask = try XCTUnwrap(BridgePlan.section(.squadrons, in: plan(input))?.squadrons.first?.stopAll)
        XCTAssertEqual(ask.verb, .stopSquadron)
        XCTAssertTrue(ask.confirm, "one confirmation by default")
        input.squadronStopWithoutAsking = true
        let quiet = try XCTUnwrap(BridgePlan.section(.squadrons, in: plan(input))?.squadrons.first?.stopAll)
        XCTAssertFalse(quiet.confirm, "never re-asked once the owner said always")
        XCTAssertEqual(SquadronStopCommand.whole(project: "Commandem", squadron: "sq-1", confirmed: false),
                       ["squadron", "stop", "Commandem", "sq-1", "--all"])
        XCTAssertEqual(SquadronStopCommand.whole(project: "Commandem", squadron: "sq-1", confirmed: true).last, "--yes")
        XCTAssertEqual(SquadronStopCommand.rememberArguments, ["prefs", "--set", "squadron_stop_without_asking", "true"])
    }

    func testQueueBoardDisplaysTaskStateHolderAndAttemptsAndRoutesOwnerControls() throws {
        let row = try JSONDecoder().decode(SquadronJSON.self, from: Data(#"""
            {"id":"sq-bbbb0003","title":"Queue fixture","project":"Commandem","open":true,
             "queue":{"enabled":true,"paused_at":"2026-11-24T00:00:00Z","pause_reason":"Owner paused"},
             "planned_tasks":[{"ref":"1","title":"Check fixture","state":"claimed","claimed_by":"builder","attempts":2}]}
            """#.utf8))
        let output = text(BridgeFixtures.withSquadrons([row]), open: [row.id])
        XCTAssertTrue(output.contains("Queue paused · Owner paused"))
        XCTAssertTrue(output.contains("Resume queue"))
        XCTAssertTrue(output.contains("Check fixture · Claimed · builder · 2 attempts"))

        let card = BridgePlan.squadronPlan(row, runs: [], stopWithoutAsking: false)
        let resume = try XCTUnwrap(card.queueAction)
        var context = BridgeActionContext()
        context.register(row)
        XCTAssertEqual(BridgeActionMap.effect(verb: resume.verb, id: row.id, context: context),
                       .cli(["squadron", "queue", row.id, "--resume"], success: "Squadron queue resumed"))
        XCTAssertEqual(BridgeActionMap.effect(verb: .pauseSquadronQueue, id: row.id, context: context),
                       .cli(["squadron", "queue", row.id, "--pause"], success: "Squadron queue paused"))
    }

    func testMissionBoardOffersStartQueueBeforeItHasQueueState() throws {
        let row = try JSONDecoder().decode(SquadronJSON.self, from: Data(#"""
            {"id":"sq-bbbb0004","title":"Unstarted board","project":"Example","open":true,
             "planned_tasks":[{"ref":"1","title":"Check fixture"}]}
            """#.utf8))
        let action = try XCTUnwrap(BridgePlan.squadronPlan(row, runs: [], stopWithoutAsking: false).queueAction)
        XCTAssertEqual(action.verb, .resumeSquadronQueue)
        XCTAssertEqual(action.label, "Start queue")
    }

    func testSquadronPickerOffersOpenProjectBoardWithoutMembership() throws {
        let rows = try JSONDecoder().decode([SquadronJSON].self, from: Data(#"""
            [{"id":"sq-bbbb0004","title":"Peer board","project":"Example","open":true},
             {"id":"sq-bbbb0005","title":"Closed board","project":"Example","open":false},
             {"id":"sq-bbbb0006","title":"Other project","project":"Elsewhere","open":true}]
            """#.utf8))
        let items = ComposerSquadronChip.projectSquadrons("example", related: [], rows: rows)
        XCTAssertEqual(items.map(\.id), ["sq-bbbb0004"])
    }

    func testTheWholeSquadronActionIsASeparateLinkFromMemberStop() throws {
        let member = BridgeFixtures.squadronMember(id: "owned-process", task: "Check the fixture")
            .replacingOccurrences(of: "\"run_id\":null", with: "\"stop_mode\":\"pid\",\"run_id\":null")
        let squadron = try XCTUnwrap(BridgeFixtures.squadron(
            id: "sq-bbbb0001", title: "Process fixture", members: [member],
            summary: "{\"members\":1,\"live\":1,\"running\":1}"))
        let s = text(BridgeFixtures.withSquadrons([squadron]), open: [squadron.id])
        XCTAssertTrue(s.contains("Stop whole squadron"))
        XCTAssertEqual(s.components(separatedBy: "Stop whole squadron").count - 1, 1)
    }

    func testAllNoteSquadronOffersARequestRatherThanAProcessStop() throws {
        let member = BridgeFixtures.squadronMember(id: "note-only", task: "Check the fixture")
            .replacingOccurrences(of: "\"run_id\":null", with: "\"stop_mode\":\"note\",\"run_id\":null")
        let squadron = try XCTUnwrap(BridgeFixtures.squadron(
            id: "sq-bbbb0002", title: "Note-only fixture", members: [member],
            summary: "{\"members\":1,\"live\":1,\"running\":1}"))
        let output = text(BridgeFixtures.withSquadrons([squadron]), open: [squadron.id])
        XCTAssertTrue(output.contains("Ask all to stop"))
        XCTAssertFalse(output.contains("Stop whole squadron"))
    }

    func testDoneCountDoesNotCountStalenessAgainAsStopped() throws {
        let member = BridgeFixtures.squadronMember(id: "finished", task: "Finished fixture", status: "done")
        let squadron = try XCTUnwrap(BridgeFixtures.squadron(
            id: "sq-bbbb0003", title: "Count fixture", members: [member],
            summary: "{\"members\":1,\"live\":1,\"done\":1,\"dead\":1}"))
        let output = text(BridgeFixtures.withSquadrons([squadron]))
        XCTAssertTrue(output.contains("1 claimed done"))
        XCTAssertFalse(output.contains("1 stopped"))
    }

    func testDetailShowsUnreportedModelAndFileGroupedOverlap() throws {
        let first = BridgeFixtures.squadronMember(id: "lane-a", model: "", task: "Inspect the fixture")
        let second = BridgeFixtures.squadronMember(id: "lane-b", task: "Write a fixture")
        let third = BridgeFixtures.squadronMember(id: "lane-c", task: "Review the fixture")
        let base = try XCTUnwrap(BridgeFixtures.squadron(id: "sq-00001234", title: "Detail fixture",
            members: [first, second, third], summary: "{\"members\":3,\"live\":3,\"running\":3}"))
        let raw = """
        {"id":"sq-00001234","title":"Detail fixture","project":"Commandem","open":true,
        "members":[\(first),\(second),\(third)],"summary":{"members":3,"live":3,"running":3},
        "overlap_files":[{"path":"Sources/Example.swift","members":["lane-a","lane-b","lane-c"],"reserved":false}]}
        """
        let squadron = try JSONDecoder().decode(SquadronJSON.self, from: Data(raw.utf8))
        let output = text(BridgeFixtures.withSquadrons([squadron]), open: [base.id])
        XCTAssertTrue(output.contains("default model (not yet started)"))
        XCTAssertTrue(output.contains("Sources/Example.swift"))
        XCTAssertTrue(output.contains("lane-a · lane-b · lane-c"))
    }

    func testCompactSquadronShowsOnlyTwelveChipsWithProblemsFirst() throws {
        let specs = [
            ("slot", "waiting_build_slot", "fresh"), ("done", "done", "fresh"),
            ("active", "running", "fresh"), ("waiting", "waiting_owner", "fresh"),
            ("blocked", "blocked", "fresh"), ("stale", "running", "stale"),
            ("dead", "running", "dead"),
        ] + (1...13).map { ("finished-\($0)", "done", "fresh") }
        let members = try specs.map { id, status, staleness in
            let fixture = BridgeFixtures.squadronMember(id: id, task: "fixture", status: status, staleness: staleness)
            let decoded = try JSONDecoder().decode(SquadronMemberJSON.self, from: Data(fixture.utf8))
            return BridgeSquadronMember(member: decoded)
        }
        let squadron = BridgeSquadron(id: "sq-1a2b3c4d", title: "Twenty lanes", project: "fixture", members: members)
        let chips = BridgeDoc.squadronChips(squadron)
        XCTAssertEqual(chips.count, 12, "COMPACT_SQUADRON_CHIP_CAP")
        XCTAssertEqual(squadron.members.count - chips.count, 8)
        XCTAssertEqual(Array(chips.prefix(6).map(\.id)), ["dead", "stale", "blocked", "waiting", "active", "slot"],
                       "COMPACT_SQUADRON_PROBLEM_ORDER")
    }

    func testCompactSquadronSummarizesSharedFilesAndLandingOrderOnOneLine() throws {
        let overlap = try JSONDecoder().decode(SquadronOverlapJSON.self, from: Data(#"{"members":["lane-a","lane-b"],"paths":["a.swift"]}"#.utf8))
        let squadron = BridgeSquadron(id: "sq-1a2b3c4d", title: "Shared changes", project: "fixture",
                                     overlaps: [overlap, overlap],
                                     overlapFiles: [
                                         SquadronOverlapFileJSON(path: "a.swift", members: ["lane-a", "lane-b"], reserved: false),
                                         SquadronOverlapFileJSON(path: "b.swift", members: ["lane-a", "lane-c"], reserved: false),
                                     ],
                                     landingOrder: [
                                         SquadronLandingStepJSON(member: "lane-b", rank: 1, shared_files: 1, ready: false, why: "waiting"),
                                     ])
        XCTAssertEqual(BridgeDoc.squadronCardWarning(squadron), "2 shared files across 3 lanes · next to land: lane-b",
                       "COMPACT_SQUADRON_SHARED_FILE_LINE")
    }

    func testCompactSquadronProgressKeepsStaleAndDeadInsideTheirStatus() throws {
        let descriptions = [("active", "running", "fresh"), ("quiet", "running", "stale"),
                            ("ended", "stopped", "dead"), ("finished", "done", "fresh")]
        var members = try descriptions.map { id, status, freshness in
            let fixture = BridgeFixtures.squadronMember(id: id, task: "fixture", status: status, staleness: freshness)
            return try JSONDecoder().decode(SquadronMemberJSON.self, from: Data(fixture.utf8))
        }
        var dismissed = members[1]
        dismissed.dismissed = true
        members.append(dismissed)
        var summary = SquadronSummaryJSON()
        summary.members = 5
        summary.running = 2
        summary.stopped = 1
        summary.done = 1
        summary.stale = 1
        summary.dead = 1
        let squadron = BridgeSquadron(id: "sq-1a2b3c4d", title: "Recorded progress", project: "fixture",
                                     summary: summary, members: members.map { BridgeSquadronMember(member: $0) })
        XCTAssertEqual(squadron.progressSegments.reduce(0) { $0 + $1.count }, 4,
                       "SQUADRON_PROGRESS_COUNTS_STATUS_ONLY")
        XCTAssertEqual(squadron.progressSegments.first { $0.status == .running },
                       SquadronProgressSegment(status: .running, count: 2, stale: 1),
                       "SQUADRON_PROGRESS_STALE_OVERLAY")
        XCTAssertEqual(squadron.progressSegments.first { $0.status == .stopped },
                       SquadronProgressSegment(status: .stopped, count: 1, dead: 1),
                       "SQUADRON_PROGRESS_DEAD_OVERLAY")
    }

    func testDetailOffersChatAndWorkbenchLinksOnlyForRecordedTargets() throws {
        let plain = BridgeFixtures.squadronMember(id: "plain", task: "No link targets")
        let recorded = BridgeFixtures.squadronMember(id: "recorded", task: "Known targets")
        var squadron = try XCTUnwrap(BridgeFixtures.squadron(
            id: "sq-0827e9d4", title: "Fixture", members: [plain, recorded], summary: "{}"))
        squadron.members[1].session_id = "known-session"
        squadron.members[1].workbench_dir = "/fixture/workbench"

        let planned = BridgePlan.squadronPlan(squadron, runs: [], stopWithoutAsking: false)
        let noTarget = try XCTUnwrap(planned.members.first { $0.id == "plain" })
        let target = try XCTUnwrap(planned.members.first { $0.id == "recorded" })
        XCTAssertFalse(noTarget.actions.contains { [.openSquadronChat, .openSquadronWorkbench].contains($0.verb) })
        XCTAssertTrue(target.actions.contains { $0.verb == .openSquadronChat }, "SQUADRON_RECORDED_CHAT")
        XCTAssertTrue(target.actions.contains { $0.verb == .openSquadronWorkbench }, "SQUADRON_RECORDED_WORKBENCH")
        let text = BridgeDoc.squadronText(planned, now: BridgeFixtures.now, columns: 65, expanded: true)
        XCTAssertTrue(String(text.characters).contains("Close squadron"), "SQUADRON_DETAIL_CLOSE")
    }

    func testExpandedCardSeparatesLaneIdentityStatusAndTask() throws {
        let member = BridgeFixtures.squadronMember(id: "lane-a", task: "Review the pickup rule", status: "blocked",
                                                   blockedReason: "Waiting for the fixture")
        let squadron = try XCTUnwrap(BridgeFixtures.squadron(id: "sq-12345678", title: "Fixture",
            members: [member], summary: "{}"))
        let planned = BridgePlan.squadronPlan(squadron, runs: [], stopWithoutAsking: false)
        let detail = BridgeDoc.squadronText(planned, now: BridgeFixtures.now, columns: 65,
                                             expanded: true, includeHeader: false)
        let lines = String(detail.characters).split(separator: "\n")
            .map { $0.trimmingCharacters(in: .whitespaces) }
        XCTAssertTrue(lines.contains("lane-a  ·  blocked"))
        XCTAssertTrue(lines.contains("Review the pickup rule"))
        XCTAssertTrue(lines.contains { $0.contains("Waiting for the fixture") })
        XCTAssertTrue(detail.runs.contains { $0.link != nil })
    }

    func testDetailActivityUsesRecordedTrackAndCapsBothDimensions() throws {
        let raw = BridgeFixtures.squadronMember(id: "fixture", task: "Fixture")
        var member = try JSONDecoder().decode(SquadronMemberJSON.self, from: Data(raw.utf8))
        XCTAssertTrue(SquadronActivity.lanes([BridgeSquadronMember(member: member)]).isEmpty)
        member.track = (0...48).map {
            .init(from: "\($0)", to: "\($0 + 1)", status: "running")
        }
        let members = Array(repeating: BridgeSquadronMember(member: member), count: 25)
        let lanes = SquadronActivity.lanes(members)
        XCTAssertEqual(lanes.count, 24, "SQUADRON_ACTIVITY_LANE_CAP")
        XCTAssertEqual(lanes.first?.spans.count, 48, "SQUADRON_ACTIVITY_SPAN_CAP")
        XCTAssertEqual(lanes.first?.spans.first?.from, "1")
    }

    func testStopReceiptUsesTheCLIActionAndDetailForEveryMember() {
        let payload = #"{"stop":{"members":[{"member":"one","action":"note","detail":"recorded only"},{"member":"two","action":"refused","detail":"pid changed"},{"member":"three","action":"already_ended"}]}}"#
        XCTAssertEqual(SquadronStopReceipt.lines(payload),
                       ["one · note · recorded only", "two · refused · pid changed", "three · already_ended"],
                       "SQUADRON_STOP_RECEIPT")
        XCTAssertNil(SquadronStopReceipt.lines("malformed"))
    }

    // MARK: vocab

    /// Layout goes through the vocab enums. Every wire value gets its own words,
    /// so adding a value to contract/vocab.json without wording it turns this red.
    func testSquadronVocabLayoutCoversEveryValue() throws {
        var words: [String] = []
        for status in SquadronMemberStatusVocab.allCases {
            let json = BridgeFixtures.squadronMember(id: "m", task: "t", status: status.rawValue)
            let m = try JSONDecoder().decode(SquadronMemberJSON.self, from: Data(json.utf8))
            XCTAssertEqual(m.statusVocab, status)
            words.append(BridgeDoc.memberStatusWord(m))
        }
        XCTAssertEqual(Set(words).count, SquadronMemberStatusVocab.allCases.count, "two statuses share one word: \(words)")
        XCTAssertTrue(words.allSatisfy { !$0.isEmpty })
        for staleness in SquadronStalenessVocab.allCases {
            let json = BridgeFixtures.squadronMember(id: "m", task: "t", staleness: staleness.rawValue)
            let m = try JSONDecoder().decode(SquadronMemberJSON.self, from: Data(json.utf8))
            XCTAssertEqual(m.stalenessVocab, staleness)
            let word = BridgeDoc.memberStatusWord(m)
            switch staleness {
            case .stale: XCTAssertEqual(word, "STALE")
            case .dead: XCTAssertEqual(word, "stopped (process ended)")
            case .fresh, .quiet: XCTAssertEqual(word, "running", "quiet is gray, not alarming")
            }
        }
        XCTAssertEqual(SquadronMemberStatusVocab.from("a-future-status"), .running)
    }

    // MARK: a failed squadron read is not an empty Bridge (UI audit 2026-12-03)

    func testAFailedSquadronReadIsNamedInPlaceOfAQuietSection() throws {
        var input = BridgeInput()
        input.squadrons = nil
        input.squadronsFailure = "squadron list could not be read"
        for scope in [BridgeScope.all, .project("Commandem")] {
            let plan = BridgePlan.plan(input: input, scope: scope)
            let section = try XCTUnwrap(BridgePlan.section(.squadrons, in: plan), "\(scope)")
            XCTAssertTrue(section.line?.contains("could not read") == true, section.line ?? "nil")
            XCTAssertNil(plan.idleLine, "nothing is claimed idle while squadrons are unknown")
            let doc = String(BridgeDoc.build(plan: plan, now: BridgeFixtures.now, width: 700).text.characters)
            XCTAssertTrue(doc.contains("could not read"), doc)
            XCTAssertFalse(doc.contains("Squadrons (0)"), "a failed read is never a zero count")
            XCTAssertFalse(doc.contains("No squadron is running."))
        }
    }

    func testAReadSquadronListAndAnUnreadOneWithoutFailureAreUnchanged() {
        var read = BridgeInput()
        read.squadrons = []
        read.squadronsFailure = nil
        XCTAssertEqual(BridgePlan.section(.squadrons, in: BridgePlan.plan(input: read, scope: .project("Commandem")))?.line,
                       "No squadron is running.")
        XCTAssertNil(BridgePlan.section(.squadrons, in: BridgePlan.plan(input: BridgeInput(), scope: .all)))
    }
}
