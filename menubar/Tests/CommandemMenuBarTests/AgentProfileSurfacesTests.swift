import XCTest
@testable import CommandemMenuBar

/// Profile names on the surfaces that cannot hold a face inline (tabs show a
/// face; the Bridge lanes and squadron documents carry the name in text). The
/// Go verb owns identity; these prove the app matches, words and loads it
/// without leaving the one-document rule or the main thread.
final class AgentProfileSurfacesTests: XCTestCase {
    private func rows(_ json: String) throws -> [AgentProfileRow] {
        struct E: Decodable { var profiles: [AgentProfileRow] }
        return try JSONDecoder().decode(E.self, from: Data(json.utf8)).profiles
    }

    private let fixture = """
    {"profiles":[
     {"id":"lane-a","name":"Skipper","picture":{"kind":"robot"},"tags":{"agent":"claude","role":"builder"},"ring":"busy","record":{"squadrons":1,"tasks_done":0,"tasks_failed":0,"checks_reported":0},"kind":"squadron_member"},
     {"id":"chat:0123456789ab","name":"Kestrel","picture":{"kind":"robot"},"tags":{"agent":"codex"},"ring":"idle","project":"Commandem","record":{"squadrons":0,"tasks_done":0,"tasks_failed":0,"checks_reported":0},"kind":"chat_lane","preference_key":"Commandem\\u0001tab:2","address":"codex@b1"}
    ]}
    """

    // MARK: tabs

    func testTabShowsProfileNameAndKeepsTheCaptionInTheHover() throws {
        let row = try XCTUnwrap(rows(fixture).last)
        let plain = ChatTabStrip.items(ids: [1], agent: { _ in "codex" }, busy: { _ in false })
        XCTAssertEqual(plain[0].displayTitle, "Chat 1", "no profile: the caption stands")
        XCTAssertNil(plain[0].profile)
        let named = ChatTabStrip.items(ids: [1], agent: { _ in "codex" }, busy: { _ in false },
                                       profile: { _ in ChatTabStrip.Item.Profile(row: row) })
        XCTAssertEqual(named[0].displayTitle, "Kestrel")
        XCTAssertTrue(named[0].helpText.hasPrefix("Kestrel (chat:0123456789ab)\nAgent: codex"), named[0].helpText)
        XCTAssertTrue(named[0].helpText.hasSuffix(plain[0].helpText), "the old hover text is kept after the profile")
    }

    func testTabProfileIsFoundByProjectAndTabKeyOnly() throws {
        let index = AgentNameIndex(rows: try rows(fixture))
        XCTAssertEqual(index.tab(project: "Commandem", preferenceKey: "Commandem\u{1}tab:2")?.name, "Kestrel")
        XCTAssertNil(index.tab(project: "Commandem", preferenceKey: "Commandem\u{1}tab:3"))
        XCTAssertNil(index.tab(project: "Other", preferenceKey: "Commandem\u{1}tab:2"))
    }

    @MainActor func testChipPaintsTheFaceNotTheProviderMark() throws {
        let row = try XCTUnwrap(rows(fixture).last)
        let withFace = ChatTabStrip.items(ids: [1], agent: { _ in "codex" }, busy: { _ in false },
                                          profile: { _ in ChatTabStrip.Item.Profile(row: row) })[0]
        let without = ChatTabStrip.items(ids: [1], agent: { _ in "codex" }, busy: { _ in false })[0]
        func chip(_ item: ChatTabStrip.Item) -> ChatTabChipView {
            ChatTabChipView(item: item, selected: false, closable: false, paneKey: "", canStartDrag: false,
                            accent: .systemBlue, style: ToolbarChromeStyle.allCases[0])
        }
        let a = chip(withFace), b = chip(without)
        XCTAssertNotNil(a.identityImageForTesting)
        XCTAssertFalse(a.identityImageForTesting === b.identityImageForTesting, "a profile changes the identity image")
    }

    // MARK: Bridge text

    func testSquadronDocumentCarriesTheNameAndStaysOneDocument() throws {
        let member = BridgeFixtures.squadronMember(id: "lane-a", task: "Review the pickup rule")
        let squadron = try XCTUnwrap(BridgeFixtures.squadron(id: "sq-12345678", title: "Fixture", members: [member], summary: "{}"))
        let index = AgentNameIndex(rows: try rows(fixture))
        let plain = BridgePlan.squadronPlan(squadron, runs: [], stopWithoutAsking: false)
        let named = BridgePlan.squadronPlan(squadron, runs: [], stopWithoutAsking: false, names: index)
        XCTAssertNil(plain.members[0].displayName)
        XCTAssertEqual(named.members[0].displayName, "Skipper (lane-a)")
        for header in [true, false] {
            let text = String(BridgeDoc.squadronText(named, now: BridgeFixtures.now, columns: 65, expanded: true,
                                                     includeHeader: header).characters)
            XCTAssertTrue(text.contains("Skipper (lane-a)"), "header=\(header): \(text)")
            let bare = String(BridgeDoc.squadronText(plain, now: BridgeFixtures.now, columns: 65, expanded: true,
                                                     includeHeader: header).characters)
            XCTAssertFalse(bare.contains("Skipper"))
            XCTAssertTrue(bare.contains("lane-a"), "without a profile the id stands")
        }
        // Through the section builder the whole region is still ONE attributed document.
        var input = BridgeInput()
        input.squadrons = [squadron]
        input.profiles = try rows(fixture)
        let doc = BridgeDoc.build(plan: BridgePlan.plan(input: input, scope: .all), now: BridgeFixtures.now, width: 700,
                                  expandedSquadrons: ["sq-12345678"])
        XCTAssertTrue(String(doc.text.characters).contains("Skipper (lane-a)"))
        XCTAssertEqual(doc.rowsShown, 1)
        XCTAssertFalse(doc.truncated)
    }

    func testLaneRowsAreNamedForSquadronMembersAndChatLanesOnly() throws {
        let view: BridgeFleetViewJSON
        if case .ok(let v) = BridgeFixtures.commandBusy { view = v } else { return XCTFail("fixture") }
        var fleet = view
        fleet.lanes = (view.lanes ?? []) + [FleetLaneJSON(id: "sq-9/lane-a", kind: "squadron_member", name: "lane-a",
                                                           project: "Commandem", status: "running")]
        let named = BridgeCommand.build(fleet, scope: .all, now: BridgeFixtures.now,
                                        names: AgentNameIndex(rows: try rows(fixture)))
        let byID = Dictionary(uniqueKeysWithValues: named.lanes.map { ($0.id, $0) })
        XCTAssertEqual(byID["sq-9/lane-a"]?.shownName, "Skipper (lane-a)")
        XCTAssertEqual(byID["codex@b1"]?.shownName, "Kestrel (@commandem-side)", "a chat lane matches by its current address")
        XCTAssertTrue(byID["codex@b1"]?.documentLine.hasPrefix("Kestrel (@commandem-side) ·") ?? false)
        XCTAssertTrue(byID["codex@b1"]?.tagHelp?.contains("Agent: codex") ?? false, "tags stay on hover")
        XCTAssertEqual(byID["sq-1/claude-1"]?.shownName, "claude-1", "no profile: the lane keeps its own name")
        XCTAssertNil(byID["sq-1/claude-1"]?.tagHelp)
        let bare = BridgeCommand.build(fleet, scope: .all, now: BridgeFixtures.now)
        XCTAssertEqual(bare.lanes.map(\.shownName), bare.lanes.map(\.name))
    }

    // MARK: loading

    final class Calls: @unchecked Sendable {
        private let lock = NSLock()
        private(set) var args: [[String]] = []
        private(set) var mainThread: [Bool] = []
        func record(_ a: [String]) { lock.lock(); args.append(a); mainThread.append(Thread.isMainThread); lock.unlock() }
    }

    @MainActor func testLoaderReadsOnceOffTheMainThread() async throws {
        let calls = Calls()
        let json = fixture
        let got = await AgentProfileLoader.load(run: { a in
            calls.record(a)
            return .init(ok: true, output: json, stderr: "", exitCode: 0)
        })
        XCTAssertEqual(calls.args, [["profile", "ls", "--json"]], "one call, not one per row")
        XCTAssertEqual(calls.mainThread, [false], "the read runs off the main thread")
        XCTAssertEqual(got?.map(\.name), ["Skipper", "Kestrel"])
    }

    @MainActor func testLoaderFailureAndBadJSONAreNilSoNamesAreKept() async {
        let failed = await AgentProfileLoader.load(run: { _ in .init(ok: false, output: "", stderr: "x", exitCode: 1) })
        XCTAssertNil(failed)
        let bad = await AgentProfileLoader.load(run: { _ in .init(ok: true, output: "not json", stderr: "", exitCode: 0) })
        XCTAssertNil(bad)
    }

    @MainActor func testDirectoryServesTabsFromTheLoadedRows() throws {
        let dir = AgentProfileDirectory()
        XCTAssertNil(dir.row(project: "Commandem", preferenceKey: "Commandem\u{1}tab:2"))
        dir.update(try rows(fixture))
        XCTAssertEqual(dir.row(project: "Commandem", preferenceKey: "Commandem\u{1}tab:2")?.name, "Kestrel")
    }
}
