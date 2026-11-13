import XCTest
@testable import CommandemMenuBar

@MainActor
final class FollowingPaneDefaultTests: XCTestCase {
    func testFollowingUsesSessionDefaultWithoutRewritingSavedTab() {
        let suite = "following-pane-" + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suite)
        }
        let key = ChatRegistry.storageKey(for: "Fixture", secondary: true)
        defaults.set("missions", forKey: RoadmapTabPrefs.defaultTabKey)
        ChatTabPrefs.setTab("Roadmap", forKey: key)
        let state = ProjectViewState(project: "Fixture", prefKey: key)
        XCTAssertEqual(state.tab, .roadmap, "control: this old save really restores Roadmap")
        state.prepareForFollowingSelection(defaultTab: .overview)
        XCTAssertEqual(state.tab, .overview)
        XCTAssertEqual(ChatTabPrefs.tab(forKey: key), "Roadmap")
        state.prepareForFollowingSelection(defaultTab: .chat)
        XCTAssertEqual(state.tab, .chat, "no manifest uses Chat")
        XCTAssertEqual(ChatTabPrefs.tab(forKey: key), "Roadmap")
        state.tab = .files
        state.prepareForFollowingSelection(defaultTab: .overview)
        XCTAssertEqual(state.tab, .files, "session choice survives revisiting")
        state.tab = .diff
        state.prepareForFollowingSelection(defaultTab: .overview)
        XCTAssertEqual(state.tab, .diff, "explicit Diff review survives")
    }
}
