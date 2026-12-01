import XCTest
@testable import CommandemMenuBar

/// Mission m-8ec4342f: project Bridge Overview tiles, needs-you actions, News
/// badge, Control and Checks tiles. Values come from fixture JSON only.
final class ProjectBridgeTilesTests: XCTestCase {
    private let now = ISO8601DateFormatter().date(from: "2026-11-25T12:00:00Z")!

    private func rows(_ items: String) -> [ProjectDashboardSnapshot.TrackerRow] {
        try! JSONDecoder().decode([ProjectDashboardSnapshot.TrackerRow].self, from: Data(items.utf8))
    }
    private func tracker(kind: String, id: String, state: String, live: Bool = false, owned: Bool? = nil) -> String {
        #"{"kind":"\#(kind)","id":"\#(id)","agent":"claude","model":null,"account":null,"state":"\#(state)","live_verified":\#(live),"app_owned_state":\#(owned.map(String.init) ?? "null"),"current_task":null,"recorded_task":null,"run_id":null,"session_id":null,"last_completed":null,"actions":{"open":{"available":false,"reason":"r"},"steer":{"available":false,"reason":"r"},"stop":{"available":false,"reason":"r"}}}"#
    }
    private func receipt(_ id: String, outcome: String, at: String) -> OverviewReceipt {
        let json = #"{"project":"P","task":"t","reason":"done","run_id":"\#(id)","finished_at":"\#(at)","agent":"claude","verdict":{"outcome":"\#(outcome)","gate_state":"passed","gate_source":"verify_command","note":null}}"#
        return try! JSONDecoder().decode(OverviewReceipt.self, from: Data(json.utf8))
    }
    private func need(_ kind: String, ref: String = "1795541064-e7426dda73a2") -> OverviewNeed {
        OverviewNeed(id: kind + ref, kind: kind, title: "t", detail: nil, ref: ref, created: nil)
    }

    // MARK: row 1

    func testWorkTilesFromFixtureJSON() {
        let t = OverviewWorkTiles.make(
            tracker: rows("[" + [tracker(kind: "run", id: "r1", state: "executing", live: true),
                                 tracker(kind: "run", id: "r2", state: "executing", live: false),
                                 tracker(kind: "run", id: "r3", state: "queued"),
                                 tracker(kind: "run", id: "r4", state: "queued"),
                                 tracker(kind: "lane", id: "l1", state: "busy", owned: true),
                                 tracker(kind: "lane", id: "l2", state: "idle", owned: true)].joined(separator: ",") + "]"),
            trackerWhy: "", needs: .ok([need("plan"), need("approval", ref: "x")]),
            receipts: .ok([receipt("a", outcome: "failed", at: "2026-11-25T08:00:00Z"),
                           receipt("b", outcome: "failed", at: "2026-11-23T08:00:00Z"),
                           receipt("c", outcome: "verified", at: "2026-11-25T09:00:00Z")]),
            project: "P", now: now)
        XCTAssertEqual(t.map(\.label), ["Waiting on you", "Running", "Queued", "Failed in 24h"])
        XCTAssertEqual(t.map(\.value), ["2", "2", "2", "1"], "unverified-alive run is not Running; old failure is outside 24h")
        XCTAssertEqual(t[0].tone, .needsYou)
        XCTAssertEqual(t[3].tone, .failed)
    }

    func testUnreadSourcesAreUnknownNeverZero() {
        let t = OverviewWorkTiles.make(tracker: nil, trackerWhy: "saved data stale", needs: .unavailable("no list"),
                                       receipts: .unavailable("no receipts"), project: "P", now: now)
        XCTAssertEqual(t.map(\.value), ["Unknown", "Unknown", "Unknown", "Unknown"])
        XCTAssertTrue(t.allSatisfy(\.unknown))
        XCTAssertEqual(t[1].detail, "saved data stale")
    }

    func testMeasuredZerosAreQuietZeros() {
        let t = OverviewWorkTiles.make(tracker: [], trackerWhy: "", needs: .ok([]), receipts: .ok([]), project: "P", now: now)
        XCTAssertEqual(t.map(\.value), ["0", "0", "0", "0"])
        XCTAssertTrue(t.allSatisfy { OverviewTilePresentation.isQuiet($0) })
        XCTAssertTrue(t.allSatisfy { !$0.unknown })
    }

    func testModelCarriesBothRowsAndDropsAgentJobsAndTokensTiles() {
        let sample = ProjectOverviewSnapshotData.samples(now: now)[0]
        let m = ProjectOverviewModel.make(sample.inputs, now: now)
        XCTAssertEqual(m.workTiles.count, 4)
        XCTAssertEqual(m.repoTiles.map(\.id), ["checks", "uncommitted", "sync", "missions"])
        XCTAssertFalse((m.workTiles + m.repoTiles).contains { ["runs", "tokens"].contains($0.id) })
    }

    // MARK: tokens header

    func testTokensHeaderSaysMostlyCacheReadsOnlyWhenMeasured() {
        func tok(_ share: String?) -> OverviewSource<OverviewTokens> {
            .ok(OverviewTokens(total: 2_000_000, perAgent: [], cacheReadShare: share, claudeEstUSD: nil, notRead: []))
        }
        XCTAssertEqual(OverviewTokensHeader.make(tok("93%")).subtitle, "mostly cache reads")
        XCTAssertEqual(OverviewTokensHeader.make(tok("20%")).subtitle, "20% cache reads")
        XCTAssertNil(OverviewTokensHeader.make(tok(nil)).subtitle)
        XCTAssertEqual(OverviewTokensHeader.make(.unavailable("x")).value, "Unknown")
    }

    // MARK: needs-you actions

    func testCardActionsAreBridgeVerbsOnValidRunIDsOnly() {
        XCTAssertEqual(need("plan").cardActions.map(\.verb), [.approve, .stop])
        XCTAssertEqual(need("blocked").cardActions.map(\.verb), [.stop])
        XCTAssertEqual(need("failedRun").cardActions.map(\.verb), [.retry])
        XCTAssertEqual(need("killed").cardActions.map(\.verb), [.retry])
        XCTAssertTrue(need("approval").cardActions.isEmpty)
        XCTAssertTrue(need("plan", ref: "not a run").cardActions.isEmpty)
        var priv = need("plan"); priv.isPrivacyRecovery = true
        XCTAssertTrue(priv.cardActions.isEmpty)
        // The mapping is the one the fleet Bridge uses.
        let ctx = BridgeActionContext()
        XCTAssertEqual(BridgeActionMap.effect(verb: .stop, id: "r", context: ctx), .cli(["kill", "--run", "r"], success: "Run stopped"))
        XCTAssertEqual(BridgeActionMap.effect(verb: .approve, id: "r", context: ctx), .cli(["approve", "--run", "r"], success: "Plan approved"))
        XCTAssertTrue(need("plan").cardActions.allSatisfy(\.confirm))
    }

    // MARK: News badge

    func testNewsBadgeText() {
        XCTAssertNil(NewsBadge.text(0))
        XCTAssertEqual(NewsBadge.text(3), "3")
        XCTAssertEqual(NewsBadge.text(240), "99+")
        XCTAssertEqual(NewsBadge.accessibilityLabel(title: "News", count: 3), "News, 3 unread")
        XCTAssertEqual(NewsBadge.accessibilityLabel(title: "News", count: 0), "News")
    }

    func testNavStripNoLongerPutsTheBareNumberInTheVisibleTitle() throws {
        let dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        let text = try String(contentsOf: dir.appendingPathComponent("ProjectNavStrip.swift"), encoding: .utf8)
        XCTAssertTrue(text.contains("NewsCountBadge(count: newsBadge)"))
        XCTAssertFalse(text.contains("Text(label(entry))"))
    }

    // MARK: Control and Checks tiles

    private func state(check: ControlCheck? = nil, deploy: ControlDeploy? = nil, run: String = "", failed: Set<ControlField> = []) -> ControlPaneState {
        var s = ControlPaneState(hasManifest: true)
        s.manifest = ControlManifest(runCommand: run, deployCommand: "", checkCommand: "x")
        s.check = check; s.deploy = deploy; s.failed = failed
        return s
    }

    func testControlTiles() {
        let t = ControlTiles.control(state(check: ControlCheck(ok: false, failing: ["lint"], startedAt: now.addingTimeInterval(-7200), passing: 2),
                                           deploy: ControlDeploy(at: now.addingTimeInterval(-86_400), ok: true, version: "1.2.0"), run: "make run"),
                                     runningPID: 42, now: now)
        XCTAssertEqual(t.map(\.label), ["Process", "Last check", "Last deploy"])
        XCTAssertEqual(t.map(\.value), ["Running", "Failing", "Shipped"])
        XCTAssertEqual(t[1].detail, "2h ago")
        XCTAssertEqual(t[2].detail, "1.2.0 \u{00B7} 1d ago")
        XCTAssertEqual(ControlTiles.control(state(run: "make run"), runningPID: nil, now: now)[0].value, "Stopped")
        XCTAssertEqual(ControlTiles.control(state(), runningPID: nil, now: now).map(\.value), ["None", "None", "None"])
    }

    func testProcessTileIsUnknownWhenTheManifestReadFailed() {
        // The row beneath the tiles says "Couldn't load"; the tile must not say "None".
        let t = ControlTiles.control(state(failed: [.manifest]), runningPID: nil, now: now)
        XCTAssertEqual(t[0].value, "Unknown")
        XCTAssertTrue(t[0].unknown)
        // A running process is known even when the manifest read failed.
        XCTAssertEqual(ControlTiles.control(state(failed: [.manifest]), runningPID: 7, now: now)[0].value, "Running")
    }

    func testControlTilesNotReadYetAndFailedReads() {
        XCTAssertEqual(ControlTiles.control(nil, runningPID: nil, now: now).map(\.value), ["...", "...", "..."])
        let failed = ControlTiles.control(state(failed: [.check, .deploy]), runningPID: nil, now: now)
        XCTAssertEqual(failed.map(\.value), ["None", "Unknown", "Unknown"])
        // A failed read that kept the previous good value shows that value, not Unknown.
        let kept = ControlTiles.control(state(check: ControlCheck(ok: true, failing: [], startedAt: now), failed: [.check]), runningPID: nil, now: now)
        XCTAssertEqual(kept[1].value, "Passing")
    }

    func testChecksTiles() {
        let t = ControlTiles.checks(state(check: ControlCheck(ok: false, failing: ["lint", "vet", "fmt"], startedAt: now.addingTimeInterval(-600), passing: 4)), now: now)
        XCTAssertEqual(t.map(\.label), ["Passing", "Failing", "Unknown", "Last run"])
        XCTAssertEqual(t.map(\.value), ["4", "3", "0", "10m ago"])
        XCTAssertEqual(t[1].detail, "lint, vet +1")
        XCTAssertEqual(ControlTiles.checks(nil, now: now).map(\.value), ["...", "...", "...", "..."])
        XCTAssertEqual(ControlTiles.checks(state(failed: [.check]), now: now).map(\.value), Array(repeating: "Unknown", count: 4))
        XCTAssertEqual(ControlTiles.checks(state(), now: now).map(\.value), Array(repeating: "None", count: 4))
        // A cached state from before `passing` existed does not invent a count.
        XCTAssertEqual(ControlTiles.checks(state(check: ControlCheck(ok: true, failing: [], startedAt: now)), now: now)[0].value, "Unknown")
    }

    // MARK: Newest gate across sources (Mission m-8440db10)

    private func gateJSON(_ gates: [(String, String, TimeInterval, Int?, Int?)]) -> Data {
        let f = ISO8601DateFormatter()
        let rows = gates.map { g -> String in
            var s = #"{"source":"\#(g.0)","state":"\#(g.1)","started_at":"\#(f.string(from: now.addingTimeInterval(-g.2)))""#
            if let p = g.3 { s += #","passed":\#(p)"# }
            if let x = g.4 { s += #","failed":\#(x)"# }
            return s + "}"
        }.joined(separator: ",")
        let old = f.string(from: now.addingTimeInterval(-70 * 86400))
        return Data(#"{"report":{"results":[{"name":"build","ok":true},{"name":"vet","ok":true},{"name":"gofmt","ok":true}],"started_at":"\#(old)"},"gates":[\#(rows)]}"#.utf8)
    }

    func testFreshNightlyIsTheNewestGateAndNamesItsSource() throws {
        let c = try XCTUnwrap(ControlLogic.parseCheck(gateJSON([("nightly", "passing", 3 * 3600, nil, nil), ("check", "stale", 70 * 86400, 3, 0)])))
        XCTAssertEqual(c.source, "nightly")
        XCTAssertTrue(c.ok)
        XCTAssertFalse(c.stale)
        let t = ControlTiles.checks(state(check: c), now: now)
        XCTAssertEqual(t.map(\.value), ["Passed", "0", "0", "3h ago"])
        XCTAssertEqual(t[3].detail, "nightly")
        XCTAssertEqual(ControlLogic.checkLine(c, now: now), "Passing \u{00B7} 3h ago, nightly")
    }

    func testOnlyStaleGatesShowStaleNeverPassing() throws {
        let c = try XCTUnwrap(ControlLogic.parseCheck(gateJSON([("check", "stale", 70 * 86400, 3, 0)])))
        XCTAssertTrue(c.stale)
        XCTAssertFalse(c.ok)
        XCTAssertTrue(c.failing.isEmpty)
        let t = ControlTiles.checks(state(check: c), now: now)
        XCTAssertEqual(t[0].value, "Stale")
        XCTAssertEqual(t[0].tone, .needsYou)
        XCTAssertNotEqual(t[0].value, "3")
        XCTAssertEqual(t[3].value, "70d ago")
        XCTAssertEqual(t[3].detail, "check, older than 7 days")
        XCTAssertEqual(ControlTiles.control(state(check: c), runningPID: nil, now: now)[1].value, "Stale")
    }

    func testMixedGatesNewestWinsEvenWhenFailingAndOlderPassIsIgnored() throws {
        let c = try XCTUnwrap(ControlLogic.parseCheck(gateJSON([
            ("slot-run", "failing", 600, nil, nil), ("nightly", "passing", 20 * 3600, nil, nil), ("pre-push", "stale", 9 * 86400, nil, nil)])))
        XCTAssertEqual(c.source, "slot-run")
        XCTAssertFalse(c.ok)
        XCTAssertEqual(c.failing, ["test run"])
        let t = ControlTiles.checks(state(check: c), now: now)
        XCTAssertEqual(t.map(\.value), ["0", "Failed", "0", "10m ago"])
        XCTAssertEqual(t[1].detail, "test run")
    }

    func testNeverRanCheckStillShowsOtherGates() throws {
        let f = ISO8601DateFormatter()
        let json = #"{"report":null,"gates":[{"source":"pre-push","state":"passing","started_at":"\#(f.string(from: now.addingTimeInterval(-7200)))"}]}"#
        guard case .value(let c) = ControlLogic.readCheck(ok: true, output: json) else { return XCTFail("gates alone must read as a value") }
        XCTAssertEqual(c.source, "pre-push")
        XCTAssertTrue(c.ok)
        XCTAssertEqual(ControlTiles.checks(state(check: c), now: now)[3].detail, "pre-push")
        // No report and no gates is still "never ran".
        XCTAssertEqual(ControlLogic.readCheck(ok: true, output: #"{"report":null,"gates":[]}"#), .absent)
    }

    func testOlderBinaryWithoutGatesKeepsTheStoredReportBehavior() throws {
        let data = Data(#"{"report":{"results":[{"name":"build","ok":true}],"started_at":"2026-01-01T00:00:00Z"}}"#.utf8)
        let c = try XCTUnwrap(ControlLogic.parseCheck(data))
        XCTAssertNil(c.source)
        XCTAssertEqual(c.passing, 1)
    }

    func testControlAndChecksShareOneCheckValueThroughTheCache() {
        let good = ControlCheck(ok: true, failing: [], startedAt: now, passing: 3)
        let next = ControlLogic.applying(check: .value(good), to: state(run: "make run"))
        XCTAssertEqual(ControlTiles.control(next, runningPID: nil, now: now)[1].value, "Passing")
        XCTAssertEqual(ControlTiles.checks(next, now: now)[0].value, "3")
        // A failed re-read keeps the last good check and flags it; it never reads as none.
        let kept = ControlLogic.applying(check: .failed, to: next)
        XCTAssertEqual(kept.check, good)
        XCTAssertTrue(kept.failed.contains(.check))
        XCTAssertNil(ControlLogic.applying(check: .absent, to: next).check)
    }

    func testOpenInChatPlacesADraftAndNeverSends() {
        var drafts: [String] = [], shown = 0
        ChecksChatHandoff.place(project: "P", failing: ["lint"], setDraft: { drafts.append($0) }, showChat: { shown += 1 })
        XCTAssertEqual(drafts.count, 1)
        XCTAssertTrue(drafts[0].contains("lint"))
        XCTAssertEqual(shown, 1)
        // Source guard: the pane only tees pendingDraft; it has no send path.
        let dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        let text = (try? String(contentsOf: dir.appendingPathComponent("ProjectBridgeTiles.swift"), encoding: .utf8)) ?? ""
        XCTAssertTrue(text.contains("pendingDraft = text"))
        for banned in [".send(", "submit(", "sendMessage", "enqueue"] { XCTAssertFalse(text.contains(banned), banned) }
    }
}
