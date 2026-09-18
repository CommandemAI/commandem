import XCTest
import SwiftUI
@testable import CommandemMenuBar

final class RolesSettingsTests: XCTestCase {
    func testFixturePayloadAndReadOnlyTrivial() throws {
        let data = Data("""
        {"roles":[
          {"role":"super","agent":"claude","model":"opus","source":"default"},
          {"role":"worker","agent":"codex","model":"gpt-5-codex","source":"global"},
          {"role":"research","agent":"claude","model":"haiku","source":"manifest"},
          {"role":"trivial","agent":"apple","model":"","source":"default"}],
         "tasks":[
          {"kind":"plan","role":"super","source":"default"},
          {"kind":"review","role":"worker","source":"manifest"},
          {"kind":"implement","role":"worker","source":"global"},
          {"kind":"research","role":"research","source":"default"},
          {"kind":"trivial","role":"trivial","source":"default"}]}
        """.utf8)
        let payload = try JSONDecoder().decode(RolesSettingsPayload.self, from: data)
        XCTAssertEqual(payload.editableBindings.map(\.role), ["super", "worker", "research"])
        XCTAssertEqual(payload.tasks.count, 5)
        XCTAssertFalse(try XCTUnwrap(payload.roles.last).editable)
        XCTAssertEqual(payload.tasks[1].role, "worker")
        XCTAssertEqual(payload.roles[2].source, "manifest")
        XCTAssertEqual(RolesSettingsPayload.trivialNote, "commit messages and chips use the free on-device tier")
    }

    func testPinnedRailAndFormContract() throws {
        let sourceDir = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar")
        let manager = try String(contentsOf: sourceDir.appendingPathComponent("AgentModelPreferences.swift"), encoding: .utf8)
        let pane = try String(contentsOf: sourceDir.appendingPathComponent("RolesSettings.swift"), encoding: .utf8)
        let rail = try XCTUnwrap(manager.range(of: "Label(RolesSettingsPayload.railEntry"))
        let agents = try XCTUnwrap(manager.range(of: "ForEach(orderedAgents"))
        XCTAssertLessThan(rail.lowerBound, agents.lowerBound)
        XCTAssertEqual(RolesSettingsPayload.railEntry, "Roles")
        XCTAssertTrue(pane.contains("ForEach(payload.editableBindings)"))
        XCTAssertTrue(pane.contains("ForEach(payload.tasks)"))
        XCTAssertTrue(pane.contains("GroupBox(\"Role bindings\")"))
        XCTAssertTrue(pane.contains("GroupBox(\"Task preferences\")"))
        XCTAssertTrue(manager.contains(".id(scopeProject)"))
    }

    @MainActor func testEnforcementControlsAndScope() throws {
        let data = Data(#"{"roles":[],"tasks":[],"enforce_edits":"delegate","read_cap_lines":250}"#.utf8)
        let payload = try JSONDecoder().decode(RolesSettingsPayload.self, from: data)
        XCTAssertTrue(payload.delegatesEdits)
        XCTAssertEqual(payload.read_cap_lines, 250)
        XCTAssertEqual(RolesSettingsModel.enforcementArguments(project: "Fixture", key: "enforce_edits", value: "delegate"),
                       ["prefs", "--set", "roles.enforce_edits", "delegate", "Fixture"])
        XCTAssertEqual(RolesSettingsModel.enforcementArguments(project: "", key: "read_cap_lines", value: "250"),
                       ["prefs", "--set", "roles.read_cap_lines", "250"])
        let host = NSHostingView(rootView: RolesSettingsPane(project: "", commandemPath: nil,
            shownAgents: ["claude"], catalogRaw: "", fixture: payload))
        host.frame = NSRect(x: 0, y: 0, width: 640, height: 800)
        host.layoutSubtreeIfNeeded()
        XCTAssertGreaterThan(host.fittingSize.height, 150)
        let source = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar/RolesSettings.swift")
        let pane = try String(contentsOf: source, encoding: .utf8)
        XCTAssertTrue(pane.contains("Toggle(\"Super agent delegates edits\""))
        XCTAssertTrue(pane.contains("TextField(\"0\", text: $readCapText)"))
        XCTAssertTrue(RolesSettingsPayload.readCapExplanation.contains("Reads remain allowed"))
    }

    @MainActor func testFixturePaneLaysOut() {
        let host = NSHostingView(rootView: RolesSettingsPane(
            project: "", commandemPath: nil, shownAgents: ["claude", "codex"],
            catalogRaw: "", fixture: .fixture))
        host.frame = NSRect(x: 0, y: 0, width: 600, height: 640)
        host.layoutSubtreeIfNeeded()
        XCTAssertGreaterThan(host.fittingSize.height, 100)
    }
}
