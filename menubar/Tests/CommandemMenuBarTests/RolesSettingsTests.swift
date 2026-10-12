import XCTest
import SwiftUI
@testable import CommandemMenuBar

final class RolesSettingsTests: XCTestCase {
    @MainActor func testEffortBindingAndPicker() {
        let row = RolesSettingsPayload.RoleBinding(role: "super", agent: "claude", model: "opus", source: "global", effort: "medium")
        XCTAssertEqual(row.binding, "claude/opus@medium")
        XCTAssertEqual(row.withEffort("high"), "claude/opus@high")
        XCTAssertEqual(row.withEffort(""), "claude/opus")
        XCTAssertTrue(RolesSettingsPayload.RoleBinding.efforts(agent: "codex").contains("ultra"))
        XCTAssertFalse(RolesSettingsPayload.RoleBinding.efforts(agent: "claude").contains("ultra"))
        let host = NSHostingView(rootView: RolesSettingsPane(project: "", commandemPath: nil,
            shownAgents: ["claude"], catalogRaw: "", fixture: .init(roles: [row], tasks: [])))
        host.frame = NSRect(x: 0, y: 0, width: 860, height: 900)
        host.layoutSubtreeIfNeeded()
        XCTAssertGreaterThan(host.fittingSize.height, 150)
        XCTAssertLessThanOrEqual(host.fittingSize.height, 900)
    }

    @MainActor func testFloorAndRoutingCounts() throws {
        let data = Data(#"{"roles":[],"tasks":[],"super_floor":"moderate","demotions":3,"escalations":2,"delegated_edits":5,"by_role":[{"role":"worker","cost_usd":0.5}]}"#.utf8)
        let payload = try JSONDecoder().decode(RolesSettingsPayload.self, from: data)
        XCTAssertEqual(payload.super_floor, "moderate")
        for text in ["worker $0.50", "edits delegated 5", "requests demoted 3", "turns escalated 2"] {
            XCTAssertTrue(payload.spendCaption.contains(text), text)
        }
        XCTAssertEqual(RolesSettingsModel.enforcementArguments(project: "Fixture", key: "super_floor", value: "off"),
                       ["prefs", "--set", "roles.super_floor", "off", "Fixture"])
    }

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

    @MainActor func testDemotionModeFieldsAndGlobalOnlyWrite() throws {
        let data = Data(#"{"roles":[],"tasks":[],"demotion_mode":"ask","demotion_countdown_seconds":12}"#.utf8)
        let payload = try JSONDecoder().decode(RolesSettingsPayload.self, from: data)
        XCTAssertEqual(payload.demotion_mode, "ask")
        XCTAssertEqual(payload.demotion_countdown_seconds, 12)
        // Unlike super_floor/enforce_edits/read_cap_lines, there is no
        // manifest-override path for this preference: the write is global
        // regardless of the project the pane is currently scoped to.
        XCTAssertEqual(RolesSettingsModel.globalPreferenceArguments(key: "roles.demotion_mode", value: "ask"),
                       ["prefs", "--set", "roles.demotion_mode", "ask"])
        for mode in ["ask", "auto", "never"] {
            XCTAssertFalse(RolesSettingsPayload.demotionModeHelp(mode).isEmpty, mode)
        }
        let host = NSHostingView(rootView: RolesSettingsPane(project: "", commandemPath: nil,
            shownAgents: ["claude"], catalogRaw: "", fixture: payload))
        host.frame = NSRect(x: 0, y: 0, width: 640, height: 900)
        host.layoutSubtreeIfNeeded()
        XCTAssertGreaterThan(host.fittingSize.height, 150)
    }

    func testDemotionModeControlsExistAndAreGlobalOnly() throws {
        let sourceDir = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar")
        let pane = try String(contentsOf: sourceDir.appendingPathComponent("RolesSettings.swift"), encoding: .utf8)
        XCTAssertTrue(pane.contains("GroupBox(\"Demotion handling\")"))
        XCTAssertTrue(pane.contains("\"When a chat turn would demote\""))
        // The box is gated to the global scope, next to its own isGlobal
        // check -- a project-scoped pane must never imply a write it has
        // no manifest field to make.
        let lines = pane.components(separatedBy: "\n")
        let boxLine = try XCTUnwrap(lines.firstIndex { $0.contains("GroupBox(\"Demotion handling\")") })
        XCTAssertTrue(lines[max(0, boxLine - 3)..<boxLine].contains { $0.contains("if isGlobal {") },
                     "GroupBox(\"Demotion handling\") must be gated behind `if isGlobal`")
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
