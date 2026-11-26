import XCTest
@testable import CommandemMenuBar

/// Profile names on the surfaces that cannot hold a face inline (chat tabs keep their own
/// caption and icon; the Bridge lanes and squadron documents carry the name in text). The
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

    /// Chat tabs keep their own caption, icon and hover even when a profile
    /// exists for the lane; names and faces live in Bots and on the Bridge.
    @MainActor func testTabKeepsItsCaptionAndIconWhenAProfileExists() throws {
        let rowsLoaded = try rows(fixture)
        let dir = AgentProfileDirectory.shared
        dir.update(rowsLoaded)
        defer { dir.update([]) }
        let items = ChatTabStrip.items(ids: [1], agent: { _ in "codex" }, busy: { _ in false })
        XCTAssertEqual(items[0].displayTitle, "Chat 1", "the caption stands")
        XCTAssertFalse(items[0].helpText.contains("Kestrel"), items[0].helpText)
        XCTAssertFalse(items[0].helpText.contains("chat:0123456789ab"), items[0].helpText)
        let chip = ChatTabChipView(item: items[0], selected: false, closable: false, paneKey: "", canStartDrag: false,
                                   accent: .systemBlue, style: ToolbarChromeStyle.allCases[0])
        let plain = ChatTabStrip.items(ids: [1], agent: { _ in "codex" }, busy: { _ in false })[0]
        let plainChip = ChatTabChipView(item: plain, selected: false, closable: false, paneKey: "", canStartDrag: false,
                                        accent: .systemBlue, style: ToolbarChromeStyle.allCases[0])
        XCTAssertEqual(chip.identityImageForTesting?.size, plainChip.identityImageForTesting?.size, "provider mark, not a face")
        XCTAssertEqual(items[0].helpText, plain.helpText)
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
}
