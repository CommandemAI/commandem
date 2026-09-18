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
    func testBothFormsMountCaption() throws {
        let path = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/HomeCommandCenter.swift")
        let source = try String(contentsOf: path, encoding: .utf8)
        XCTAssertTrue(source.contains("if mode == .goal || mode == .queue {\n                CommandCenterRoleCaption"))
    }
}
