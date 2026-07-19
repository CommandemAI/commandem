import XCTest
@testable import CommandemMenuBar

@MainActor
final class SidebarClickActionTests: XCTestCase {
    func testActionTabMapping() {
        XCTAssertEqual(SidebarClickAction.tab(for: "files"), .files)
        XCTAssertEqual(SidebarClickAction.tab(for: "chat"), .chat)
        XCTAssertEqual(SidebarClickAction.tab(for: "diff"), .diff)
        XCTAssertEqual(SidebarClickAction.tab(for: "shell"), .shell)
        XCTAssertEqual(SidebarClickAction.tab(for: "actions"), .actions)
        XCTAssertEqual(SidebarClickAction.tab(for: "roadmap"), .roadmap)
        XCTAssertNil(SidebarClickAction.tab(for: "open"), "open = keep last tab (no jump)")
        XCTAssertNil(SidebarClickAction.tab(for: "hologram"), "unknown pref values must no-op (forward-compat)")
    }

    func testApplySetsRegistryTab() {
        SidebarClickAction.apply("files", to: "ClickTestProj")
        XCTAssertEqual(ChatRegistry.shared.viewState(for: "ClickTestProj").tab, .files)
        SidebarClickAction.apply("open", to: "ClickTestProj")
        XCTAssertEqual(ChatRegistry.shared.viewState(for: "ClickTestProj").tab, .files,
                       "open must not change the tab")
    }
}
