import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatModelBulkTests: XCTestCase {
    private var suite = ""
    private var defaults: UserDefaults!
    private var prior: UserDefaults?

    override func setUp() async throws {
        suite = "chat-model-bulk-" + UUID().uuidString
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
    }
    override func tearDown() async throws {
        TestPrefsOverride.active = prior
        defaults.removePersistentDomain(forName: suite)
    }

    private func tabKey(_ pane: String, _ id: Int) -> String { ChatRegistry.chatTabKey(paneKey: pane, tab: id) }

    /// Alpha: tab 0 claude, tab 1 codex. Beta: tab 0 claude. Gamma: codex only.
    private func fixture() -> [String: ChatTabState] {
        ChatAgentPrefs.setAgent("claude", for: "Alpha")
        ChatAgentPrefs.setAgent("codex", for: tabKey("Alpha", 1))
        ChatAgentPrefs.setAgent("claude", for: "Beta")
        ChatAgentPrefs.setAgent("codex", for: "Gamma")
        ChatModelPrefs.setModel("sonnet", for: "Alpha", agent: "claude")
        ChatModelPrefs.setModel("gpt-old", for: "Alpha", agent: "codex", preferenceKey: tabKey("Alpha", 1))
        ChatModelPrefs.setModel("haiku", for: "Beta", agent: "claude")
        ChatModelPrefs.setModel("gpt-old", for: "Gamma", agent: "codex")
        var alpha = ChatTabState(); alpha.ids = [0, 1]; alpha.next = 2
        return ["Alpha": alpha]
    }

    func testTabsAreOnlyThoseOfTheChosenAgent() {
        let states = fixture()
        let claude = Set(ChatModelBulk.tabs(agent: "claude", states: states).map(\.namespace))
        XCTAssertEqual(claude, ["Alpha", "Beta"])
        let codex = Set(ChatModelBulk.tabs(agent: "codex", states: states).map(\.namespace))
        XCTAssertEqual(codex, [tabKey("Alpha", 1), "Gamma"])
    }

    func testBulkApplyChangesOnlyThatAgentsTabsAndItsDefault() {
        let states = fixture()
        let tabs = ChatModelBulk.tabs(agent: "claude", states: states)
        let outcome = ChatModelBulk.apply(model: "opus", agent: "claude", tabs: tabs,
                                          isListed: { _ in true }, defaultListed: true)
        XCTAssertEqual(outcome.changed, 2)
        XCTAssertTrue(outcome.defaultSet)
        XCTAssertEqual(ChatModelPrefs.model(for: "Alpha", agent: "claude"), "opus")
        XCTAssertEqual(ChatModelPrefs.model(for: "Beta", agent: "claude"), "opus")
        XCTAssertEqual(ChatModelPrefs.globalModel(for: "claude"), "opus")
        // Codex tabs and the codex default are untouched.
        XCTAssertEqual(ChatModelPrefs.model(for: "Alpha", agent: "codex", preferenceKey: tabKey("Alpha", 1)), "gpt-old")
        XCTAssertEqual(ChatModelPrefs.model(for: "Gamma", agent: "codex"), "gpt-old")
        XCTAssertEqual(ChatModelPrefs.globalModel(for: "codex"), "default")
    }

    func testAnUnlistedModelIsNeverWritten() {
        let states = fixture()
        let tabs = ChatModelBulk.tabs(agent: "claude", states: states)
        let outcome = ChatModelBulk.apply(model: "opus", agent: "claude", tabs: tabs,
                                          isListed: { $0.namespace == "Alpha" }, defaultListed: false)
        XCTAssertEqual(outcome.changed, 1)
        XCTAssertEqual(outcome.unlisted, 1)
        XCTAssertFalse(outcome.defaultSet)
        XCTAssertEqual(ChatModelPrefs.model(for: "Beta", agent: "claude"), "haiku")
        XCTAssertEqual(ChatModelPrefs.globalModel(for: "claude"), "default")
        let none = ChatModelBulk.apply(model: "ghost", agent: "claude", tabs: tabs,
                                       isListed: { _ in false }, defaultListed: false)
        XCTAssertTrue(none.refused)
        XCTAssertEqual(ChatModelPrefs.model(for: "Alpha", agent: "claude"), "opus")
    }

    func testBulkApplyPostsOneNotificationAndIsIdempotent() {
        let states = fixture()
        let tabs = ChatModelBulk.tabs(agent: "claude", states: states)
        var posts = 0
        let token = NotificationCenter.default.addObserver(forName: .commandemChatModelBulkApplied, object: nil, queue: nil) { _ in posts += 1 }
        defer { NotificationCenter.default.removeObserver(token) }
        _ = ChatModelBulk.apply(model: "opus", agent: "claude", tabs: tabs, isListed: { _ in true }, defaultListed: true)
        XCTAssertEqual(posts, 1)
        let again = ChatModelBulk.apply(model: "opus", agent: "claude", tabs: tabs, isListed: { _ in true }, defaultListed: true)
        XCTAssertEqual(again.changed, 0)
        XCTAssertEqual(posts, 1, "nothing changed, so nothing is posted")
    }

    func testConfirmationLineNamesTheCount() {
        var o = ChatModelBulk.Outcome(); o.changed = 2; o.defaultSet = true
        XCTAssertEqual(o.line(agent: "Claude", model: "Opus"), "Opus is now used by 2 Claude chats and by new Claude chats.")
        o.changed = 1; o.defaultSet = false; o.unlisted = 1
        XCTAssertEqual(o.line(agent: "Claude", model: "Opus"), "Opus is now used by 1 Claude chat; 1 skipped because their account does not list it.")
    }

    // MARK: new model detection

    func testFirstSightIsABaselineAndAGainedModelIsNoticedUntilHandled() {
        XCTAssertNil(NewModelWatch.pending(agent: "claude", catalog: ["opus", "sonnet"], defaults: defaults))
        XCTAssertNil(NewModelWatch.pending(agent: "claude", catalog: ["opus", "sonnet"], defaults: defaults))
        XCTAssertEqual(NewModelWatch.pending(agent: "claude", catalog: ["opus", "sonnet", "fable"], defaults: defaults), "fable")
        XCTAssertEqual(NewModelWatch.pending(agent: "claude", catalog: ["opus", "sonnet", "fable"], defaults: defaults), "fable",
                       "stays pending until used or dismissed")
        NewModelWatch.markHandled(agent: "claude", model: "fable", defaults: defaults)
        XCTAssertNil(NewModelWatch.pending(agent: "claude", catalog: ["opus", "sonnet", "fable"], defaults: defaults),
                     "never repeated after Dismiss")
        XCTAssertEqual(NewModelWatch.pending(agent: "claude", catalog: ["opus", "sonnet", "fable", "nova"], defaults: defaults), "nova")
    }

    func testAnEmptyCatalogIsNeverABaselineAndAgentsAreIndependent() {
        XCTAssertNil(NewModelWatch.pending(agent: "codex", catalog: [], defaults: defaults))
        XCTAssertNil(NewModelWatch.pending(agent: "codex", catalog: ["gpt-5"], defaults: defaults), "baseline, not new")
        XCTAssertNil(NewModelWatch.pending(agent: "claude", catalog: ["opus"], defaults: defaults))
        XCTAssertEqual(NewModelWatch.pending(agent: "codex", catalog: ["gpt-5", "gpt-6"], defaults: defaults), "gpt-6")
        XCTAssertNil(NewModelWatch.pending(agent: "claude", catalog: ["opus"], defaults: defaults))
    }
}
