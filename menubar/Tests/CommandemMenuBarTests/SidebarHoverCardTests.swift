import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Owner request, 2026-10-15: "we should have better sidebar hover info
/// like a card for that too ... especially for the condensed view."
/// docs/design-sidebar-hover-card.md has the full trigger/evidence/
/// mechanism/limits record; this file pins the pure pieces (hover timing,
/// model derivation, equatable row-skip safety) per this project's "a new
/// row/pane gets a probe test" doctrine.
@MainActor
final class SidebarHoverCardTests: XCTestCase {

    private func recordedLanes(for project: String) -> [SidebarHoverCardModel.ChatLane] {
        guard case .available(let entries) = ChatProcessLedger.observedSnapshot() else { return [] }
        return SidebarHoverCardModel.recordedChatLanes(from: entries, for: project)
    }

    func testUnavailableObservationIsNotAnEmptySuccessfulSnapshot() throws {
        let url = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: url) }
        XCTAssertEqual(ChatProcessLedger.observedSnapshot(at: url), .unavailable)
        try Data("[]".utf8).write(to: url)
        XCTAssertEqual(ChatProcessLedger.observedSnapshot(at: url), .available([]))
        try Data("malformed".utf8).write(to: url)
        XCTAssertEqual(ChatProcessLedger.observedSnapshot(at: url), .unavailable)
        try Data(repeating: 0x20, count: ChatProcessLedger.observationByteLimit + 1).write(to: url)
        XCTAssertEqual(ChatProcessLedger.observedSnapshot(at: url), .unavailable)
    }

    func testDeadSyntheticRecordRemainsAnObservationWithoutProcessLookup() {
        // No process query: these are deliberately impossible/dead PID births.
        let entries = [ChatProcessLedger.Entry(pid: -1, lstart: "stale birth", project: "fixture",
            agent: "codex", preferenceKey: "fixture-tab", state: "busy", preview: "NEVER DISPLAY")]
        let lanes = SidebarHoverCardModel.recordedChatLanes(from: entries, for: "fixture")
        XCTAssertEqual(lanes.count, 1)
        XCTAssertEqual(lanes.first?.activity, .busy)
        var model = SidebarHoverCardModel.empty
        model.chatSnapshotAvailable = false
        XCTAssertTrue(model.accessibilitySummary.contains("unavailable"))
        XCTAssertFalse(model.accessibilitySummary.contains("open"))
    }

    // MARK: - SidebarCardHoverIntent (pure timing, no Task/Timer/view)

    func testCardDelayIsWithinOwnerRequestedRange() {
        // Owner: "around 0.5-0.7s". Deliberately ABOVE HoverIntent.delay
        // (the quick-action icons' 0.4s) -- see the design doc's rationale.
        XCTAssertGreaterThanOrEqual(SidebarCardHoverIntent.delay, 0.5)
        XCTAssertLessThanOrEqual(SidebarCardHoverIntent.delay, 0.7)
        XCTAssertGreaterThan(SidebarCardHoverIntent.delay, HoverIntent.delay,
                             "the card's dwell must be slower than the icons' -- a bigger, more " +
                             "prominent affordance must not fire at least as eagerly as the smaller one")
    }

    func testCardDelayPastThreshold() {
        XCTAssertFalse(SidebarCardHoverIntent.isPastDelay(elapsed: 0))
        XCTAssertFalse(SidebarCardHoverIntent.isPastDelay(elapsed: SidebarCardHoverIntent.delay - 0.05))
        XCTAssertTrue(SidebarCardHoverIntent.isPastDelay(elapsed: SidebarCardHoverIntent.delay))
        XCTAssertTrue(SidebarCardHoverIntent.isPastDelay(elapsed: SidebarCardHoverIntent.delay + 1))
    }

    func testCardExitGraceIsShortAndPastThreshold() {
        // Short on purpose: it exists only to absorb a momentary gap between
        // adjacent rows, not to protect a pointer transit into the card
        // (the card is click-through and has no interactive content).
        XCTAssertLessThan(SidebarCardHoverIntent.exitGrace, SidebarCardHoverIntent.delay)
        XCTAssertFalse(SidebarCardHoverIntent.isPastGrace(elapsed: 0))
        XCTAssertTrue(SidebarCardHoverIntent.isPastGrace(elapsed: SidebarCardHoverIntent.exitGrace))
    }

    // MARK: - Fixtures

    private func project(
        name: String = "Commandem", bucket: String = "quiet", suggest: String? = nil,
        git: GitStatus? = nil, tags: [String]? = nil, group: String? = nil,
        pendingApprovals: Int? = nil, boardUnread: Int? = nil,
        agent: AgentStatus? = nil, runningPID: Int? = nil
    ) -> CommandemProject {
        var p = CommandemProject(
            name: name, workingDir: "/tmp/\(name)", isPeriodic: true, checkOK: true,
            checkResults: nil, error: nil, runningPID: runningPID, lastCompletion: nil,
            git: git, gh: nil, agent: agent, claude: nil, vscodeOpen: nil, tags: tags,
            group: group, bucket: bucket, suggest: suggest, links: nil)
        p.pendingApprovals = pendingApprovals
        p.boardUnread = boardUnread
        return p
    }

    // MARK: - SidebarHoverCardModel.build

    func testBuildCarriesBucketAndReasonVerbatimFromCaller() {
        // build() takes bucketLabel/bucketColor as INPUT rather than
        // re-deriving attention/active -- a second derivation is exactly
        // how a card and its row could silently disagree (design doc).
        let p = project(suggest: "review the agent plan, then `commandem approve`")
        let m = SidebarHoverCardModel.build(project: p, bucketLabel: "needs attention",
                                            bucketColor: .orange, chatLanes: [])
        XCTAssertEqual(m.bucketLabel, "needs attention")
        XCTAssertEqual(m.bucketColor, .orange)
        XCTAssertEqual(m.reason, "review the agent plan, then `commandem approve`")
    }

    func testBuildOmitsReasonWhenSuggestEmptyOrNil() {
        for suggest in [nil, ""] {
            let p = project(suggest: suggest)
            let m = SidebarHoverCardModel.build(project: p, bucketLabel: "idle",
                                                bucketColor: .secondary, chatLanes: [])
            XCTAssertNil(m.reason)
        }
    }

    func testBuildCarriesGitState() {
        let git = GitStatus(branch: "main", dirty: true, ahead: 2, behind: 1,
                            lastCommitTime: nil, lastCommitSubject: nil)
        let p = project(git: git)
        let m = SidebarHoverCardModel.build(project: p, bucketLabel: "idle",
                                            bucketColor: .secondary, chatLanes: [])
        XCTAssertEqual(m.branch, "main")
        XCTAssertEqual(m.dirty, true)
        XCTAssertEqual(m.ahead, 2)
        XCTAssertEqual(m.behind, 1)
        XCTAssertTrue(m.hasGitState)
    }

    func testBuildHasNoGitStateWhenGitNil() {
        let m = SidebarHoverCardModel.build(project: project(git: nil), bucketLabel: "idle",
                                            bucketColor: .secondary, chatLanes: [])
        XCTAssertNil(m.branch)
        XCTAssertNil(m.dirty)
        XCTAssertEqual(m.ahead, 0)
        XCTAssertEqual(m.behind, 0)
        XCTAssertFalse(m.hasGitState)
    }

    func testBuildCarriesTagsAndGroup() {
        let p = project(tags: ["work", "backend"], group: "aws-fleet")
        let m = SidebarHoverCardModel.build(project: p, bucketLabel: "idle",
                                            bucketColor: .secondary, chatLanes: [])
        XCTAssertEqual(m.tags, ["work", "backend"])
        XCTAssertEqual(m.group, "aws-fleet")
    }

    func testBuildOmitsEmptyGroup() {
        let p = project(group: "")
        let m = SidebarHoverCardModel.build(project: p, bucketLabel: "idle",
                                            bucketColor: .secondary, chatLanes: [])
        XCTAssertNil(m.group)
    }

    func testBuildCarriesPendingApprovalsAndBoardUnread() {
        let p = project(pendingApprovals: 3, boardUnread: 2)
        let m = SidebarHoverCardModel.build(project: p, bucketLabel: "needs attention",
                                            bucketColor: .orange, chatLanes: [])
        XCTAssertEqual(m.pendingApprovals, 3)
        XCTAssertEqual(m.boardUnread, 2)
    }

    func testBuildRunningSummaryPrefersAgentPhaseOverLongRun() {
        let agent = AgentStatus(task: "add a usage section to the README",
                                phase: "executing", runID: "r1")
        let p = project(agent: agent, runningPID: 4321)
        let m = SidebarHoverCardModel.build(project: p, bucketLabel: "active",
                                            bucketColor: .blue, chatLanes: [])
        XCTAssertEqual(m.runningSummary, "Agent executing: add a usage section to the README")
    }

    func testBuildRunningSummaryFallsBackToLongRun() {
        let p = project(agent: nil, runningPID: 4321)
        let m = SidebarHoverCardModel.build(project: p, bucketLabel: "active",
                                            bucketColor: .blue, chatLanes: [])
        XCTAssertEqual(m.runningSummary, "Long-run active")
    }

    func testBuildRunningSummaryNilWhenNothingRunning() {
        let m = SidebarHoverCardModel.build(project: project(), bucketLabel: "idle",
                                            bucketColor: .secondary, chatLanes: [])
        XCTAssertNil(m.runningSummary)
    }

    // MARK: - fullAction (owner report, 2026-10-28: "the mouseover for
    // sidebar projects doesn't include the last action when that text is
    // truncated and the user expects to be able to read the rest of the
    // message somehow, which logically would be from the mouseover
    // tooltip"). The row's own status line clips lastActionSummary at 44
    // chars (lastActionLine -> clipText); the card must carry the FULL
    // string so hovering reveals the rest, bounded only by the card's own,
    // much larger safety cap.

    func testBuildCarriesFullUntruncatedLastAction() {
        let longAction = String(repeating: "a very long thing happened in this project. ", count: 4)
        XCTAssertGreaterThan(longAction.count, 44,
                             "fixture must exceed the row's own 44-char clip to prove the point")
        var p = project()
        p.lastActionSummary = longAction
        let m = SidebarHoverCardModel.build(project: p, bucketLabel: "idle",
                                            bucketColor: .secondary, chatLanes: [])
        XCTAssertEqual(m.fullAction, longAction)
        XCTAssertNotEqual(m.fullAction, clipText(longAction, 44),
                          "the card must not re-clip to the row's own display budget")
    }

    func testFullActionFallsBackToLastActionThenCommitSubject() {
        var p = project()
        p.lastAction = "did a thing"
        let m1 = SidebarHoverCardModel.build(project: p, bucketLabel: "idle",
                                             bucketColor: .secondary, chatLanes: [])
        XCTAssertEqual(m1.fullAction, "did a thing")

        let git = GitStatus(branch: "main", dirty: false, ahead: 0, behind: 0,
                            lastCommitTime: nil, lastCommitSubject: "feat(cli): add a usage section")
        let p2 = project(git: git)
        let m2 = SidebarHoverCardModel.build(project: p2, bucketLabel: "idle",
                                             bucketColor: .secondary, chatLanes: [])
        XCTAssertEqual(m2.fullAction, "committed add a usage section")
    }

    func testFullActionIsBoundedForAPathologicalSource() {
        // "A read cap is not a render cap" -- the card lays out whatever
        // this string is, so a pathological source must never reach it
        // unbounded.
        var p = project()
        p.lastActionSummary = String(repeating: "x", count: 5000)
        let m = SidebarHoverCardModel.build(project: p, bucketLabel: "idle",
                                            bucketColor: .secondary, chatLanes: [])
        XCTAssertLessThan(m.fullAction?.count ?? 0, 5000)
        XCTAssertGreaterThan(m.fullAction?.count ?? 0, 44,
                             "the bound must still be generous relative to the row's own 44-char clip")
    }

    func testFullActionNilWhenNothingToShow() {
        let m = SidebarHoverCardModel.build(project: project(), bucketLabel: "idle",
                                            bucketColor: .secondary, chatLanes: [])
        XCTAssertNil(m.fullAction)
    }

    func testFullActionPrefersLiveSummaryWhenActiveOverStoredAction() {
        let agent = AgentStatus(task: "add a usage section to the README",
                                phase: "executing", runID: "r1")
        var p = project(agent: agent, runningPID: 4321)
        p.lastActionSummary = "should not show, agent is live"
        let m = SidebarHoverCardModel.build(project: p, bucketLabel: "active", bucketColor: .blue,
                                            chatLanes: [], active: true)
        XCTAssertEqual(m.fullAction, summary(of: p))
        XCTAssertNotEqual(m.fullAction, "should not show, agent is live")
    }

    func testFullActionDefaultsToInactiveWhenActiveParamOmitted() {
        // `active` defaults to false -- every pre-existing call site (the
        // Snapshot.swift fixtures, this file's own earlier tests) must keep
        // compiling and keep its prior (non-live) behavior.
        let agent = AgentStatus(task: "t", phase: "executing", runID: "r1")
        var p = project(agent: agent, runningPID: 4321)
        p.lastActionSummary = "stored action"
        let m = SidebarHoverCardModel.build(project: p, bucketLabel: "active",
                                            bucketColor: .blue, chatLanes: [])
        XCTAssertEqual(m.fullAction, "stored action")
    }

    func testRichCardRendersFullActionText() {
        let m = SidebarHoverCardModel.build(project: {
            var p = self.project()
            p.lastActionSummary = "a committed change that got clipped on the row"
            return p
        }(), bucketLabel: "idle", bucketColor: .secondary, chatLanes: [])
        XCTAssertNotNil(m.fullAction)
        let size = fittingSize(SidebarHoverCardView(model: m, variant: .rich))
        XCTAssertGreaterThan(size.height, 0)
    }

    func testBuildCarriesChatLanesVerbatimIncludingUnknownAndAwaitingApproval() {
        // .unknown is the ledger's own nil-metadata case (no turn observed
        // yet / an entry predating these fields), never a fourth
        // writer-observed state; build() must still carry every case
        // through untouched so the view has a real slot to render each.
        let lanes = [
            SidebarHoverCardModel.ChatLane(preferenceKey: "a", agentLabel: "Claude", activity: .busy),
            SidebarHoverCardModel.ChatLane(preferenceKey: "b", agentLabel: "Codex", activity: .idle,
                                           lastTurnEnd: "2026-10-15T12:00:00Z"),
            SidebarHoverCardModel.ChatLane(preferenceKey: "c", agentLabel: "Gemini", activity: .unknown),
            SidebarHoverCardModel.ChatLane(preferenceKey: "d", agentLabel: "Claude", activity: .awaitingApproval),
        ]
        let m = SidebarHoverCardModel.build(project: project(), bucketLabel: "active",
                                            bucketColor: .blue, chatLanes: lanes)
        XCTAssertEqual(m.chatLanes, lanes)
    }

    // MARK: - liveChatLanes' state mapping (ChatLaneStateVocab -> Activity)

    func testActivityFromStateMapsTheThreeRealLedgerStates() {
        XCTAssertEqual(SidebarHoverCardModel.activity(fromState: "busy"), .busy)
        XCTAssertEqual(SidebarHoverCardModel.activity(fromState: "idle"), .idle)
        XCTAssertEqual(SidebarHoverCardModel.activity(fromState: "awaiting-approval"), .awaitingApproval)
    }

    func testActivityFromStateIsUnknownForNilOrUnrecognized() {
        XCTAssertEqual(SidebarHoverCardModel.activity(fromState: nil), .unknown)
        XCTAssertEqual(SidebarHoverCardModel.activity(fromState: "something-a-future-writer-added"), .unknown)
    }

    // MARK: - liveChatLanes reads the REAL ledger (ChatProcessLedger.currentEntries())

    func testLiveChatLanesReadsRealLedgerEntriesForTheProject() {
        let project = "sidebar-hover-ledger-\(UUID().uuidString)"
        ChatProcessLedger.append(ChatProcessLedger.Entry(
            pid: 999_001, lstart: "irrelevant-for-this-read-path", project: project, agent: "codex",
            preferenceKey: "\(project)\u{1}tab:1", state: "awaiting-approval",
            lastTurnEnd: "2026-10-15T12:00:00Z"))
        let lanes = recordedLanes(for: project)
        XCTAssertEqual(lanes.count, 1)
        XCTAssertEqual(lanes[0].agentLabel, "Codex")
        XCTAssertEqual(lanes[0].activity, .awaitingApproval)
        XCTAssertEqual(lanes[0].lastTurnEnd, "2026-10-15T12:00:00Z")
        XCTAssertEqual(lanes[0].preferenceKey, "\(project)\u{1}tab:1")
    }

    func testLiveChatLanesOnlyReturnsEntriesForTheRequestedProject() {
        let projectA = "sidebar-hover-ledger-a-\(UUID().uuidString)"
        let projectB = "sidebar-hover-ledger-b-\(UUID().uuidString)"
        ChatProcessLedger.append(ChatProcessLedger.Entry(
            pid: 999_002, lstart: "x", project: projectA, agent: "claude", state: "busy"))
        ChatProcessLedger.append(ChatProcessLedger.Entry(
            pid: 999_003, lstart: "x", project: projectB, agent: "gemini", state: "idle"))
        let lanesA = recordedLanes(for: projectA)
        XCTAssertEqual(lanesA.count, 1)
        XCTAssertEqual(lanesA[0].agentLabel, "Claude")
        XCTAssertEqual(lanesA[0].activity, .busy)
    }

    func testLiveChatLanesEntryWithNoObservedStateIsUnknown() {
        let project = "sidebar-hover-ledger-fresh-\(UUID().uuidString)"
        ChatProcessLedger.append(ChatProcessLedger.Entry(
            pid: 999_004, lstart: "x", project: project, agent: "claude"))
        let lanes = recordedLanes(for: project)
        XCTAssertEqual(lanes.count, 1)
        XCTAssertEqual(lanes[0].activity, .unknown)
        XCTAssertNil(lanes[0].lastTurnEnd)
    }

    func testEmptyModelHasNoGitStateNoTagsNoChatLanes() {
        let m = SidebarHoverCardModel.empty
        XCTAssertFalse(m.hasGitState)
        XCTAssertTrue(m.tags.isEmpty)
        XCTAssertTrue(m.chatLanes.isEmpty)
        XCTAssertNil(m.reason)
    }

    // MARK: - accessibilitySummary / accessibilityExtra (no ChatRegistry read)

    func testAccessibilitySummaryIncludesEveryPresentField() {
        let git = GitStatus(branch: "main", dirty: true, ahead: 1, behind: 0,
                            lastCommitTime: nil, lastCommitSubject: nil)
        let lanes = [SidebarHoverCardModel.ChatLane(preferenceKey: "a", agentLabel: "Claude", activity: .busy)]
        let m = SidebarHoverCardModel(
            projectName: "Commandem", avatar: ProjectAvatar(), bucketLabel: "needs attention",
            bucketColor: .orange, reason: "review the plan", branch: git.branch, dirty: git.dirty,
            ahead: 1, behind: 0, group: "work", tags: ["a", "b"], pendingApprovals: 2,
            boardUnread: 0, runningSummary: "Agent executing", chatLanes: lanes, lastActivity: "3h ago")
        let s = m.accessibilitySummary
        XCTAssertTrue(s.contains("review the plan"))
        XCTAssertTrue(s.contains("branch main"))
        XCTAssertTrue(s.contains("dirty"))
        XCTAssertTrue(s.contains("1 ahead"))
        XCTAssertTrue(s.contains("Agent executing"))
        XCTAssertTrue(s.contains("1 recorded chat tab"))
        XCTAssertTrue(s.contains("2 pending approvals"))
        XCTAssertTrue(s.contains("a, b"))
        XCTAssertTrue(s.contains("3h ago"))
    }

    func testAccessibilitySummaryEmptyWhenNothingToShow() {
        XCTAssertEqual(SidebarHoverCardModel.empty.accessibilitySummary, "")
    }

    func testAccessibilityExtraForProjectIsCheapAndSynchronous() {
        // No ChatRegistry read; this must be safe to call EAGERLY (every
        // row, every render) -- the whole point of keeping it separate from
        // the lazy `build()`/liveChatLanes() path.
        let agent = AgentStatus(task: "t", phase: "executing", runID: "r1")
        let p = project(tags: ["work"], group: "fleet", pendingApprovals: 1, agent: agent)
        let extra = SidebarHoverCardModel.accessibilityExtra(for: p)
        XCTAssertTrue(extra.contains("group fleet"))
        XCTAssertTrue(extra.contains("tags work"))
        XCTAssertTrue(extra.contains("1 pending approval"))
        XCTAssertTrue(extra.contains("agent executing"))
    }

    func testAccessibilityExtraEmptyForBareProject() {
        XCTAssertEqual(SidebarHoverCardModel.accessibilityExtra(for: project()), "")
    }

    // MARK: - SidebarHoverCardView renders something real for both variants

    private func fittingSize(_ v: some View) -> CGSize {
        NSHostingView(rootView: v).fittingSize
    }

    func testRichCardRendersNonZeroSize() {
        let m = SidebarHoverCardModel.build(
            project: project(suggest: "do the thing",
                            git: GitStatus(branch: "main", dirty: true, ahead: 0, behind: 0,
                                          lastCommitTime: nil, lastCommitSubject: nil),
                            tags: ["a"], pendingApprovals: 1),
            bucketLabel: "needs attention", bucketColor: .orange, chatLanes: [])
        let size = fittingSize(SidebarHoverCardView(model: m, variant: .rich))
        XCTAssertEqual(size.width, SidebarHoverCardView.width, accuracy: 0.5)
        XCTAssertGreaterThan(size.height, 0)
    }

    func testLightCardOmitsHeaderButStillRendersWithContent() {
        let m = SidebarHoverCardModel.build(
            project: project(tags: ["a", "b"]), bucketLabel: "idle",
            bucketColor: .secondary, chatLanes: [])
        let size = fittingSize(SidebarHoverCardView(model: m, variant: .light))
        XCTAssertGreaterThan(size.height, 0)
    }

    func testEmptyModelCardStillRendersWithoutCrashing() {
        let size = fittingSize(SidebarHoverCardView(model: .empty, variant: .rich))
        XCTAssertGreaterThan(size.height, 0)
    }

    // MARK: - Row equatability: the card closure must never defeat row-skip,
    // but the cheap accessibilityExtra STRING must participate (it's real
    // content, unlike a closure).

    func testCompactProjectRowEqualityIgnoresCardModelClosure() {
        let a = CompactProjectRow(name: "Commandem", detail: "", dotColor: .blue,
                                  statusText: "idle", terminalLive: false, boardUnread: 0,
                                  avatar: ProjectAvatar(), cardModel: { .empty })
        let b = CompactProjectRow(name: "Commandem", detail: "", dotColor: .blue,
                                  statusText: "idle", terminalLive: false, boardUnread: 0,
                                  avatar: ProjectAvatar(),
                                  cardModel: { SidebarHoverCardModel.build(
                                      project: CommandemProject(
                                          name: "Commandem", workingDir: "/tmp", isPeriodic: true,
                                          checkOK: true, checkResults: nil, error: nil, runningPID: nil,
                                          lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
                                          vscodeOpen: nil, tags: nil, group: nil, bucket: "active",
                                          suggest: nil, links: nil),
                                      bucketLabel: "active", bucketColor: .blue, chatLanes: []) })
        XCTAssertEqual(a, b, "a fresh capturing cardModel closure must never defeat row-skip")
    }

    func testCompactProjectRowEqualityRespectsAccessibilityExtra() {
        let a = CompactProjectRow(name: "Commandem", detail: "", dotColor: .blue,
                                  statusText: "idle", terminalLive: false, boardUnread: 0,
                                  avatar: ProjectAvatar(), accessibilityExtra: "")
        let b = CompactProjectRow(name: "Commandem", detail: "", dotColor: .blue,
                                  statusText: "idle", terminalLive: false, boardUnread: 0,
                                  avatar: ProjectAvatar(), accessibilityExtra: "group fleet")
        XCTAssertNotEqual(a, b, "accessibilityExtra is real row content, unlike the card closure")
    }

    func testProjectRowEqualityIgnoresCardModelClosure() {
        let a = ProjectRow(name: "Commandem", detail: "", dotColor: .blue, cardModel: { .empty })
        let b = ProjectRow(name: "Commandem", detail: "", dotColor: .blue,
                           cardModel: { SidebarHoverCardModel.empty })
        XCTAssertEqual(a, b)
    }

    func testProjectRowEqualityRespectsAccessibilityExtra() {
        let a = ProjectRow(name: "Commandem", detail: "", dotColor: .blue, accessibilityExtra: "")
        let b = ProjectRow(name: "Commandem", detail: "", dotColor: .blue, accessibilityExtra: "3 tags")
        XCTAssertNotEqual(a, b)
    }

    // Verified against the REAL ledger file (XCTest gets a private
    // per-process path, ChatProcessLedger.path), not a mock -- same spirit
    // as the ChatLaneLedger*Tests files' real-ledger-file style. No live
    // chat is spawned here (that would spend/spin a process); this pins the
    // empty/no-entries degrade path.
    func testLiveChatLanesEmptyForProjectWithNoChats() {
        let lanes = recordedLanes(for: "a-project-nobody-opened-\(UUID().uuidString)")
        XCTAssertEqual(lanes, [])
    }
}
