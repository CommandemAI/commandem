import XCTest
@testable import CommandemMenuBar

/// Mission m-8ec4342f: the project Overview agent tracker. Pure fixtures: no
/// subprocess, file or support-directory access.
final class AgentTrackerTests: XCTestCase {
    private let now = ISO8601DateFormatter().date(from: "2026-11-25T12:00:00Z")!

    private func slots(_ names: [String]) -> [WorkbenchSlotJSON] {
        names.map { WorkbenchSlotJSON(agent: $0, branch: "agent/\($0)", dir: "/w/\($0)") }
    }

    private func squadrons(_ members: String, open: Bool = true) -> [SquadronJSON] {
        let json = #"{"squadrons":[{"id":"sq-1","project":"P","open":\#(open),"members":[\#(members)]}]}"#
        return try! JSONDecoder().decode(SquadronListJSON.self, from: Data(json.utf8)).squadrons
    }

    private func member(_ id: String, status: String = "running", staleness: String = "fresh", task: String? = "Build the thing",
                        chat: String? = nil, commit: String? = nil, grade: String? = nil, silent: Int = 30,
                        model: String? = "sonnet", extra: String = "") -> String {
        func q(_ s: String?) -> String { s.map { "\"\($0)\"" } ?? "null" }
        let last = commit.map { #","last_commit":{"sha":"abc","subject":"\#($0)","at":"2026-11-25T09:00:00Z"}"# } ?? ""
        let g = grade.map { #","grade":{"state":"x","label":"\#($0)"}"# } ?? ""
        return #"{"id":"\#(id)","agent":"claude","model":\#(q(model)),"task":\#(q(task)),"status":"\#(status)","staleness":"\#(staleness)","silent_seconds":\#(silent),"workbench_dir":"/w/\#(id)","chat_address":\#(q(chat)),"heartbeat_at":"2026-11-25T11:59:00Z"\#(last)\#(g)\#(extra)}"#
    }

    private func lanes(_ json: String) -> [ProjectDashboardSnapshot.TrackerRow] {
        try! JSONDecoder().decode([ProjectDashboardSnapshot.TrackerRow].self, from: Data(json.utf8))
    }

    private func lane(_ id: String, state: String, owned: Bool = true, lastTurn: String? = "2026-11-25T11:00:00Z") -> String {
        #"{"kind":"lane","id":"\#(id)","agent":"codex","model":null,"account":null,"state":"\#(state)","live_verified":false,"app_owned_state":\#(owned),"last_turn_end":\#(lastTurn.map { "\"\($0)\"" } ?? "null"),"current_task":null,"recorded_task":null,"run_id":null,"session_id":null,"last_completed":null,"actions":{"open":{"available":false,"reason":"r"},"steer":{"available":false,"reason":"r"},"stop":{"available":false,"reason":"r"}}}"#
    }

    private func tracker(_ w: [WorkbenchSlotJSON], _ s: [SquadronJSON] = [], lanes l: [ProjectDashboardSnapshot.TrackerRow]? = []) -> AgentTracker {
        let r = AgentTrackerBuilder.build(workbenches: .ok(w), squadrons: .ok(s), lanes: l, now: now)
        guard case .ok(let t) = r else { XCTFail("expected a tracker"); return AgentTracker(rows: [], slotTotal: nil, busy: 0, waiting: 0) }
        return t
    }

    // MARK: slot count

    func testSlotCountCountsRunningSlotsOnly() {
        let t = tracker(slots(["claude-1", "claude-2", "claude-3"]),
                        squadrons(member("claude-1") + "," + member("claude-2", status: "done")))
        XCTAssertEqual(t.slotTotal, 3)
        XCTAssertEqual(t.busy, 1)
        XCTAssertEqual(t.headline, "1 of 3 slots busy")
    }

    func testSingularSlotHeadline() {
        XCTAssertEqual(tracker(slots(["claude-1"])).headline, "0 of 1 slot busy")
    }

    func testUnreadableWorkbenchListSaysSlotsNotReportedNotZero() {
        let r = AgentTrackerBuilder.build(workbenches: .unavailable("x"), squadrons: .ok([]),
                                          lanes: lanes("[" + lane("claude@a", state: "busy") + "]"), now: now)
        guard case .ok(let t) = r else { return XCTFail() }
        XCTAssertNil(t.slotTotal)
        XCTAssertEqual(t.headline, "Slots not reported")
        XCTAssertEqual(t.rows.count, 1)
    }

    func testEveryDataSourceFailingIsUnavailableNotEmpty() {
        let r = AgentTrackerBuilder.build(workbenches: .unavailable("workbench down"), squadrons: .unavailable("s"), lanes: nil, now: now)
        XCTAssertEqual(r.reason, "workbench down")
    }

    // MARK: rows

    func testRunningSlotShowsCurrentTaskAgentAndModel() {
        let t = tracker(slots(["claude-1"]), squadrons(member("claude-1", task: "Design the tab")))
        let row = t.rows[0]
        XCTAssertEqual(row.status, .running)
        XCTAssertEqual(row.currentLine, "Design the tab")
        XCTAssertEqual(row.agentLine, "Claude, sonnet")
    }

    func testMissingModelAndTaskAreNotReportedNotGuessed() {
        let t = tracker(slots(["claude-1"]), squadrons(member("claude-1", task: nil, model: nil)))
        XCTAssertEqual(t.rows[0].currentLine, "Task not reported")
        XCTAssertEqual(t.rows[0].agentLine, "Claude, model unknown", "it beat, so it started; the model is genuinely unknown")
    }

    // MARK: model text states

    func testModelStatesNotStartedStartedUnknownAndKnown() {
        XCTAssertEqual(LaneModelText.notStarted, "default model (not yet started)")
        XCTAssertEqual(LaneModelText.unknown, "model unknown")
        XCTAssertEqual(LaneModelText.text(model: nil, started: false), "default model (not yet started)")
        XCTAssertEqual(LaneModelText.text(model: "", started: true), "model unknown")
        XCTAssertEqual(LaneModelText.text(model: "opus", started: false), "opus", "a reported model wins over state")
    }

    func testSlotWithNoLaneIsNotStarted() {
        XCTAssertEqual(tracker(slots(["codex-2"])).rows[0].agentLine, "Codex, default model (not yet started)")
    }

    func testStartedLaneWithNoModelIsUnknownNotNotStarted() {
        // The fixture member has a heartbeat, so it started.
        let t = tracker(slots(["claude-1"]), squadrons(member("claude-1", model: nil)))
        XCTAssertEqual(t.rows[0].agentLine, "Claude, model unknown")
    }

    func testSlotRowShowsModelFromChatLedgerWhenTheMemberHasNone() {
        let t = AgentTrackerBuilder.build(
            workbenches: .ok(slots(["claude-1"])),
            squadrons: .ok(squadrons(member("claude-1", chat: "claude@abc", model: nil))),
            lanes: [], chatModels: ["claude@abc": "claude-sonnet-5-5"], now: now)
        guard case .ok(let tr) = t else { return XCTFail() }
        XCTAssertEqual(tr.rows[0].model, "claude-sonnet-5-5")
        XCTAssertEqual(tr.rows[0].agentLine, "Claude, claude-sonnet-5-5")
    }

    func testLedgerDecodesOptionalModelAndIgnoresMissing() throws {
        let json = #"[{"pid":1,"lstart":"x","project":"P","agent":"claude","address":"a@1","model":"m1"},{"pid":2,"lstart":"y","project":"P","agent":"claude","address":"a@2"}]"#
        let entries = try JSONDecoder().decode([ChatProcessLedger.Entry].self, from: Data(json.utf8))
        XCTAssertEqual(ChatProcessLedger.models(in: entries), ["a@1": "m1"])
    }

    func testSlotWithNoLaneIsIdleWithNothingInvented() {
        let row = tracker(slots(["codex-2"]))
            .rows[0]
        XCTAssertEqual(row.status, .idle)
        XCTAssertEqual(row.currentLine, "Not reported")
        XCTAssertEqual(row.lastLine, "Not reported")
        XCTAssertEqual(row.agent, "Codex")
    }

    func testStatusLineDoesNotRepeatTheLabel() {
        let rows = tracker(slots(["claude-1", "claude-2"]),
                           squadrons(member("claude-1", status: "waiting_owner") + "," + member("claude-2", staleness: "stale", silent: 600))).rows
        XCTAssertTrue(rows.map(\.statusLine).contains("Waiting on you"))
        XCTAssertTrue(rows.map(\.statusLine).contains("Stale: No update for 10m"))
    }

    func testStaleMemberIsStaleWithSilentMinutes() {
        let row = tracker(slots(["claude-1"]), squadrons(member("claude-1", staleness: "stale", silent: 1500))).rows[0]
        XCTAssertEqual(row.status, .stale)
        XCTAssertEqual(row.statusNote, "No update for 25m")
        XCTAssertTrue(row.currentLine.hasSuffix("(last report)"))
    }

    func testWaitingStates() {
        let rows = tracker(slots(["claude-1", "claude-2"]),
                           squadrons(member("claude-1", status: "waiting_build_slot") + "," + member("claude-2", status: "waiting_owner"))).rows
        XCTAssertEqual(rows.map(\.status), [.waiting, .waiting])
        XCTAssertEqual(Set(rows.compactMap(\.statusNote)), ["Waiting for a build slot", "Waiting on you"])
    }

    func testLastTaskCarriesAgeAndResultOrSaysResultNotReported() {
        let a = tracker(slots(["claude-1"]), squadrons(member("claude-1", status: "done", commit: "fix(ui): tile", grade: "Verified"))).rows[0]
        XCTAssertEqual(a.currentLine, "Nothing running")
        XCTAssertEqual(a.lastLine, "fix(ui): tile, 3h ago (Verified)")
        let b = tracker(slots(["claude-1"]), squadrons(member("claude-1", commit: "fix(ui): tile"))).rows[0]
        XCTAssertEqual(b.lastLine, "fix(ui): tile, 3h ago (result not reported)")
        let c = tracker(slots(["claude-1"]), squadrons(member("claude-1"))).rows[0]
        XCTAssertEqual(c.lastLine, "Not reported")
    }

    func testAppOwnedLaneStateOverridesReportedStatus() {
        let sq = squadrons(member("claude-1", chat: "claude@a"))
        let busy = tracker(slots(["claude-1"]), sq, lanes: lanes("[" + lane("claude@a", state: "idle") + "]")).rows[0]
        XCTAssertEqual(busy.status, .idle, "a verified idle lane beats a heartbeat that says running")
        let waiting = tracker(slots(["claude-1"]), sq, lanes: lanes("[" + lane("claude@a", state: "awaiting-approval") + "]")).rows[0]
        XCTAssertEqual(waiting.status, .waiting)
        // Not owned by the app: the lane state is not trusted, the report stands.
        let unowned = tracker(slots(["claude-1"]), sq, lanes: lanes("[" + lane("claude@a", state: "idle", owned: false) + "]")).rows[0]
        XCTAssertEqual(unowned.status, .running)
    }

    func testUnmatchedChatLaneIsARowButNotASlot() {
        let t = tracker(slots(["claude-1"]), [], lanes: lanes("[" + lane("codex@z", state: "busy") + "]"))
        XCTAssertEqual(t.rows.count, 2)
        XCTAssertEqual(t.slotTotal, 1)
        XCTAssertEqual(t.busy, 0, "a chat lane is not a workbench slot")
        let laneRow = try! XCTUnwrap(t.rows.first { !$0.isSlot })
        XCTAssertEqual(laneRow.status, .running)
        XCTAssertTrue(laneRow.opensProjectChat)
        XCTAssertEqual(laneRow.lastLine, "Last turn 1h ago")
    }

    func testClosedSquadronAndLeftMembersAreIgnored() {
        let closed = tracker(slots(["claude-1"]), squadrons(member("claude-1"), open: false))
        XCTAssertEqual(closed.rows[0].status, .idle)
        let left = tracker(slots(["claude-1"]), squadrons(member("claude-1", extra: #","left_at":"2026-11-25T11:00:00Z""#)))
        XCTAssertEqual(left.rows[0].status, .idle)
    }

    func testLinksGoThroughBridgeActionsWithSquadronMemberKey() {
        let row = tracker(slots(["claude-1"]), squadrons(member("claude-1", chat: "claude@a"))).rows[0]
        XCTAssertEqual(row.actions.map(\.verb), [.openSquadronChat, .openSquadronWorkbench])
        XCTAssertEqual(row.actions.map(\.targetID), ["sq-1/claude-1", "sq-1/claude-1"])
        var ctx = BridgeActionContext()
        ctx.register(squadrons(member("claude-1", chat: "claude@a"))[0])
        if case .revealSquadronWorkbench(let p) = BridgeActionMap.effect(verb: .openSquadronWorkbench, id: "sq-1/claude-1", context: ctx) {
            XCTAssertEqual(p, "/w/claude-1")
        } else { XCTFail("workbench link must resolve to a reveal") }
    }

    func testOrderingPutsRunningBeforeIdle() {
        let t = tracker(slots(["claude-1", "claude-2", "claude-3"]),
                        squadrons(member("claude-3") + "," + member("claude-2", staleness: "stale")))
        XCTAssertEqual(t.rows.map(\.status), [.running, .stale, .idle])
    }

    // MARK: cap

    func testSixCardsThenShowAll() {
        let names = (1...9).map { "claude-\($0)" }
        let t = tracker(slots(names))
        XCTAssertEqual(t.visible(expanded: false).count, 6)
        XCTAssertEqual(t.hiddenCount, 3)
        XCTAssertEqual(t.visible(expanded: true).count, 9)
        XCTAssertEqual(OverviewCardCap.visible(Array(0..<10), expanded: false).count, 6)
        XCTAssertEqual(OverviewCardCap.hidden(10), 4)
    }

    // MARK: decoding and the render rule

    func testWorkbenchAndSquadronDecodeFromVerbJSON() {
        let w = AgentTrackerLoader.decodeWorkbenches(ok: true, output: #"{"project":"P","workbenches":[{"agent":"claude-1","branch":"b","dir":"/d","trunk":"main","dirty":true,"ahead":0,"behind":3,"summary":"3 behind"}]}"#)
        XCTAssertEqual(w.value?.first?.behind, 3)
        XCTAssertNotNil(AgentTrackerLoader.decodeWorkbenches(ok: false, output: "").reason)
        XCTAssertNotNil(AgentTrackerLoader.decodeSquadrons(ok: true, output: "not json").reason)
    }

    func testNoSubprocessOrFileReadInTheViewBodies() throws {
        let dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        for name in ["AgentTracker.swift", "OverviewNeedsCards.swift"] {
            var text = try String(contentsOf: dir.appendingPathComponent(name), encoding: .utf8)
            // The loader is the only part allowed to start a process; cut it out.
            if let a = text.range(of: "// MARK: - Loader (off main)"), let b = text.range(of: "// MARK: - View") {
                text.removeSubrange(a.lowerBound..<b.lowerBound)
            }
            for banned in ["Process()", "CommandemExec", "contentsOfFile", "FileManager", "Data(contentsOf", "UserDefaults"] {
                XCTAssertFalse(text.contains(banned), "\(name) must not use \(banned) outside the loader")
            }
        }
    }
}
