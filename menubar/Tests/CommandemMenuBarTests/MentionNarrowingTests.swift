import AppKit
import XCTest
@testable import CommandemMenuBar

/// Owner report 2026-12-03: in the Admiral chat '@commandem-claude' kept the
/// one row that matched '@c', and '@admiral' was never listed. Pure sources
/// plus the text view's token range; no window, no process.
@MainActor
final class MentionNarrowingTests: XCTestCase {
    private var suite = ""
    private var defaults: UserDefaults!
    private var previous: UserDefaults?

    override func setUp() {
        super.setUp()
        suite = "commandem-mention-narrowing-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suite)!
        previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults   // no Admiral namespace stored
    }

    override func tearDown() {
        TestPrefsOverride.active = previous
        defaults.removePersistentDomain(forName: suite)
        super.tearDown()
    }

    private func directory() -> MentionDirectory {
        let d = MentionDirectory()
        d.setLanes([
            MentionLane(project: "Commandem", agent: "claude", names: ["commandem-claude-1"]),
            MentionLane(project: "Commandem", agent: "claude", names: ["commandem-claude-2"]),
            MentionLane(project: "Commandem", agent: "codex", names: ["commandem-codex-1"]),
            MentionLane(project: "Commandem", agent: "claude", names: ["admiral"]),
            MentionLane(project: "Pathem", agent: "claude", names: ["pathem-claude"]),
        ])
        return d
    }

    private func list(_ d: MentionDirectory, _ query: String, insideAdmiral: Bool) -> [String] {
        let all = d.allEntries(project: "Commandem", commander: "commander", agents: MentionRoute.agents,
                               insideAdmiral: insideAdmiral)
        return MentionSuggestionRanker.rank(all, query: query, counts: [:], leading: true).map(\.handle)
    }

    // Hypothesis 1: the token range stops at '-' so the query freezes.
    func testTokenRangeKeepsTheWholeHyphenatedName() {
        let tv = ComposerTextView(frame: NSRect(x: 0, y: 0, width: 300, height: 40))
        for text in ["@commandem-claude", "@commandem-claude-1", "@a_b.c"] {
            tv.string = text
            tv.setSelectedRange(NSRange(location: (text as NSString).length, length: 0))
            XCTAssertEqual(tv.rangeForUserCompletion, NSRange(location: 0, length: (text as NSString).length), text)
        }
    }

    // Hypothesis 2: the Admiral list has no commandem-* lanes.
    func testAdmiralListNarrowsAcrossHyphensAndKeepsHostLanes() {
        let d = directory()
        XCTAssertEqual(list(d, "commandem-claude", insideAdmiral: true), ["commandem-claude-1", "commandem-claude-2"])
        XCTAssertEqual(list(d, "commandem-claude-1", insideAdmiral: true), ["commandem-claude-1"])
        let c = list(d, "c", insideAdmiral: true)
        XCTAssertTrue(c.contains("commandem-codex-1") && c.contains("commandem-claude-1") && c.contains("claude")
                      && c.contains("codex"), "\(c)")
        XCTAssertFalse(c.contains("commander"), "@commander is a hidden alias, never listed")
        XCTAssertTrue(c.allSatisfy { $0.lowercased().hasPrefix("c") })
    }

    func testAdmiralListExcludesItself() {
        let d = directory()
        XCTAssertFalse(list(d, "", insideAdmiral: true).contains("admiral"))
        XCTAssertFalse(list(d, "adm", insideAdmiral: true).contains("admiral"))
    }

    func testOtherChatsStillExcludeTheirOwnProjectsLanes() {
        let d = directory()
        XCTAssertFalse(list(d, "commandem", insideAdmiral: false).contains("commandem-claude-1"))
    }

    // Admiral entry: no stored namespace, ordinary chat. ONE entry: @commander is a hidden alias.
    func testAdmiralIsListedInANormalChatEvenBeforeItsChatIsCreated() {
        XCTAssertFalse(AdmiralTab.chatExists)
        let e = MentionCommands.entries(commander: "Commander", agents: [])
        XCTAssertEqual(e.filter { $0.handle.lowercased() == "admiral" }.count, 1)
        XCTAssertEqual(e.first { $0.handle == "admiral" }?.detail, "Summon the Admiral here")
        XCTAssertFalse(e.contains { $0.handle.lowercased() == "commander" }, "the old name is not offered")
    }

    func testAdmiralIsHiddenInsideTheAdmiral() {
        let e = MentionCommands.entries(commander: "Commander", agents: [], insideAdmiral: true)
        XCTAssertFalse(e.contains { $0.handle.lowercased() == "admiral" || $0.handle.lowercased() == "commander" })
    }

    func testEitherDefaultNameYieldsOneEntry() {
        for name in ["Admiral", "Commander", "commander"] {
            let e = MentionCommands.entries(commander: name, agents: [])
            XCTAssertEqual(e.filter { $0.detail.contains("Admiral") && $0.kind == .command && $0.leadingOnly }.count, 1, name)
        }
    }

    func testACustomNameIsStillOffered() {
        let e = MentionCommands.entries(commander: "Rex", agents: [])
        XCTAssertTrue(e.contains { $0.handle == "Rex" })
        XCTAssertTrue(e.contains { $0.handle == "admiral" })
    }
}
