import XCTest
@testable import CommandemMenuBar

final class AntigravityDisclosurePostureTests: XCTestCase {
    func testPlanNamesTheCommandemGate() {
        let text = ProviderPermissionDisclosure.detail(agent: "antigravity", mode: "plan") ?? ""
        XCTAssertTrue(text.contains("enforced by Commandem's own PreToolUse gate"))
        XCTAssertTrue(text.contains("inert"))
    }
    func testAcceptEditsNamesAutomaticInsideEditsAndOneCallExceptions() {
        let text = ProviderPermissionDisclosure.detail(agent: "antigravity", mode: "acceptEdits") ?? ""
        XCTAssertTrue(text.contains("inside the workspace apply automatically"))
        XCTAssertTrue(text.contains("Protected gate controls"))
        XCTAssertTrue(text.contains("one-call"))
    }
    func testFullAccessDoesNotPromiseEveryCallGetsACard() {
        let text = ProviderPermissionDisclosure.detail(agent: "antigravity", mode: "bypassPermissions") ?? ""
        XCTAssertTrue(text.contains("ordinary calls auto-approve"))
        XCTAssertTrue(text.contains("unclassifiable"))
        XCTAssertTrue(text.contains("Without approvals"))
    }
    func testDefaultNamesTheActualBoundary() {
        let text = ProviderPermissionDisclosure.detail(agent: "antigravity", mode: "default") ?? ""
        XCTAssertTrue(text.contains("PreToolUse hook"))
        XCTAssertTrue(text.contains("best effort by name"))
        XCTAssertTrue(text.contains("not an OS"))
    }
    func testOtherProvidersRemainUnchanged() {
        XCTAssertNil(ProviderPermissionDisclosure.detail(agent: "codex", mode: "default"))
        XCTAssertNil(ProviderPermissionDisclosure.menuNotice(agent: "claude", mode: "default"))
    }
}
