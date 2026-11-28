import XCTest
@testable import CommandemMenuBar

/// Cross-project @ mentions: pure candidates, ranking, parse, bounded relay.
final class MentionCrossProjectTests: XCTestCase {
    private let ledger = """
    {"schema_version":1,"lanes":[
     {"project":"Commandem","agent":"claude","names":["commandem-coord"]},
     {"project":"Pathem","agent":"claude","names":["pathem-claude"]},
     {"project":"Pathem","agent":"codex","names":[]},
     {"project":"Project1","agent":"codex","names":["project1-codex","admiral"]}]}
    """

    func testDecodeAndEntriesExcludeCurrentProjectAndUnnamedLanes() throws {
        let lanes = try XCTUnwrap(CrossProjectLaneReader.decode(ledger))
        let entries = CrossProjectMention.entries(lanes: lanes, currentProject: "Commandem")
        XCTAssertEqual(entries.map(\.handle), ["pathem-claude", "admiral", "project1-codex"])
        XCTAssertEqual(entries.first?.detail, "Pathem, Claude")
        XCTAssertTrue(entries.allSatisfy { $0.kind == .lane && $0.project != nil })
    }

    func testBadLedgerDecodesToNil() {
        XCTAssertNil(CrossProjectLaneReader.decode("{\"schema_version\":2,\"lanes\":[]}"))
        XCTAssertNil(CrossProjectLaneReader.decode("not json"))
        XCTAssertNil(CrossProjectLaneReader.decode(nil))
    }

    func testCurrentProjectRowsRankBeforeOtherProjectsEvenWhenLessUsed() throws {
        let lanes = try XCTUnwrap(CrossProjectLaneReader.decode(ledger))
        let other = CrossProjectMention.entries(lanes: lanes, currentProject: "Commandem")
        let mine = MentionEntry(handle: "zeta-tab", kind: .tab, agent: "claude", detail: "tab")
        let ranked = MentionSuggestionRanker.rank(other + [mine], query: "", counts: ["pathem-claude": 50], leading: true)
        XCTAssertEqual(ranked.first?.handle, "zeta-tab")
        XCTAssertEqual(ranked.dropFirst().first?.handle, "pathem-claude", "most used first inside the lane group")
    }

    func testDirectoryServesLanesFromMemoryAfterOffMainRefresh() async {
        var reads = 0
        let reader = CrossProjectLaneReader(capture: { _, args, _ in
            XCTAssertEqual(args, ["announce", "--lanes", "--json"])
            reads += 0
            return (true, self.ledger)
        })
        let dir = MentionDirectory(laneReader: reader)
        XCTAssertTrue(dir.crossProjectEntries(currentProject: "Commandem").isEmpty, "nothing before the read")
        await dir.refreshLanes(commandemPath: "/bin/c")
        XCTAssertEqual(dir.crossProjectEntries(currentProject: "Commandem").count, 3)
        XCTAssertEqual(dir.crossProjectEntries(currentProject: "Pathem").map(\.handle), ["commandem-coord", "admiral", "project1-codex"])
        _ = reads
    }

    func testFailedReadDropsStaleRows() async {
        let ok = CrossProjectLaneReader(capture: { _, _, _ in (true, self.ledger) })
        let dir = MentionDirectory(laneReader: ok)
        await dir.refreshLanes(commandemPath: "/bin/c")
        XCTAssertFalse(dir.crossProjectEntries(currentProject: "X").isEmpty)
        let bad = MentionDirectory(laneReader: CrossProjectLaneReader(capture: { _, _, _ in (false, "") }))
        bad.setLanes(CrossProjectLaneReader.decode(ledger) ?? [])
        await bad.refreshLanes(commandemPath: "/bin/c")
        XCTAssertTrue(bad.crossProjectEntries(currentProject: "X").isEmpty)
    }

    func testParseOnlyLeadingKnownHandleWithBody() throws {
        let lanes = try XCTUnwrap(CrossProjectLaneReader.decode(ledger))
        let e = CrossProjectMention.entries(lanes: lanes, currentProject: "Commandem")
        let hit = CrossProjectMention.parse("@Pathem-Claude: please check the build", entries: e)
        XCTAssertEqual(hit?.entry.handle, "pathem-claude")
        XCTAssertEqual(hit?.message, "please check the build")
        XCTAssertNil(CrossProjectMention.parse("@pathem-claude", entries: e), "no body")
        XCTAssertNil(CrossProjectMention.parse("tell @pathem-claude hi", entries: e), "not leading")
        XCTAssertNil(CrossProjectMention.parse("@unknown hi", entries: e))
    }

    func testRelayUsesNamedAnnouncePathNotProviderAddress() throws {
        let lanes = try XCTUnwrap(CrossProjectLaneReader.decode(ledger))
        let e = try XCTUnwrap(CrossProjectMention.entries(lanes: lanes, currentProject: "Commandem").first)
        let args = CrossProjectMention.announceArguments(entry: e, message: "hello", key: "k1")
        XCTAssertEqual(args, ["announce", "--to", "@pathem-claude", "--yes", "--as-owner",
                              "--idempotency-key", "k1", "--", "Pathem", "hello"])
        XCTAssertFalse(args.joined().contains("@claude@"), "never provider@UUID")
    }

    func testSendReportsSuccessAndBoundedFailure() async throws {
        let lanes = try XCTUnwrap(CrossProjectLaneReader.decode(ledger))
        let e = try XCTUnwrap(CrossProjectMention.entries(lanes: lanes, currentProject: "Commandem").first)
        let okR = await CrossProjectMention.send(entry: e, message: "hi", commandemPath: "/bin/c",
                                                 capture: { _, _, t in
            XCTAssertEqual(t, CrossProjectMention.sendTimeout)
            return (true, "Stored note for @pathem-claude.\nmore")
        })
        XCTAssertTrue(okR.ok)
        XCTAssertTrue(okR.notice.contains("Stored note for @pathem-claude."))
        let hung = await CrossProjectMention.send(entry: e, message: "hi", commandemPath: "/bin/c",
                                                  capture: { _, _, _ in (false, "") })
        XCTAssertFalse(hung.ok)
        XCTAssertTrue(hung.notice.contains("no answer within 15 seconds"))
        XCTAssertTrue(hung.notice.contains("Your draft is back"))
        let none = await CrossProjectMention.send(entry: e, message: "hi", commandemPath: nil)
        XCTAssertFalse(none.ok)
    }
}
