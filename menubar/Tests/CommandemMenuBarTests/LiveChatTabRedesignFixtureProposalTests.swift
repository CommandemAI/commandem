import XCTest
@testable import CommandemMenuBar

@MainActor
final class LiveChatTabRedesignFixtureProposalTests: XCTestCase {
    func testOnlyTwoFiniteModesAreRecognized() {
        XCTAssertEqual(LiveSnapshot.ChatTabRedesignMode(rawValue: "normal")?.usesIconsOnly, false)
        XCTAssertEqual(LiveSnapshot.ChatTabRedesignMode(rawValue: "icons-only")?.usesIconsOnly, true)
        XCTAssertNil(LiveSnapshot.ChatTabRedesignMode(rawValue: ""))
        XCTAssertNil(LiveSnapshot.ChatTabRedesignMode(rawValue: "NORMAL"))
        XCTAssertNil(LiveSnapshot.ChatTabRedesignMode(rawValue: "icons-only --other"))
    }

    func testFixedDuplicateFixturePreservesSplitAndFileIdentityWithoutMutatingInput() {
        let original = ProjectSavedView(name: "Fixture", primary: .init(project: "Data Pipeline", tab: "Chat",
            chat: .init(agent: "codex", account: "default", model: "gpt-6.1-sol", effort: "high", mode: "plan"),
            extraTabs: [.chat(.init(agent: "claude", account: "default", model: "opus", effort: "high", mode: "default")),
                        .file(project: "Data Pipeline", path: "README.md")], selectedTab: 1),
            secondary: .init(project: "Data Pipeline", tab: "Chat",
                chat: .init(agent: "claude", account: "default", model: "opus", effort: "high", mode: "default"),
                extraTabs: [], selectedTab: 0), vertical: false, fraction: 0.55, followsSelection: true)
        let duplicate = LiveSnapshot.chatTabRedesignSavedView(original)
        XCTAssertEqual(original.primary.extraTabs?.count, 2)
        XCTAssertEqual(original.primary.selectedTab, 1)
        XCTAssertEqual(duplicate.primary.extraTabs?.count, 3)
        XCTAssertEqual(duplicate.primary.extraTabs?.first?.chat?.agent, "codex")
        XCTAssertEqual(duplicate.primary.extraTabs?.last?.filePath, "README.md")
        XCTAssertEqual(duplicate.primary.selectedTab, 0)
        XCTAssertEqual(duplicate.secondary, original.secondary)
        XCTAssertEqual(duplicate.vertical, original.vertical)
        XCTAssertEqual(duplicate.fraction, original.fraction)
        XCTAssertEqual(duplicate.followsSelection, original.followsSelection)
        XCTAssertEqual(duplicate.configuredAgents, original.configuredAgents)
    }
}
