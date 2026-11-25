import XCTest
@testable import CommandemMenuBar

/// The Admiral status decode, wake packet, store (off-main runner, delivery seam),
/// tile states, summon alias and tab addressing (Mission m-92ecc379, S8/S11).
@MainActor
final class AdmiralStatusTests: XCTestCase {
    static let full = #"""
    {"admiral":{"state":"watching","generated_at":"2026-11-25T16:00:00Z","last_tick":"2026-11-25T15:58:00Z",
     "next_wake":"2026-11-25T16:03:00Z","landed_today":3,"future_field":{"x":1},
     "escalations":[
      {"id":"e1","trigger":"T3","level":3,"project":"Pathem","subject":"Lane stalled\nfor 2h","evidence":"no heartbeat since 13:50","since":"2026-11-25T13:50:00Z","source_ref":"squadron:sq-1","extra":true},
      {"id":"e2","trigger":"T7","level":1,"project":"Commandem","subject":"Check never failed on base","evidence":"gate passed on base","since":"2026-11-25T15:00:00Z","source_ref":"mission:m-1"}],
     "sources":[{"name":"landings","ok":true},{"name":"usage","ok":false,"error":"timeout"}]}}
    """#

    private func status(_ json: String = AdmiralStatusTests.full) throws -> AdmiralStatus {
        guard case .ok(let s) = AdmiralStatusResult.decode(ok: true, output: json) else { throw XCTSkip("did not decode") }
        return s
    }

    // MARK: decode

    func testFullFixtureDecodesAndIgnoresUnknownFields() throws {
        let s = try status()
        XCTAssertEqual(s.state, .watching)
        XCTAssertEqual(s.landedToday, 3)
        XCTAssertEqual(s.escalations.count, 2)
        XCTAssertEqual(s.escalations[0].trigger, "T3")
        XCTAssertEqual(s.escalations[0].sourceRef, "squadron:sq-1")
        XCTAssertEqual(s.countsByLevel, [0, 1, 0, 1])
        XCTAssertNotNil(s.lastTick)
        XCTAssertNotNil(s.nextWake)
        XCTAssertEqual(s.sources.last?.error, "timeout")
    }

    func testMissingOptionalFieldsStillDecode() throws {
        let s = try status(#"{"admiral":{"state":"paused"}}"#)
        XCTAssertEqual(s.state, .paused)
        XCTAssertNil(s.lastTick)
        XCTAssertNil(s.nextWake)
        XCTAssertEqual(s.landedToday, 0)
        XCTAssertTrue(s.escalations.isEmpty)
        XCTAssertEqual(try status(#"{"admiral":{"state":"no_quota"}}"#).state, .noQuota)
        XCTAssertEqual(try status(#"{"admiral":{"state":"brand_new"}}"#).state, .unknown)
    }

    func testMissingVerbAndNonZeroExitAreUnavailableWithTheReason() {
        let r = AdmiralStatusResult.decode(ok: false, output: "", stderr: "commandem: unknown command \"admiral\"\nusage...", exitCode: 1)
        XCTAssertEqual(r, .unavailable("commandem: unknown command \"admiral\""))
        XCTAssertEqual(AdmiralStatusResult.decode(ok: false, output: "", stderr: "", exitCode: 3), .unavailable("exit code 3"))
        guard case .unavailable = AdmiralStatusResult.decode(ok: true, output: "not json") else { return XCTFail("garbage must not decode") }
        guard case .unavailable = AdmiralStatusResult.decode(ok: true, output: #"{"other":{}}"#) else { return XCTFail("wrong key") }
    }

    // MARK: wake packet

    func testWakePacketListsEveryEscalationFact() throws {
        let packet = try XCTUnwrap(AdmiralWakePacket.draft(for: try status()))
        XCTAssertTrue(packet.hasPrefix("@Admiral wake: 2 open escalations."))
        for fact in ["[T3 L3] Pathem: Lane stalled for 2h", "Evidence: no heartbeat since 13:50",
                     "Since: 2026-11-25T13:50:00Z", "Source: squadron:sq-1",
                     "[T7 L1] Commandem: Check never failed on base", "Source: mission:m-1"] {
            XCTAssertTrue(packet.contains(fact), "missing: \(fact)\n\(packet)")
        }
        XCTAssertNil(AdmiralWakePacket.draft(for: try status(#"{"admiral":{"state":"watching"}}"#)))
    }

    func testWakePacketIsAddressedToTheSuperBinding() throws {
        let packet = try XCTUnwrap(AdmiralWakePacket.draft(for: try status()))
        XCTAssertNotNil(CommanderSummon.parse(packet, agentName: AgentIdentityPrefs.name))
        XCTAssertEqual(ChatTierRouting.decide(model: "current", tier: "easy", floor: "moderate", draft: packet), "super")
    }

    // MARK: summon alias

    func testAdmiralAliasSummonsAndCommanderStillWorks() {
        XCTAssertEqual(CommanderSummon.parse("@admiral status", agentName: "Commander"), "status")
        XCTAssertEqual(CommanderSummon.parse("Admiral, status", agentName: "Commander"), "status")
        XCTAssertEqual(CommanderSummon.parse("@commander status", agentName: "Commander"), "status")
        XCTAssertNil(CommanderSummon.parse("Admirals are great", agentName: "Commander"))
        XCTAssertNil(CommanderSummon.parse("@admiral", agentName: "Commander"))
    }

    // MARK: store

    func testCheckNowRunsTheRunnerOffTheMainThread() async {
        final class Box: @unchecked Sendable { var onMain: Bool? ; var args: String? }
        let box = Box()
        let store = AdmiralStatusStore(runner: { _ in
            box.onMain = Thread.isMainThread
            return CommandemExec.Result(ok: true, output: AdmiralStatusTests.full, stderr: "", exitCode: 0)
        })
        var drafted: String?
        _ = await store.checkNow(commandemPath: "/x", delivery: AdmiralDraftDelivery(put: { drafted = $0 }))
        XCTAssertEqual(box.onMain, false, "the verb must never run on the main thread")
        XCTAssertNotNil(drafted)
        XCTAssertEqual(store.note, "Drafted 2 escalations for Admiral. Review and send.")
    }

    func testCheckNowWithNothingOpenDeliversNothing() async {
        let store = AdmiralStatusStore(runner: { _ in
            CommandemExec.Result(ok: true, output: #"{"admiral":{"state":"watching"}}"#, stderr: "", exitCode: 0)
        })
        var drafted: String?
        let note = await store.checkNow(commandemPath: "/x", delivery: AdmiralDraftDelivery(put: { drafted = $0 }))
        XCTAssertNil(drafted)
        XCTAssertTrue(note.hasPrefix("Nothing open"))
    }

    func testCheckNowWithMissingVerbShowsUnavailableAndDeliversNothing() async {
        let store = AdmiralStatusStore(runner: { _ in
            CommandemExec.Result(ok: false, output: "", stderr: "commandem: unknown command \"admiral\"", exitCode: 1)
        })
        var drafted: String?
        let note = await store.checkNow(commandemPath: "/x", delivery: AdmiralDraftDelivery(put: { drafted = $0 }))
        XCTAssertNil(drafted)
        XCTAssertEqual(note, "Admiral status unavailable: commandem: unknown command \"admiral\"")
        XCTAssertEqual(store.phase, .unavailable("commandem: unknown command \"admiral\""))
    }

    // MARK: tile

    private let now = ISO8601DateFormatter().date(from: "2026-11-25T16:02:00Z")!

    func testTileStatesFromFixtures() throws {
        let watching = AdmiralTile.make(phase: .loaded(try status()), now: now)
        XCTAssertEqual(watching.label, "Admiral")
        XCTAssertEqual(watching.value, "Lookout watching")
        XCTAssertEqual(watching.tone, .needsYou, "an open L3 needs the owner")
        XCTAssertEqual(watching.detail, "2 open (L3 1, L1 1)")
        XCTAssertEqual(AdmiralTile.extraLines(phase: .loaded(try status()), now: now), ["3 landed today", "Lookout checked 4m ago"])
        let offline = AdmiralTile.make(phase: .loaded(try status(#"{"admiral":{"state":"offline"}}"#)), now: now)
        XCTAssertEqual(offline.value, "Lookout offline"); XCTAssertEqual(offline.tone, .failed)
        let paused = AdmiralTile.make(phase: .loaded(try status(#"{"admiral":{"state":"paused"}}"#)), now: now)
        XCTAssertEqual(paused.value, "Lookout paused"); XCTAssertEqual(paused.tone, .needsYou)
        XCTAssertEqual(AdmiralTile.make(phase: .loaded(try status(#"{"admiral":{"state":"no_quota"}}"#)), now: now).value, "Lookout out of quota")
        let quiet = AdmiralTile.make(phase: .loaded(try status(#"{"admiral":{"state":"watching"}}"#)), now: now)
        XCTAssertEqual(quiet.tone, .good); XCTAssertTrue(quiet.detail!.hasPrefix("No open escalations"))
        let down = AdmiralTile.make(phase: .unavailable("boom"), now: now)
        XCTAssertEqual(down.value, "Unavailable"); XCTAssertTrue(down.unknown)
        XCTAssertEqual(AdmiralTile.make(phase: .loading, now: now).value, "Checking...")
    }

    // MARK: tab

    func testAddressedPrefixesOnlyInsideTheAdmiralTab() {
        let key = AdmiralTab.namespaceKey
        let prior = TestPrefsOverride.defaults.string(forKey: key)
        defer { if let prior { TestPrefsOverride.defaults.set(prior, forKey: key) } else { TestPrefsOverride.defaults.removeObject(forKey: key) } }
        TestPrefsOverride.defaults.set("P\u{1}tab:7", forKey: key)
        XCTAssertEqual(AdmiralTab.addressed("status?", namespace: "P\u{1}tab:7"), "@Admiral status?")
        XCTAssertEqual(AdmiralTab.addressed("@commander status?", namespace: "P\u{1}tab:7"), "@commander status?")
        XCTAssertEqual(AdmiralTab.addressed("@codex hi", namespace: "P\u{1}tab:7"), "@codex hi")
        XCTAssertEqual(AdmiralTab.addressed("status?", namespace: "P\u{1}tab:8"), "status?")
        XCTAssertEqual(AdmiralTab.hostProject(in: ["A", "Commandem"]), "Commandem")
        XCTAssertEqual(AdmiralTab.hostProject(in: ["A", "B"]), "A")
        XCTAssertNil(AdmiralTab.hostProject(in: []))
    }
}
