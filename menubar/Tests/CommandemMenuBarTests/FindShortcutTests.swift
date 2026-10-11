import XCTest
@testable import CommandemMenuBar

/// Cmd+F routing (owner reports, 2026-10-10). The second report -- "Chat
/// Cmd+F works, Roadmap doesn't" -- was a layout the first version could not
/// express: Chat on the left, the Roadmap as the second pane. These pin the
/// pane-aware decision; the monitor itself needs a live window.
@MainActor
final class FindShortcutTests: XCTestCase {
    private let project = "findroute-" + UUID().uuidString
    private typealias F = FindShortcutController

    // MARK: marker ids

    func testMarkerIDsRoundTripForEveryPaneKind() {
        for pane: F.Pane in [.project(project, secondary: false), .project(project, secondary: true),
                             .companion(project)] {
            XCTAssertEqual(F.Pane(markerID: pane.markerID), pane)
        }
        XCTAssertNil(F.Pane(markerID: ""), "an empty marker (pane shows nothing targetable) parses to nil")
        XCTAssertNil(F.Pane(markerID: "primary|"))
    }

    // MARK: routing

    func testTheOwnersLayoutSendsCmdFOverTheSecondPaneRoadmapToThatRoadmap() {
        let route = F.route(pane: .project(project, secondary: true), tab: .roadmap, tabs: ChatTabState())
        XCTAssertEqual(route, .roadmap(paneKey: ChatRegistry.storageKey(for: project, secondary: true)),
                       "the reported failure: a second-pane Roadmap must get Cmd+F, not the primary chat")
    }

    func testTheCompanionRoadmapAnswersOnTheSecondPaneKey() {
        XCTAssertEqual(F.route(pane: .companion(project), tab: .chat, tabs: ChatTabState()),
                       .roadmap(paneKey: ChatRegistry.storageKey(for: project, secondary: true)))
    }

    func testAPrimaryChatTabRoutesToThatTabsNamespace() {
        let tabs = ChatTabState().adding().state // selected 1
        let pane = ChatRegistry.storageKey(for: project, secondary: false)
        XCTAssertEqual(F.route(pane: .project(project, secondary: false), tab: .chat, tabs: tabs),
                       .chat(project: project, namespace: ChatRegistry.chatTabKey(paneKey: pane, tab: 1)))
    }

    func testSelectedChatFileTabsPassThrough() {
        let fileTabs = ChatTabState().openingFile(project: project, path: "a.swift").state
        XCTAssertEqual(F.route(pane: .project(project, secondary: false), tab: .chat, tabs: fileTabs), .passThrough)
    }

    func testSpecifiedPaneTabsHaveFindRoutesInBothPanes() {
        let cases: [(ProjectDetailView.Tab, (String) -> F.Route)] = [
            (.files, F.Route.files), (.diff, F.Route.diff), (.log, F.Route.log),
            (.activity, F.Route.activity), (.history, F.Route.history), (.board, F.Route.board),
            (.notes, F.Route.notes), (.links, F.Route.links)]
        for (tab, expected) in cases {
            for secondary in [false, true] {
                let key = ChatRegistry.storageKey(for: project, secondary: secondary)
                XCTAssertEqual(F.route(pane: .project(project, secondary: secondary),
                                        tab: tab, tabs: ChatTabState()), expected(key),
                               "\(tab) must reach its own pane")
            }
        }
        for tab: ProjectDetailView.Tab in [.search, .shell, .graph, .stats, .config, .actions] {
            XCTAssertEqual(F.route(pane: .project(project, secondary: true), tab: tab,
                                    tabs: ChatTabState()), .passThrough)
        }
    }

    // MARK: which pane a point falls in

    func testMarkerHitPicksThePaneContainingThePoint() {
        let markers = [(id: "primary|A", frame: NSRect(x: 0, y: 0, width: 600, height: 800)),
                       (id: "second|A", frame: NSRect(x: 600, y: 0, width: 400, height: 800))]
        XCTAssertEqual(F.marker(at: NSPoint(x: 700, y: 300), in: markers), "second|A")
        XCTAssertEqual(F.marker(at: NSPoint(x: 100, y: 300), in: markers), "primary|A")
        XCTAssertNil(F.marker(at: NSPoint(x: 2000, y: 300), in: markers), "outside every pane: not ours")
    }
}
