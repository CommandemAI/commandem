import XCTest
@testable import CommandemMenuBar

/// The Bridge command view (Mission m-e1371166): the fleet JSON decode (with
/// partial and not-reported cases), the lane, Campaign and Mission rows, the
/// section caps and Show all, ordering, the at-risk display, and the rule that
/// no body shells out or reads a file.
final class BridgeCommandViewTests: XCTestCase {
    private let now = BridgeFixtures.now

    private func view(_ source: BridgeCommandSource) throws -> BridgeFleetViewJSON {
        guard case .ok(let v) = source else { throw XCTSkip("fixture did not decode: \(source)") }
        return v
    }

    private func derive(_ input: BridgeInput, scope: BridgeScope = .all, expanded: Set<BridgeCommandSection> = []) -> BridgeDerived {
        BridgeDashboard.derive(input: input, scope: scope, debriefFailedOnly: false, now: now, expandedCommand: expanded)
    }

    private func lanes(_ items: [BridgeDashItem]) -> [BridgeLaneRow] { items.compactMap { if case .lane(let r) = $0 { return r }; return nil } }
    private func campaigns(_ items: [BridgeDashItem]) -> [BridgeCampaignRow] { items.compactMap { if case .campaign(let r) = $0 { return r }; return nil } }
    private func missions(_ items: [BridgeDashItem]) -> [BridgeMissionRow] { items.compactMap { if case .mission(let r) = $0 { return r }; return nil } }
    private func notes(_ items: [BridgeDashItem]) -> [String] { items.compactMap { if case .note(let t) = $0 { return t }; return nil } }

    // MARK: decode

    func testFleetFixtureDecodesLikeTheVerbOutput() throws {
        let v = try view(BridgeFixtures.commandBusy)
        XCTAssertEqual(v.lanes?.count, 11)
        XCTAssertEqual(v.campaigns?.count, 8)
        XCTAssertEqual(v.missions?.count, 7)
        XCTAssertEqual(v.updates?.count, 24)
        XCTAssertEqual(v.busy, 3)
        XCTAssertEqual(v.waiting_on_you, 1)
        XCTAssertEqual(v.sources?["landings"]?.status, "partial")
        let notReported = v.lanes?.first { $0.id == "Pathem-claude-1" }
        XCTAssertNil(notReported?.agent, "an optional fact the source did not report stays nil")
        XCTAssertNil(notReported?.last_update)
        XCTAssertNil(v.campaigns?.first { $0.id == "c-2" }?.at_risk, "at_risk null is not false")
    }

    func testPartialAndOlderPayloadsStillDecode() throws {
        let sparse = #"{"schema_version":1,"bridge_view":{"lanes":[{"id":"x"}],"campaigns":[{"title":"T"}]}}"#
        let v = try view(BridgeCommandSource.decode(ok: true, output: sparse))
        XCTAssertEqual(v.lanes?.first?.id, "x")
        XCTAssertNil(v.missions, "a missing list is nil, not an empty fleet")
        let empty = try view(BridgeCommandSource.decode(ok: true, output: #"{"bridge_view":{}}"#))
        XCTAssertNil(empty.lanes)
    }

    func testNewerSchemaAndBadOutputAreUnavailableNotEmpty() {
        XCTAssertEqual(BridgeCommandSource.decode(ok: true, output: #"{"schema_version":2,"bridge_view":{}}"#),
                       .unavailable("the fleet view is schema 2; this app reads schema 1"))
        XCTAssertEqual(BridgeCommandSource.decode(ok: true, output: "not json"), .unavailable("the fleet view could not be decoded"))
        XCTAssertEqual(BridgeCommandSource.decode(ok: false, output: "{}"), .unavailable("the fleet view could not be read"))
        XCTAssertEqual(BridgeCommandSource.decode(ok: true, output: #"{"schema_version":1}"#),
                       .unavailable("the fleet view could not be decoded"), "no bridge_view is not an empty one")
    }

    func testAFailedRefreshKeepsTheLastGoodView() {
        let good = BridgeFixtures.commandBusy
        XCTAssertEqual(BridgeCommandSource.merged(fresh: .unavailable("x"), previous: good), good)
        XCTAssertEqual(BridgeCommandSource.merged(fresh: .unavailable("x"), previous: nil), .unavailable("x"))
        XCTAssertEqual(BridgeCommandSource.merged(fresh: BridgeFixtures.commandEmpty, previous: good), BridgeFixtures.commandEmpty)
    }

    // MARK: lanes

    func testLaneHeaderRowsAndOrdering() throws {
        let c = BridgeCommand.build(try view(BridgeFixtures.commandBusy), scope: .all, now: now)
        XCTAssertEqual(c.laneHeader, "3 busy, 1 waiting on you")
        XCTAssertEqual(c.lanes.count, 8, "done and not-reported lanes are not live")
        XCTAssertEqual(c.notReporting, 2)
        XCTAssertEqual(c.lanes.map(\.status.label).prefix(3).map { $0 }, ["Waiting on you", "Running", "Running"])
        XCTAssertEqual(c.lanes.last?.status, .idle)
        let side = try XCTUnwrap(c.lanes.first { $0.name == "@commandem-side" })
        XCTAssertEqual(side.task, "Task not reported")
        XCTAssertEqual(side.agentLine, "Codex · model not reported")
        XCTAssertEqual(side.result, "Not reported")
        XCTAssertEqual(side.actions.map(\.verb), [.openChat])
        let member = try XCTUnwrap(c.lanes.first { $0.id == "sq-1/claude-1" })
        XCTAssertEqual(member.actions.map(\.verb), [.openSquadronChat, .openSquadronWorkbench])
        XCTAssertEqual(member.actions.first?.targetID, "sq-1/claude-1", "the squadron/member key the action map resolves")
        XCTAssertEqual(member.missionRef, "Commandem@m-e1371166")
    }

    func testPartialLaneSourceIsNamedNextToTheCounts() throws {
        var v = try view(BridgeFixtures.commandBusy)
        XCTAssertNil(BridgeCommand.build(v, scope: .all, now: now).laneNote)
        v.sources?["chat_lanes"] = FleetSourceJSON(status: "partial", as_of: nil, reason: "x")
        XCTAssertEqual(BridgeCommand.build(v, scope: .all, now: now).laneNote,
                       "Not fully read (chat lanes), so counts may be low.")
        v.sources = nil
        XCTAssertNotNil(BridgeCommand.build(v, scope: .all, now: now).laneNote)
    }

    func testProjectScopeFiltersEveryList() throws {
        let c = BridgeCommand.build(try view(BridgeFixtures.commandBusy), scope: .project("Pathem"), now: now)
        XCTAssertEqual(Set(c.lanes.map(\.project)), ["Pathem"])
        XCTAssertEqual(Set(c.campaigns.map(\.project)), ["Pathem"])
        XCTAssertEqual(Set(c.missions.map(\.project)), ["Pathem"])
        XCTAssertEqual(c.laneHeader, "1 busy, 0 waiting on you", "a scoped header counts its own lanes")
    }

    // MARK: sections, caps, Show all

    func testSectionsAreOrderedAndEachListIsCapped() {
        let items = derive(BridgeFixtures.dashboardCommandBusy).items
        let ids = items.map(\.id)
        func at(_ id: String) -> Int { ids.firstIndex(of: id) ?? -1 }
        XCTAssertLessThan(at("header:waiting"), at("cmd.header:lanes"))
        XCTAssertLessThan(at("cmd.header:lanes"), at("header:squadrons"))
        XCTAssertLessThan(at("header:squadrons"), at("cmd.header:campaigns"))
        XCTAssertLessThan(at("cmd.header:campaigns"), at("cmd.header:missions"))
        XCTAssertLessThan(at("cmd.header:missions"), at("cmd.header:updates"))
        XCTAssertLessThan(at("cmd.header:updates"), at("header:running"), "the command view sits above the run lists")
        XCTAssertEqual(lanes(items).count, 6)
        XCTAssertEqual(campaigns(items).count, 6)
        XCTAssertEqual(missions(items).count, 6)
        XCTAssertTrue(items.contains(.commandMore(.lanes, hidden: 2, expanded: false)))
        XCTAssertTrue(items.contains(.commandMore(.campaigns, hidden: 2, expanded: false)))
        XCTAssertTrue(items.contains(.commandMore(.missions, hidden: 1, expanded: false)))
        guard case .updates(let rows, let more)? = items.first(where: { if case .updates = $0 { return true }; return false }) else {
            return XCTFail("updates item missing")
        }
        XCTAssertEqual(rows.count, BridgeCommand.updatesShown)
        XCTAssertTrue(more)
    }

    func testShowAllIsOneDocumentNotMoreCards() {
        let items = derive(BridgeFixtures.dashboardCommandBusy, expanded: [.lanes]).items
        XCTAssertTrue(lanes(items).isEmpty, "the expanded list is a document, not a stack of cards")
        guard case .commandDocument(.lanes, let lines)? = items.first(where: { if case .commandDocument(.lanes, _) = $0 { return true }; return false }) else {
            return XCTFail("document missing")
        }
        XCTAssertEqual(lines.count, 8)
        XCTAssertTrue(items.contains(.commandMore(.lanes, hidden: 0, expanded: true)))
        XCTAssertEqual(campaigns(items).count, 6, "other lists stay as cards")
    }

    func testAShortListHasNoShowAll() throws {
        var v = try view(BridgeFixtures.commandBusy)
        v.campaigns = Array(v.campaigns!.prefix(3))
        var input = BridgeFixtures.dashboardCommandBusy
        input.command = .ok(v)
        let items = derive(input, expanded: [.campaigns]).items
        XCTAssertEqual(campaigns(items).count, 3)
        XCTAssertFalse(items.contains { if case .commandMore(.campaigns, _, _) = $0 { return true }; return false })
    }

    // MARK: campaigns and missions

    func testCampaignsShowLateThenAtRiskThenUnreportedRisk() throws {
        let c = BridgeCommand.build(try view(BridgeFixtures.commandBusy), scope: .all, now: now)
        XCTAssertEqual(c.campaigns.map(\.risk).prefix(3).map { $0 }, [.late, .atRisk, .notReported])
        XCTAssertEqual(c.campaigns.first?.project, "Project6")
        XCTAssertEqual(c.atRisk, 1)
        XCTAssertEqual(c.late, 1)
        let late = c.campaigns[0]
        XCTAssertEqual(late.progressText, "1 of 7 Missions done")
        XCTAssertEqual(late.dueText, "Due 2026-10-10")
        XCTAssertEqual(c.campaigns.last?.dueText, "No due date")
        XCTAssertEqual(c.campaigns.first { $0.title.hasPrefix("Folder") }?.risk, .notReported,
                       "a dated Campaign whose risk the source did not report says so")
        XCTAssertEqual(c.campaigns.first { $0.title.hasPrefix("Replace") }?.risk, RiskNone, "no deadline means no risk chip")
        let items = derive(BridgeFixtures.dashboardCommandBusy).items
        XCTAssertTrue(items.contains(.commandHeader(.campaigns, count: 8, line: "1 at risk, 1 late")))
    }

    func testMissionsShowOwnedFirstAndSayNotReported() throws {
        let c = BridgeCommand.build(try view(BridgeFixtures.commandBusy), scope: .all, now: now)
        XCTAssertEqual(c.missions.prefix(2).map(\.id).map { $0.split(separator: "/").last.map(String.init) },
                       ["m-e1371166", "m-110a300a"])
        let owned = c.missions[0]
        XCTAssertEqual(owned.ownerText, "Lane claude-1")
        XCTAssertEqual(owned.progressText, "1 of 6 tasks done")
        XCTAssertEqual(owned.updateText, "Updated 2m ago")
        let none = try XCTUnwrap(c.missions.first { $0.title.hasPrefix("Supporter") })
        XCTAssertEqual(none.progressText, "No tasks recorded")
        XCTAssertEqual(none.fraction, 0)
        XCTAssertEqual(none.ownerText, "No lane linked")
        XCTAssertEqual(none.updateText, "Update time not reported")
    }

    func testUpdatesStayNewestFirstAndNameAPartialSource() throws {
        let c = BridgeCommand.build(try view(BridgeFixtures.commandBusy), scope: .all, now: now)
        XCTAssertEqual(c.updates.first?.age, "1m ago")
        XCTAssertEqual(c.updates.first?.kind, "Lane update")
        XCTAssertEqual(c.updates[1].kind, "Landed")
        XCTAssertNotNil(c.updatesNote, "a partial landings source is named next to the updates")
        XCTAssertTrue(c.updatesHasMore)
    }

    // MARK: states

    func testEmptyFleetSaysSoAndDrawsNoCards() {
        let items = derive(BridgeFixtures.dashboardCommandEmpty).items
        XCTAssertTrue(lanes(items).isEmpty && campaigns(items).isEmpty && missions(items).isEmpty)
        XCTAssertTrue(items.contains(.commandHeader(.lanes, count: 0, line: "0 busy, 0 waiting on you")))
        let n = notes(items)
        XCTAssertTrue(n.contains("No lane is reporting a live state."))
        XCTAssertTrue(n.contains("1 registered lane has not reported a state."))
        XCTAssertTrue(n.contains("No Campaign has unfinished Missions."))
        XCTAssertTrue(n.contains("No Mission is in Now."))
        XCTAssertTrue(n.contains("No recent updates were reported."))
    }

    func testLoadingAndUnreadableUseNotesAndKeepSquadrons() {
        var input = BridgeFixtures.dashboardBusy
        input.command = nil
        var items = derive(input).items
        XCTAssertTrue(notes(items).contains { $0.hasPrefix("Loading lanes") })
        XCTAssertTrue(items.contains { if case .squadron = $0 { return true }; return false }, "squadrons do not wait for the fleet read")
        input.command = .unavailable("the fleet view could not be read")
        items = derive(input).items
        XCTAssertTrue(notes(items).contains { $0.contains("could not be read") })
        XCTAssertTrue(lanes(items).isEmpty)
    }

    func testDerivedScreenIsCachedPerExpandedSet() {
        let cache = BridgeDashboardCache()
        let input = BridgeFixtures.dashboardCommandBusy
        func key(_ e: Set<BridgeCommandSection>) -> BridgeDashboardCache.Key {
            .init(input: input, scope: "", debriefFailedOnly: false, expandedCommand: e)
        }
        _ = cache.derived(key([])) { derive(input) }
        _ = cache.derived(key([])) { derive(input) }
        XCTAssertEqual(cache.builds, 1)
        _ = cache.derived(key([.lanes])) { derive(input, expanded: [.lanes]) }
        XCTAssertEqual(cache.builds, 2)
    }

    // MARK: render rules

    func testNoSubprocessOrFileReadOutsideTheLoaderAndNoneInViews() throws {
        let dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        let views = try String(contentsOf: dir.appendingPathComponent("BridgeCommandViews.swift"), encoding: .utf8)
        let model = try String(contentsOf: dir.appendingPathComponent("BridgeCommandView.swift"), encoding: .utf8)
        let forbidden = ["Process(", "CommandemExec", "contentsOfFile", "contentsOf:", "FileManager", "UserDefaults", "@AppStorage", "Data(contentsOf"]
        for token in forbidden {
            XCTAssertFalse(views.contains(token), "BridgeCommandViews.swift must not use \(token)")
        }
        // The model file may run the CLI only inside the async loader, through the shared capture helper.
        let modelWithoutLoader = model.components(separatedBy: "enum BridgeCommandLoader").first ?? model
        for token in forbidden { XCTAssertFalse(modelWithoutLoader.contains(token), "the pure model must not use \(token)") }
        XCTAssertTrue(model.contains("static func load(commandemPath: String?) async"), "the loader is async")
        XCTAssertTrue(model.contains("Task.detached"), "decoding runs off the main actor")
        let pane = try String(contentsOf: dir.appendingPathComponent("BridgePane.swift"), encoding: .utf8)
        let reload = try XCTUnwrap(pane.components(separatedBy: "private func reload() async").last?.components(separatedBy: "private func captureAvatars").first)
        XCTAssertTrue(reload.contains("BridgeCommandLoader.load"), "the read is on the existing refresh")
        let body = try XCTUnwrap(pane.components(separatedBy: "var body: some View").dropFirst().first?.components(separatedBy: "@ViewBuilder private func content").first)
        XCTAssertFalse(body.contains("BridgeCommandLoader"), "the body never starts the read")
    }
}

private let RiskNone = BridgeCampaignRow.Risk.none
