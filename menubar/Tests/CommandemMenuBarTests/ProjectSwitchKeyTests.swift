import XCTest
@testable import CommandemMenuBar

/// A project switch must key its lookups by the project being ENTERED.
/// SwiftUI runs an `.onChange` action closure from the previous render, so
/// the chat it captured is the project being left; 2026-09-26 the account
/// resolved as `project=Samplehome key=Commandem`.
@MainActor
final class ProjectSwitchKeyTests: XCTestCase {
    func testPrimaryPaneSwitchKeysByTheNewProject() {
        let left = ChatRegistry.storageKey(for: "Commandem")
        XCTAssertEqual(ChatRegistry.paneKey(switchingTo: "Samplehome", fromPaneKey: left), "Samplehome")
    }

    func testSecondaryPaneKeepsItsRoleAcrossASwitch() {
        let left = ChatRegistry.storageKey(for: "Commandem", secondary: true)
        XCTAssertEqual(ChatRegistry.paneKey(switchingTo: "Pathem", fromPaneKey: left),
                       ChatRegistry.storageKey(for: "Pathem", secondary: true))
    }

    func testAgentIdentityDistinguishesAProjectSwitchFromAnAgentChange() {
        let before = PaneAgentIdentity(project: "Commandem", namespace: "Commandem", agent: "claude")
        XCTAssertNotEqual(before, PaneAgentIdentity(project: "Pathem", namespace: "Pathem", agent: "codex"))
        XCTAssertNotEqual(before, PaneAgentIdentity(project: "Commandem", namespace: "Commandem", agent: "codex"))
        XCTAssertNotEqual(before, PaneAgentIdentity(project: "Commandem", namespace: "Commandem\u{1}secondary",
                                                    agent: "claude"))
    }
}
