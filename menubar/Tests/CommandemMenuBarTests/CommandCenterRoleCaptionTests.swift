import XCTest
@testable import CommandemMenuBar

final class CommandCenterRoleCaptionTests: XCTestCase {
    func testCaptionFollowsTaskMapping() {
        let fixture = RolesSettingsPayload.fixture
        XCTAssertEqual(fixture.commandCenterCaption, "plan: claude/opus@medium · workers: codex/gpt-5-codex")
        let remapped = RolesSettingsPayload(roles: fixture.roles, tasks: [
            .init(kind: "plan", role: "worker", source: "manifest"),
            .init(kind: "implement", role: "trivial", source: "global")
        ])
        XCTAssertEqual(remapped.commandCenterCaption, "plan: codex/gpt-5-codex · workers: apple")
    }
    // Plain-language display names for the Command Center's quiet "Models"
    // chip (coordinator critique: the body text used to show the raw
    // "claude/opus@medium" binding format). Pinned to the critique's own
    // example wording, "Planner: Claude Opus - Workers: Codex".
    func testDisplayNamesAreHumanReadableNotRawBindings() {
        let fixture = RolesSettingsPayload.fixture
        XCTAssertEqual(fixture.plannerDisplayName, "Claude Opus")
        XCTAssertEqual(fixture.workersDisplayName, "Codex")
        XCTAssertFalse(fixture.plannerDisplayName.contains("@"))
        XCTAssertFalse(fixture.plannerDisplayName.contains("/"))
        let remapped = RolesSettingsPayload(roles: fixture.roles, tasks: [
            .init(kind: "plan", role: "worker", source: "manifest"),
            .init(kind: "implement", role: "trivial", source: "global")
        ])
        XCTAssertEqual(remapped.plannerDisplayName, "Codex")
        XCTAssertEqual(remapped.workersDisplayName, "Apple")
        let unavailable = RolesSettingsPayload(roles: [], tasks: [])
        XCTAssertEqual(unavailable.plannerDisplayName, "Unavailable")
        XCTAssertEqual(unavailable.workersDisplayName, "Unavailable")
    }
    func testBothFormsMountCaption() throws {
        let path = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/HomeCommandCenter.swift")
        let source = try String(contentsOf: path, encoding: .utf8)
        XCTAssertTrue(source.contains("if mode == .goal || mode == .queue {\n                CommandCenterRoleCaption"))
    }
}
