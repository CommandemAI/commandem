import XCTest
@testable import CommandemMenuBar

/// A "New conversation" pick is one-shot per launch. One persisted by an
/// EARLIER launch must not override the slot's recorded conversation -- the
/// dragged codex tab that reopened blank on every relaunch (owner 2026-10-08).
// ISOLATION: ChatPickPrefs/ChatLiveSessionPrefs/PrivacyModePrefs have no
// injectable `defaults` parameter -- routed through TestPrefsOverride into a
// per-test isolated suite instead of racing other `swift test` processes on
// the real, shared UserDefaults.standard domain.
@MainActor
final class StaleFreshPickTests: XCTestCase {
    private let agent = "codex"
    private var slot = ""
    private var keys: [String] = []
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-stale-fresh-pick-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
        let p = "stalefresh-\(UUID().uuidString.prefix(8))"
        slot = p + "\u{1}secondary"
        keys = ["commandem.chatPickByProvider.\(agent).\(slot)",
                "commandem.chatLiveSessionByPane.\(agent).\(slot)",
                "commandem.privacyMode.pane.\(slot)"]
    }

    override func tearDown() {
        keys.forEach { defaults.removeObject(forKey: $0) }
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    /// Simulates a previous launch: the raw value is on disk but this process
    /// never chose it.
    private func persistStaleFresh() {
        defaults.set("fresh", forKey: keys[0])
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

// repinPick wrote only to UserDefaults; a LIVE ProjectViewState for the same
// pane kept its stale in-memory chatPick, which got written back to disk the
// next time anything reassigned it -- undoing the repin a turn or two later
// (field trace, chat_events.log 2026-10-09: RESUME-REPIN a7ecfd87->dfd9ee3e,
// then PICK-SET dfd9ee3e->a7ecfd87 24s later with no user action).
// ISOLATION: see StaleFreshPickTests' header comment.
final class RepinLiveStateTests: XCTestCase {
    @MainActor
    func testRepinUpdatesALiveViewStateNotOnlyDisk() async throws {
        let pane = "repin-live-\(UUID().uuidString.prefix(8))"
        let keys = ["commandem.chatPickByProvider.claude.\(pane)"]
        let suiteName = "commandem-repin-live-state-test-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        addTeardownBlock { @MainActor in
            keys.forEach { defaults.removeObject(forKey: $0) }
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }

        // Simulate the pane already being open with the OLD id pinned, exactly
        // as it would be while the user is looking at it.
        let live = ChatRegistry.shared.viewState(project: pane, key: pane)
        live.chatPick = .resume("old-id")
        XCTAssertNil(ChatRegistry.shared.existingViewState(key: "not-" + pane),
                     "the non-creating lookup must not fabricate a state for an unrelated key")

        let chat = CommandemChat()
        chat.registryPreferenceKey = pane
        chat.registryProject = pane
        chat.start(commandemPath: "/nonexistent/commandem-\(UUID().uuidString)",
                   project: pane, mode: "default", resume: "old-id", model: "default", agent: "claude")
        chat.handle(Data(#"{"event":"hello","resumed":"new-id"}"#.utf8))

        XCTAssertEqual(live.chatPick, .resume("new-id"),
                       "the live pane's in-memory pick must move with the persisted repin")
        XCTAssertEqual(ChatPickPrefs.pick(for: pane, agent: "claude"), .resume("new-id"))

        // The regression itself: something later reassigns chatPick to the
        // (now matching) current value -- must be a no-op, not a redundant
        // persist that could race a second repin.
        let before = defaults.string(forKey: keys[0])
        live.chatPick = .resume("new-id")
        XCTAssertEqual(defaults.string(forKey: keys[0]), before,
                       "a same-value reassignment must not re-persist")
    }

    @MainActor
    func testRepinNeverClobbersAPinTheUserChangedMeanwhile() async throws {
        let pane = "repin-live-userpin-\(UUID().uuidString.prefix(8))"
        let suiteName = "commandem-repin-live-state-userpin-test-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        addTeardownBlock { @MainActor in
            defaults.removeObject(forKey: "commandem.chatPickByProvider.claude.\(pane)")
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }
        let live = ChatRegistry.shared.viewState(project: pane, key: pane)
        live.chatPick = .resume("mine")  // the user picked something else meanwhile

        let chat = CommandemChat()
        chat.registryPreferenceKey = pane
        chat.registryProject = pane
        chat.start(commandemPath: "/nonexistent/commandem-\(UUID().uuidString)",
                   project: pane, mode: "default", resume: "old-id", model: "default", agent: "claude")
        chat.handle(Data(#"{"event":"hello","resumed":"new-id"}"#.utf8))

        XCTAssertEqual(live.chatPick, .resume("mine"), "the user's own pin is theirs; repin must not touch it")
    }
}
