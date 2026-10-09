import XCTest
@testable import CommandemMenuBar

/// A "New conversation" pick is one-shot per launch. One persisted by an
/// EARLIER launch must not override the slot's recorded conversation -- the
/// dragged codex tab that reopened blank on every relaunch (owner 2026-10-08).
@MainActor
final class StaleFreshPickTests: XCTestCase {
    private let agent = "codex"
    private var slot = ""
    private var keys: [String] = []

    override func setUp() {
        super.setUp()
        let p = "stalefresh-\(UUID().uuidString.prefix(8))"
        slot = p + "\u{1}secondary"
        keys = ["commandem.chatPickByProvider.\(agent).\(slot)",
                "commandem.chatLiveSessionByPane.\(agent).\(slot)",
                "commandem.privacyMode.pane.\(slot)"]
    }

    override func tearDown() {
        keys.forEach { UserDefaults.standard.removeObject(forKey: $0) }
        super.tearDown()
    }

    /// Simulates a previous launch: the raw value is on disk but this process
    /// never chose it.
    private func persistStaleFresh() {
        UserDefaults.standard.set("fresh", forKey: keys[0])
    }

    func testStaleFreshWithRecordedSessionResumesIt() {
        persistStaleFresh()
        ChatLiveSessionPrefs.set("thread-1", for: "other", agent: agent, preferenceKey: slot)
        let pick = ChatPickPrefs.pick(for: slot, agent: agent, fallback: .fresh)
        XCTAssertEqual(pick, .auto)
        XCTAssertEqual(CommandemChat.resumeID(agent: agent, pick: pick, project: "other",
                                              preferenceKey: slot), "thread-1")
    }

    func testStaleFreshWithNothingRecordedStaysFresh() {
        persistStaleFresh()
        XCTAssertEqual(ChatPickPrefs.pick(for: slot, agent: agent), .fresh)
    }

    func testFreshChosenThisLaunchIsHonored() {
        ChatLiveSessionPrefs.set("thread-1", for: "other", agent: agent, preferenceKey: slot)
        ChatPickPrefs.setPick(.fresh, for: slot, agent: agent)
        XCTAssertEqual(ChatPickPrefs.pick(for: slot, agent: agent), .fresh)
    }

    func testStaleFreshInIncognitoPaneStaysFresh() {
        persistStaleFresh()
        ChatLiveSessionPrefs.set("thread-1", for: "other", agent: agent, preferenceKey: slot)
        guard let ephemeral = PrivacyMode.allCases.first(where: { $0.usesEphemeralRetention }) else {
            return XCTFail("no ephemeral privacy mode to test against")
        }
        PrivacyModePrefs.set(ephemeral, paneKey: slot)
        XCTAssertEqual(ChatPickPrefs.pick(for: slot, agent: agent), .fresh)
    }

    func testRepinMovesOnlyAPinStillOnTheOldID() {
        XCTAssertEqual(CommandemChat.repinned(.resume("old"), from: "old", to: "new"), .resume("new"))
        XCTAssertEqual(CommandemChat.repinned(.providerResume("codex", "old"), from: "old", to: "new"),
                       .providerResume("codex", "new"))
        XCTAssertNil(CommandemChat.repinned(.resume("mine"), from: "old", to: "new"))
        XCTAssertNil(CommandemChat.repinned(.auto, from: "old", to: "new"))
        XCTAssertNil(CommandemChat.repinned(.resume("old"), from: "old", to: ""))
    }
}
