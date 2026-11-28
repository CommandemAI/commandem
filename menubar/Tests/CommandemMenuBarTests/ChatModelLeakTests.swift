import XCTest
@testable import CommandemMenuBar

/// Mission m-58c7a468: a Claude tab never carries another agent's model.
/// Uses only a throwaway defaults suite; the real preferences are never read.
@MainActor
final class ChatModelLeakTests: XCTestCase {
    private var suite = ""
    private var defaults: UserDefaults!
    private var prior: UserDefaults?
    private let foreign = "gemini-4-neon-low"

    override func setUp() async throws {
        suite = "chat-model-leak-" + UUID().uuidString
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
    }
    override func tearDown() async throws {
        TestPrefsOverride.active = prior
        defaults.removePersistentDomain(forName: suite)
    }

    func testStoredForeignModelIsIgnoredOnRead() {
        let tab = ChatRegistry.chatTabKey(paneKey: "Leak", tab: 4)
        defaults.set(foreign, forKey: "commandem.chatModel." + tab)
        defaults.set(foreign, forKey: "commandem.chatModel.Leak")
        defaults.set(foreign, forKey: ChatModelPrefs.defaultKey)
        XCTAssertEqual(ChatModelPrefs.model(for: "Leak", agent: "claude", preferenceKey: tab), "default")
        XCTAssertEqual(ChatModelPrefs.model(for: "Leak", agent: "claude"), "default")
        XCTAssertEqual(ChatModelPrefs.globalModel(for: "claude"), "default")
    }

    func testForeignModelIsNeverStored() {
        ChatModelPrefs.setModel(foreign, for: "Leak", agent: "claude")
        ChatModelPrefs.setGlobalModel(foreign, for: "claude")
        XCTAssertNil(defaults.string(forKey: "commandem.chatModel.Leak"))
        XCTAssertNil(defaults.string(forKey: ChatModelPrefs.defaultKey))
    }

    func testClaudeTabRefusesAForeignModelAndKeepsItsOwn() {
        let state = ProjectViewState(project: "Leak-" + UUID().uuidString)
        state.chatAgent = "claude"
        state.chatModel = "opus"
        state.chatModel = foreign
        XCTAssertNotEqual(state.chatModel, foreign)
        XCTAssertEqual(state.chatModel, "opus", "the tab keeps the model it already had")
        XCTAssertNotNil(state.modelNotice, "the refusal says so in one line")
        XCTAssertFalse(defaults.dictionaryRepresentation().values.contains { ($0 as? String) == foreign })
    }

    func testSwitchingAntigravityToClaudeDoesNotCarryTheAntigravityModel() {
        let state = ProjectViewState(project: "Leak-" + UUID().uuidString)
        state.chatAgent = "antigravity"
        state.chatModel = foreign
        XCTAssertEqual(state.chatModel, foreign, "Antigravity may hold its own model")
        state.chatAgent = "claude"
        XCTAssertNotEqual(state.chatModel, foreign)
        state.chatAgent = "antigravity"
        XCTAssertEqual(state.chatModel, foreign, "and gets it back on return")
    }

    func testFallbackAdoptionMarkerNamesItsAgentAndTab() {
        let applied = CommandemChat.ModelFallbackApplied(model: foreign, agent: "antigravity", key: "tab-4")
        XCTAssertEqual(applied.agent, "antigravity")
        XCTAssertEqual(applied.key, "tab-4")
    }
}
