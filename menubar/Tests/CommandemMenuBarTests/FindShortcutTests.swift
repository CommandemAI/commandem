import XCTest
@testable import CommandemMenuBar

/// Cmd+F routing (owner report, 2026-10-10: the shortcut did nothing). The
/// monitor swallows Cmd+F only when it has a target; these pin that choice.
@MainActor
final class FindShortcutTests: XCTestCase {
    private let project = "findroute-" + UUID().uuidString

    func testChatTabZeroRoutesToThePanesOwnNamespace() {
        let route = FindShortcutController.route(primaryTab: .chat, project: project, tabs: ChatTabState())
        XCTAssertEqual(route, .chat(namespace: ChatRegistry.storageKey(for: project, secondary: false)))
    }

    func testAnExtraChatTabRoutesToThatTabsNamespace() {
        let tabs = ChatTabState().adding().state // selected 1
        let pane = ChatRegistry.storageKey(for: project, secondary: false)
        XCTAssertEqual(FindShortcutController.route(primaryTab: .chat, project: project, tabs: tabs),
                       .chat(namespace: ChatRegistry.chatTabKey(paneKey: pane, tab: 1)))
    }

    func testASelectedFileTabKeepsItsOwnEditorFind() {
        let tabs = ChatTabState().openingFile(project: project, path: "a.swift").state
        XCTAssertEqual(FindShortcutController.route(primaryTab: .chat, project: project, tabs: tabs), .passThrough)
    }

    func testRoadmapRoutesToMissionSearchAndOtherTabsPassThrough() {
        XCTAssertEqual(FindShortcutController.route(primaryTab: .roadmap, project: project, tabs: ChatTabState()), .roadmap)
        XCTAssertEqual(FindShortcutController.route(primaryTab: .files, project: project, tabs: ChatTabState()), .passThrough,
                       "the Files editor keeps its own Cmd+F")
    }
}
