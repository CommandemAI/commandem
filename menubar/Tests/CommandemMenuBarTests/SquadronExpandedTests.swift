import XCTest
@testable import CommandemMenuBar

final class SquadronExpandedTests: XCTestCase {
    private let now = BridgeFixtures.now

    private func member(_ extra: String = "") -> SquadronMemberJSON {
        let json = """
        {"id":"claude-4","role":"builder","agent":"claude","model":"sonnet","task":"Build the view",
         "status":"running","chat_address":"claude@abc","workbench_dir":"/w/claude-4",
         "workspace":{"dir":"/w/claude-4","branch":"agent/x","ahead":2,"behind":1,"dirty_count":3,
           "last_commit":{"subject":"feat: a thing","at":"\(BridgeFixtures.ago(10))"},
           "build":{"label":"sq-build","running":true}}\(extra)}
        """
        return try! JSONDecoder().decode(SquadronMemberJSON.self, from: Data(json.utf8))
    }

    func testCardModelFromWorkspaceJSON() {
        let card = SquadronMemberCard.make(member: member(), profile: nil, now: now)
        XCTAssertEqual(card.name, "claude-4")
        XCTAssertEqual(card.agentLine, "claude \u{00B7} sonnet")
        XCTAssertTrue(card.workspaceLines.contains("Branch agent/x, 2 ahead, 1 behind main, 3 uncommitted files"))
        XCTAssertTrue(card.workspaceLines.contains { $0.hasPrefix("Last commit: feat: a thing, ") })
        XCTAssertEqual(card.buildLine, "Build running: sq-build")
    }

    func testMissingWorkspaceShowsItsReason() {
        let m = try! JSONDecoder().decode(SquadronMemberJSON.self, from: Data(
            #"{"id":"a","workspace":{"reason":"folder is missing or not a git worktree"}}"#.utf8))
        let card = SquadronMemberCard.make(member: m, profile: nil, now: now)
        XCTAssertEqual(card.workspaceLines, ["Workspace: folder is missing or not a git worktree"])
        XCTAssertNil(card.buildLine)
    }

    func testChatTailIsCapped() {
        let long = String(repeating: "x", count: 500)
        let msgs = (0..<20).map { (role: "assistant", text: "line \($0)\n" + long) }
        let tail = SquadronChatTail.lines(from: msgs)
        XCTAssertEqual(tail.count, SquadronChatTail.maxLines)
        XCTAssertTrue(tail.allSatisfy { $0.count <= SquadronChatTail.maxLineChars + 5 })
    }

    func testChatStateOrder() {
        XCTAssertEqual(SquadronChatState.from(busy: true, hasPendingApproval: true, lastError: "x"), .waitingOnYou)
        XCTAssertEqual(SquadronChatState.from(busy: true, hasPendingApproval: false, lastError: "x"), .busy)
        XCTAssertEqual(SquadronChatState.from(busy: false, hasPendingApproval: false, lastError: "x"), .failed)
        XCTAssertEqual(SquadronChatState.from(busy: false, hasPendingApproval: false, lastError: nil), .idle)
    }

    func testWatchCapIsOneConstant() {
        XCTAssertEqual(SquadronWatchLayout.maxTiles, 4)
        XCTAssertEqual(SquadronWatchLayout.capped(Array(0..<9)).count, SquadronWatchLayout.maxTiles)
    }

    func testGridGeneralizesAcrossCountsAndWidths() {
        // 4 tiles: 2x2 wide, 1x4 narrow.
        XCTAssertEqual(SquadronWatchLayout.columns(count: 4, width: 980), 2)
        XCTAssertEqual(SquadronWatchLayout.columns(count: 4, width: 520), 1)
        XCTAssertEqual(SquadronWatchLayout.rows(count: 4, columns: 1), 4)
        // Larger N proves the math is not hard-coded to 4.
        XCTAssertEqual(SquadronWatchLayout.columns(count: 6, width: 980), 3)
        XCTAssertEqual(SquadronWatchLayout.rows(count: 6, columns: 3), 2)
        XCTAssertEqual(SquadronWatchLayout.columns(count: 9, width: 1400), 3)
        XCTAssertEqual(SquadronWatchLayout.columns(count: 9, width: 520), 1)
        XCTAssertEqual(SquadronWatchLayout.columns(count: 1, width: 2000), 1)
        XCTAssertEqual(SquadronWatchLayout.columns(count: 0, width: 2000), 1)
    }

    func testRenderModesLiveAtFourThrottledBeyond() {
        XCTAssertEqual(SquadronWatchLayout.renderModes(count: 4, focused: nil), Array(repeating: .live, count: 4))
        let nine = SquadronWatchLayout.renderModes(count: 9, focused: 2)
        XCTAssertEqual(nine.filter { $0 == .live }.count, 1)
        XCTAssertEqual(nine[2], .live)
    }

    func testActionsDispatchTheRightCommands() {
        let card = SquadronMemberCard.make(member: member(), profile: nil, now: now)
        let actions = card.actions(project: "Commandem", noteText: "hello")
        XCTAssertEqual(actions, [.openChat(address: "claude@abc"), .openWorkspace(path: "/w/claude-4"),
                                 .sendNote(project: "Commandem", address: "claude@abc", text: "hello")])
        XCTAssertEqual(actions[2].announceArguments,
                       ["announce", "--to", "claude@abc", "--yes", "--", "Commandem", "hello"])
        XCTAssertNil(actions[0].announceArguments)
    }

    func testStripFiltersEscalationsToThisSquadron() {
        var sq = SquadronJSON(id: "sq-1")
        sq.members = [member()]
        let mine = AdmiralEscalation(id: "1", trigger: "T1", level: 1, project: "", subject: "lane stuck",
                                     evidence: "", since: "", sourceRef: "squadron:sq-1")
        let other = AdmiralEscalation(id: "2", trigger: "T1", level: 2, project: "", subject: "x",
                                      evidence: "", since: "", sourceRef: "squadron:sq-9")
        let strip = SquadronStrip.make(sq, escalations: [mine, other])
        XCTAssertEqual(strip.escalations, ["L1 lane stuck"])
        XCTAssertEqual(strip.progress, "0 of 1 members done")
        XCTAssertEqual(strip.currentTasks, ["claude-4: Build the view"])
    }

    @MainActor func testPollingRunsOffTheMainThread() async {
        let onMain = Locked<[Bool]>([])
        let detail = #"{"squadron":{"id":"sq-1","project":"P","members":[{"id":"a","task":"t"}]}}"#
        let admiral = #"{"admiral":{"state":"watching","escalations":[{"id":"e","level":1,"subject":"s","source_ref":"squadron:sq-1"}]}}"#
        let poller = SquadronExpandedPoller(project: "P", squadronID: "sq-1") { args in
            onMain.withValue { $0.append(Thread.isMainThread) }
            let out = args.first == "squadron" ? detail : admiral
            return CommandemExec.Result(ok: true, output: out, stderr: "", exitCode: 0)
        }
        await poller.refresh()
        XCTAssertEqual(poller.detail?.members.first?.id, "a")
        XCTAssertEqual(poller.escalations.count, 1)
        XCTAssertEqual(onMain.value.count, 2)
        XCTAssertFalse(onMain.value.contains(true), "the runner must not run on the main thread")
    }
}

private final class Locked<T>: @unchecked Sendable {
    private let lock = NSLock()
    private var v: T
    init(_ v: T) { self.v = v }
    var value: T { lock.lock(); defer { lock.unlock() }; return v }
    func withValue(_ f: (inout T) -> Void) { lock.lock(); f(&v); lock.unlock() }
}
